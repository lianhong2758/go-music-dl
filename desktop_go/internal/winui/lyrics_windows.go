package winui

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"log"
	"path/filepath"
	"strings"

	"github.com/guohuiyuan/go-music-dl/internal/desktopassets"
	"github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/pkg/edge"
)

// 歌词窗口的状态归主 WebView 的 UI 线程所有。
type lyricsController struct {
	main                         webview2.WebView
	mainHWND, hwnd               uintptr
	view                         *edge.Chromium
	dragOffset                   *winPoint
	path                         string
	settings                     lyricsSettings
	ready, locked, hover, closed bool
}

func installLyrics(w webview2.WebView, dir string) (*lyricsController, error) {
	path := filepath.Join(dir, "lyrics.json")
	c := &lyricsController{main: w, mainHWND: uintptr(w.Window()), path: path, settings: readLyricsSettings(path)}
	// Bind 对所有页面可见。只向本地播放器注入令牌，遮罩、拖动等原生命令仅由歌词页发送。
	token := rand.Text()
	if err := w.Bind("musicDlLyrics", func(key, msg string) {
		if key == token && validPlayerMessage(msg) {
			c.enqueue(msg)
		}
	}); err != nil {
		return nil, err
	}
	w.Init(fmt.Sprintf(`(function(){
        if(top!==window || location.origin!=='http://127.0.0.1:37777' || !location.pathname.startsWith('/music/'))return;
        const sendDesktopLyrics=window.musicDlLyrics.bind(null,%q);
        %s
    })()`, token, desktopassets.LyricsBridge))
	return c, nil
}

func validPlayerMessage(msg string) bool {
	switch msg {
	case "hello", "toggle", "lock":
		return true
	}
	return len(msg) < 4<<20 && strings.HasPrefix(msg, "data:{") && json.Valid([]byte(msg[5:]))
}

// 创建歌词 WebView 会嵌套处理消息，不能直接在 WebMessageReceived 回调内执行。
func (c *lyricsController) enqueue(msg string) {
	c.main.Dispatch(func() {
		if !c.closed {
			c.handle(msg)
		}
	})
}

func (c *lyricsController) close() {
	c.closed = true
	c.stopDrag()
	c.remember()
	c.settings.save(c.path)
	c.destroy()
}

func (c *lyricsController) configure() {
	show := c.settings.Show
	if show && c.hwnd == 0 {
		if err := c.create(); err != nil {
			log.Printf("desktop lyrics: %v", err)
			c.settings.Show = false
			show = false
		}
	}
	if !show {
		c.locked = false
	}
	if c.ready {
		c.stopDrag()
		c.hover = false
		c.setClickThrough(c.locked)
		// 宿主在首个字形遮罩到达前保持隐藏。WebView2 的可见性独立于 HWND，
		// 只显示宿主会露出 STATIC 的底色，工具栏也收不到鼠标事件。
		if show {
			_ = c.view.Show()
		} else {
			procShowWindow.Call(c.hwnd, swHide)
			_ = c.view.Hide()
		}
		prefs, _ := json.Marshal(c.settings.Style)
		c.view.Eval(fmt.Sprintf("window.configure?.(%t,%t,%s)", show, c.locked, prefs))
	}
	if !show || c.ready {
		c.main.Eval(fmt.Sprintf("window.desktopLyrics?.(%t,%t)", show, c.locked))
	}
}

var lyricsActions = map[string]taskbarAction{
	"prev": taskbarActionPrevious,
	"play": taskbarActionToggle,
	"next": taskbarActionNext,
}

func (c *lyricsController) handle(msg string) {
	if action, ok := lyricsActions[msg]; ok {
		controlPlayer(c.main, action)
		return
	}
	switch msg {
	case "hello": // 主页面加载或刷新后，重新同步显示和锁定状态。
	case "toggle":
		c.settings.Show = !c.settings.Show
	case "hide":
		c.settings.Show = false
	case "lock":
		if !c.settings.Show {
			return
		}
		c.locked = !c.locked
	case "ready":
		if c.hwnd == 0 {
			return
		}
		c.ready = true
	case "cursor":
		c.updateHover()
		return
	default:
		if !c.ready || !c.settings.Show {
			return
		}
		kind, payload, ok := strings.Cut(msg, ":")
		if !ok {
			return
		}
		switch kind {
		case "data":
			encoded, _ := json.Marshal(payload)
			c.view.Eval("window.receive?.(JSON.parse(" + string(encoded) + "))")
		case "mask":
			if installLyricsMask(c.hwnd, payload) {
				procShowWindow.Call(c.hwnd, 4) // SW_SHOWNOACTIVATE
			}
		case "drag":
			var offset winPoint
			if !c.locked && len(payload) < 128 && json.Unmarshal([]byte(payload), &offset) == nil {
				c.startDrag(offset)
			}
		case "style":
			c.applyStyle(payload)
		}
		return
	}
	c.configure()
	c.remember()
	c.settings.save(c.path)
}

func (c *lyricsController) applyStyle(payload string) {
	var style lyricsStyle
	if len(payload) > 512 || json.Unmarshal([]byte(payload), &style) != nil || !style.valid() {
		return
	}
	c.stopDrag()
	c.remember()
	previous := c.settings.Style
	c.settings.Style = style
	if previous.Vertical != style.Vertical {
		clipOldLyrics(c.hwnd)
		if err := c.place(); err != nil {
			log.Print(err)
			c.settings.Style = previous
			c.configure()
		} else {
			c.view.Resize()
			_ = c.view.NotifyParentWindowPositionChanged()
			_ = c.view.Show()
			c.view.Eval(`window.onresize?.()`)
		}
		c.remember()
	}
	c.settings.save(c.path)
}

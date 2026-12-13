package winui

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/guohuiyuan/go-music-dl/core"
	"github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

// 仅测试替换两个脚本里的本地源，避免占用正在运行的播放器端口。
type testPlayer struct {
	webview2.WebView
	origin string
}

func (p testPlayer) Init(js string) {
	p.WebView.Init(strings.ReplaceAll(js, "http://127.0.0.1:37777", p.origin))
}

// 需要实际的 Windows 桌面和 WebView2，普通单元测试不创建窗口。
func TestLyricsWebView(t *testing.T) {
	if os.Getenv("MUSIC_DL_TEST_WEBVIEW") != "1" {
		t.Skip("set MUSIC_DL_TEST_WEBVIEW=1 to test the Windows UI")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil {
		t.Fatal(err)
	}
	defer windows.CoUninitialize()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<!doctype html><button id="scheduled-playback-toolbar-button"></button><script>
            window.ap={audio:Object.assign(new EventTarget(),{paused:true,currentTime:1.25,playbackRate:1,readyState:4}),
              list:{index:0,audios:[{url:'test',name:'桌面歌词测试',artist:'测试',lrc:'/music/lyric'}]},on(){}};
            window.KaraokeLyrics={parse:()=>({groups:[{start:1000,lines:[{words:[{text:'同步歌词',start:1000,end:1500}]}]}]})};
            window.musicDlTaskbarControl=action=>window.recordAction(action);
            addEventListener('load',()=>document.querySelector('.rt-btn')?.click());
        </script>`)
	}))
	defer srv.Close()
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		WindowOptions: webview2.WindowOptions{Title: "MusicDL lyrics test", Width: 320, Height: 180},
	})
	if w == nil {
		t.Fatal("WebView2 unavailable")
	}
	defer w.Destroy()
	m := installWindow(testPlayer{w, srv.URL}, t.TempDir(), core.WebSettings{CloseToTray: true})
	defer m.close()
	c := m.lyrics
	if c == nil || !m.trayVisible {
		t.Fatal("lyrics or tray unavailable")
	}
	if !m.icons.small.owned || !m.icons.large.owned {
		t.Fatal("project icons unavailable")
	}
	procSendMessageW.Call(m.hwnd, wmClose, 0, 0)
	if visible, _, _ := procIsWindowVisible.Call(m.hwnd); visible != 0 || m.exiting || m.hwnd == 0 {
		t.Fatal("close to tray failed")
	}
	m.closeToTray.Store(false)
	procSendMessageW.Call(m.hwnd, m.taskbarCreated, 0, 0)
	if !m.trayVisible {
		t.Fatal("repeat tray registration failed")
	}
	var action, probe string
	if err := w.Bind("recordAction", func(a string) { action = a }); err != nil {
		t.Fatal(err)
	}
	w.Navigate(srv.URL + "/music/")
	stage := "ready"
	deadline := time.Now().Add(20 * time.Second)
	getRegion := user32.NewProc("GetWindowRgn")
	var tick func()
	tick = func() {
		if time.Now().After(deadline) {
			t.Errorf("timeout at stage %s ready=%v, probe=%s, action=%s", stage, c.ready, probe, action)
			w.Destroy()
			return
		}
		if c.ready {
			r, _ := c.bounds()
			visible, _, _ := procIsWindowVisible.Call(c.hwnd)
			vertical := r.bottom-r.top > r.right-r.left
			region, _, _ := procCreateRectRgn.Call(0, 0, 0, 0)
			shape, _, _ := getRegion.Call(c.hwnd, region)
			procDeleteObject.Call(region)
			clipped := visible != 0 && shape == 3 // COMPLEXREGION，非矩形字形遮罩
			switch stage {
			case "ready":
				callback := c.view.MessageCallback
				c.view.MessageCallback = func(msg string) {
					if strings.HasPrefix(msg, "probe:") {
						probe = msg
						return
					}
					callback(msg)
				}
				stage = "sync"
			case "sync":
				if probe == "probe:同步歌词:0.5" && clipped && !vertical {
					c.view.Eval(`window.hoverLyrics(true)`)
					stage = "toolbar"
				} else {
					c.view.Eval(`window.chrome.webview.postMessage('probe:'+document.querySelector('#first').textContent+':'+document.querySelector('#first span')?.fraction)`)
				}
			case "toolbar", "reopened":
				if !clipped || !toolbarHit(c.hwnd, r) {
					break
				}
				if stage == "reopened" {
					stage = "done"
					w.Destroy()
					return
				}
				c.view.Eval(`document.querySelector('#direction').click()`)
				stage = "vertical"
			case "vertical":
				if vertical && clipped && c.settings.Style.Vertical {
					c.view.Eval(`document.querySelector('[data-act=next]').click();document.querySelector('#direction').click()`)
					stage = "horizontal"
				}
			case "horizontal":
				if !vertical && clipped && action == "next" {
					procSendMessageW.Call(c.mainHWND, wmHotKey, trayMenuLock, 0)
					stage = "locked"
				}
			case "locked":
				if c.locked {
					style, _, _ := procGetWindowLongW.Call(c.hwnd, ^uintptr(19))
					if style&0x80020 != 0x80020 {
						t.Error("locked window is not click-through")
					}
					c.handle("lock")
					procPostMessageW.Call(c.hwnd, uintptr(wmClose), 0, 0)
					stage = "hidden"
				}
			case "hidden":
				if visible == 0 && !c.settings.Show && !c.locked {
					c.handle("toggle")
					c.view.Eval(`window.hoverLyrics(true)`)
					stage = "reopened"
				}
			}
		}
		time.AfterFunc(60*time.Millisecond, func() { w.Dispatch(tick) })
	}
	w.Dispatch(tick)
	w.Run()
	if len(handlers) != 0 || m.trayVisible {
		t.Error("native window resources still registered after exit")
	}
	if stage != "done" {
		t.Errorf("incomplete WebView test at %s", stage)
	}
}

// JS 的 click() 在控制器不可见时也能成功。验证横向工具栏实际命中 WebView2 子窗口，
// 而不是只有字形遮罩的 STATIC 宿主，或穿透到桌面上的其他窗口。
func toolbarHit(hwnd uintptr, r lyricsRect) bool {
	x, y := (r.left+r.right)/2, r.top+(r.bottom-r.top)*20/182
	const wmNCHitTest = 0x84
	hit, _, _ := procSendMessageW.Call(hwnd, wmNCHitTest, 0, uintptr(uint16(x))|uintptr(uint16(y))<<16)
	if hit != 1 {
		return false
	} // HTCLIENT
	fromPoint := user32.NewProc("WindowFromPoint")
	var child uintptr
	if unsafe.Sizeof(uintptr(0)) == 8 {
		child, _, _ = fromPoint.Call(uintptr(uint64(uint32(x)) | uint64(uint32(y))<<32))
	} else {
		child, _, _ = fromPoint.Call(uintptr(x), uintptr(y))
	}
	ok, _, _ := user32.NewProc("IsChild").Call(hwnd, child)
	return ok != 0
}

package winui

import (
	"errors"
	"fmt"
	"unsafe"

	"github.com/guohuiyuan/go-music-dl/internal/desktopassets"
	"github.com/jchv/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

var (
	procCreateWindowExW            = user32.NewProc("CreateWindowExW")
	procDestroyWindow              = user32.NewProc("DestroyWindow")
	procSetWindowPos               = user32.NewProc("SetWindowPos")
	procGetWindowRect              = user32.NewProc("GetWindowRect")
	procGetWindowLongW             = user32.NewProc("GetWindowLongW")
	procSetWindowLongW             = user32.NewProc("SetWindowLongW")
	procSetLayeredWindowAttributes = user32.NewProc("SetLayeredWindowAttributes")
	procSetTimer                   = user32.NewProc("SetTimer")
	procKillTimer                  = user32.NewProc("KillTimer")
	procGetAsyncKeyState           = user32.NewProc("GetAsyncKeyState")
	procMonitorFromRect            = user32.NewProc("MonitorFromRect")
	procMonitorFromWindow          = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW            = user32.NewProc("GetMonitorInfoW")
	procGetDPIForWindow            = user32.NewProc("GetDpiForWindow")
)

type lyricsMonitor struct {
	size         uint32
	screen, work lyricsRect
	flags        uint32
}

// 关闭歌词只隐藏弹窗，避免第二个顶层 WebView 关闭时发出 WM_QUIT，结束主消息循环。
func (c *lyricsController) handleWindow(msg, wp, _ uintptr) bool {
	switch msg {
	case wmClose:
		c.enqueue("hide")
		return true
	case 0x0005: // WM_SIZE
		c.view.Resize()
	case 0x0113: // WM_TIMER
		if wp == dragTimerID && c.dragOffset != nil {
			c.moveWithCursor()
			return true
		}
	}
	return false
}

func (c *lyricsController) create() error {
	const exToolNoActivateTopmost = 0x08000088
	// STATIC 默认把鼠标事件穿透给下层窗口。只在锁定时由 setClickThrough 开启穿透。
	const popup = 0x80000000        // WS_POPUP
	const clipChildren = 0x02000000 // WS_CLIPCHILDREN
	const notify = 0x0100           // SS_NOTIFY
	class, _ := windows.UTF16PtrFromString("STATIC")
	title, _ := windows.UTF16PtrFromString("MusicDL 桌面歌词")
	hwnd, _, err := procCreateWindowExW.Call(
		exToolNoActivateTopmost, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)),
		popup|clipChildren|notify, 0, 0, 1, 1, 0, 0, 0, 0,
	)
	if hwnd == 0 {
		return fmt.Errorf("create lyrics popup: %w", err)
	}
	c.hwnd = hwnd
	c.view = edge.NewChromium()
	c.view.MessageCallback = c.enqueue
	if err := c.place(); err != nil {
		c.destroy()
		return err
	}
	if !c.view.Embed(hwnd) || !attachWindow(hwnd, c.handleWindow) {
		c.destroy()
		return errors.New("cannot attach lyrics WebView2")
	}
	c.view.Resize()
	if settings, err := c.view.GetSettings(); err == nil {
		_ = settings.PutAreDefaultContextMenusEnabled(false)
		_ = settings.PutAreDevToolsEnabled(false)
	}
	c.view.NavigateToString(desktopassets.LyricsHTML)
	return nil
}

func (c *lyricsController) destroy() {
	if c.hwnd == 0 {
		return
	}
	detachWindow(c.hwnd)
	c.view.MessageCallback = nil
	procDestroyWindow.Call(c.hwnd)
	c.hwnd = 0
	c.ready = false
}

func (c *lyricsController) bounds() (r lyricsRect, ok bool) {
	result, _, _ := procGetWindowRect.Call(c.hwnd, uintptr(unsafe.Pointer(&r)))
	return r, result != 0
}

func (c *lyricsController) remember() {
	if c.hwnd != 0 {
		if r, ok := c.bounds(); ok {
			c.settings.remember(r.left, r.top)
		}
	}
}

func (c *lyricsController) place() error {
	var monitor uintptr
	if x, y := c.settings.position(); x != nil && y != nil {
		at := lyricsRect{*x, *y, *x + 1, *y + 1}
		monitor, _, _ = procMonitorFromRect.Call(uintptr(unsafe.Pointer(&at)), 0)
	}
	// 上次使用的显示器可能已断开，回退到当前窗口所在屏幕。
	restore := monitor != 0
	if !restore {
		anchor := c.mainHWND
		if c.ready {
			anchor = c.hwnd
		}
		monitor, _, _ = procMonitorFromWindow.Call(anchor, 2) // MONITOR_DEFAULTTONEAREST
	}
	var info lyricsMonitor
	info.size = uint32(unsafe.Sizeof(info))
	if ok, _, err := procGetMonitorInfoW.Call(monitor, uintptr(unsafe.Pointer(&info))); ok == 0 {
		return fmt.Errorf("lyrics monitor: %w", err)
	}
	dpi := int32(96)
	if procGetDPIForWindow.Find() == nil {
		if d, _, _ := procGetDPIForWindow.Call(c.hwnd); d > 0 {
			dpi = int32(d)
		}
	}
	r := c.settings.layout(info.work, dpi, restore)
	const topmost = ^uintptr(0)
	const noActivate = 0x10
	ok, _, err := procSetWindowPos.Call(c.hwnd, topmost,
		uintptr(r.left), uintptr(r.top), uintptr(r.right-r.left), uintptr(r.bottom-r.top), noActivate,
	)
	if ok == 0 {
		return fmt.Errorf("position lyrics: %w", err)
	}
	return nil
}

func (c *lyricsController) setClickThrough(locked bool) {
	const exStyle = ^uintptr(19) // GWL_EXSTYLE (-20)
	const layeredTransparent = 0x80000 | 0x20
	style, _, _ := procGetWindowLongW.Call(c.hwnd, exStyle)
	style &^= layeredTransparent
	if locked {
		style |= layeredTransparent
	}
	procSetWindowLongW.Call(c.hwnd, exStyle, style)
	if locked {
		procSetLayeredWindowAttributes.Call(c.hwnd, 0, 255, 2)
	}
}

func (c *lyricsController) updateHover() {
	if c.dragOffset != nil || c.locked || !c.settings.Show || !c.ready {
		return
	}
	var p winPoint
	r, ok := c.bounds()
	if !ok {
		return
	}
	if ok, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&p))); ok == 0 {
		return
	}
	inside := p.X >= r.left && p.X < r.right && p.Y >= r.top && p.Y < r.bottom
	if inside != c.hover {
		c.hover = inside
		c.view.Eval(fmt.Sprintf("window.hoverLyrics?.(%t)", inside))
	}
}

const dragTimerID = 0x4d44

// WebView2 持有鼠标捕获，光标经过字形之间的透明区域时宿主收不到 WM_MOUSEMOVE。
// 仅在拖动期间由 UI 线程跟踪屏幕坐标，不激活窗口，也不依赖标题栏拖动消息。
func (c *lyricsController) startDrag(offset winPoint) {
	r, ok := c.bounds()
	if !ok || c.dragOffset != nil || offset.X < 0 || offset.Y < 0 || offset.X >= r.right-r.left || offset.Y >= r.bottom-r.top {
		return
	}
	if id, _, _ := procSetTimer.Call(c.hwnd, dragTimerID, 16, 0); id == 0 {
		return
	}
	c.dragOffset = &offset
	c.moveWithCursor()
}

func (c *lyricsController) moveWithCursor() {
	var p winPoint
	if ok, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&p))); ok == 0 {
		c.stopDrag()
		return
	}
	const flags = 0x0001 | 0x0004 | 0x0010 // SWP_NOSIZE | SWP_NOZORDER | SWP_NOACTIVATE
	x, y := p.X-c.dragOffset.X, p.Y-c.dragOffset.Y
	procSetWindowPos.Call(c.hwnd, 0, uintptr(x), uintptr(y), 0, 0, flags)
	if down, _, _ := procGetAsyncKeyState.Call(1); down&0x8000 == 0 {
		c.stopDrag()
		c.remember()
		c.settings.save(c.path)
		_ = c.view.NotifyParentWindowPositionChanged()
	}
}

func (c *lyricsController) stopDrag() {
	if c.dragOffset != nil {
		procKillTimer.Call(c.hwnd, dragTimerID)
		c.dragOffset = nil
	}
}

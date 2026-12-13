// Package winui 管理 Windows 桌面窗口、系统集成和桌面歌词。
package winui

import (
	"fmt"
	"log"
	"os/exec"
	"sync/atomic"
	"syscall"
	"unsafe"

	"github.com/guohuiyuan/go-music-dl/core"
	"github.com/guohuiyuan/go-music-dl/internal/web"
	"github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

const (
	wmClose     = 0x0010
	wmNCDestroy = 0x0082
	wmCommand   = 0x0111
	wmHotKey    = 0x0312
	wmApp       = 0x8000
	swHide      = 0
	swShow      = 5
	swRestore   = 9
)

var (
	user32                   = windows.NewLazySystemDLL("user32.dll")
	comctl32                 = windows.NewLazySystemDLL("comctl32.dll")
	procSetWindowSubclass    = comctl32.NewProc("SetWindowSubclass")
	procRemoveWindowSubclass = comctl32.NewProc("RemoveWindowSubclass")
	procDefSubclassProc      = comctl32.NewProc("DefSubclassProc")
	procPostMessageW         = user32.NewProc("PostMessageW")
	procRegisterWindowMsgW   = user32.NewProc("RegisterWindowMessageW")
	procShowWindow           = user32.NewProc("ShowWindow")
	procIsWindowVisible      = user32.NewProc("IsWindowVisible")
	procIsIconic             = user32.NewProc("IsIconic")
	procSetForegroundWindow  = user32.NewProc("SetForegroundWindow")
	procGetCursorPos         = user32.NewProc("GetCursorPos")
	procRegisterHotKey       = user32.NewProc("RegisterHotKey")
	procUnregisterHotKey     = user32.NewProc("UnregisterHotKey")
)

type winPoint struct{ X, Y int32 }

// 主窗口和歌词窗口各挂一次回调。注册、分发和销毁都在同一个 UI 线程，
// 只把 HWND 交给 Win32，不在系统回调参数里长期保存 Go 指针。
type messageHandler func(msg, wp, lp uintptr) bool

var handlers = make(map[uintptr]messageHandler)
var subclassProc uintptr

func init() {
	subclassProc = syscall.NewCallback(func(hwnd, msg, wp, lp, _, _ uintptr) uintptr {
		if handle := handlers[hwnd]; handle != nil {
			if msg == wmNCDestroy {
				detachWindow(hwnd)
			}
			if handle(msg, wp, lp) {
				return 0
			}
		}
		result, _, _ := procDefSubclassProc.Call(hwnd, msg, wp, lp)
		return result
	})
}

func attachWindow(hwnd uintptr, handle messageHandler) bool {
	if ok, _, _ := procSetWindowSubclass.Call(hwnd, subclassProc, 1, 0); ok == 0 {
		return false
	}
	handlers[hwnd] = handle
	return true
}

func detachWindow(hwnd uintptr) {
	if handlers[hwnd] != nil {
		delete(handlers, hwnd)
		procRemoveWindowSubclass.Call(hwnd, subclassProc, 1)
	}
}

type mainWindow struct {
	view                 webview2.WebView
	hwnd                 uintptr
	icons                appIcons
	lyrics               *lyricsController
	toolbar              taskbarToolbar
	taskbarCreated       uintptr
	trayVisible, exiting bool
	// 设置观察器可能由 HTTP 服务线程调用，其他字段只在 UI 线程访问。
	closeToTray, autoStart atomic.Bool
}

// Run 在当前 UI 线程运行主窗口，直到用户明确退出。
func (i *Instance) Run(dataDir, target string) {
	settings := core.GetWebSettings()
	if settings.AutoStart {
		if err := syncWindowsAutoStart(true, settings.StartMinimized); err != nil {
			log.Printf("sync Windows autostart failed: %v", err)
		}
	}
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		WindowOptions: webview2.WindowOptions{
			Title:  "music-dl-desktop-go",
			Width:  1350,
			Height: 780,
			IconId: appIconResource,
			Center: true,
		},
	})

	if w == nil {
		const download = "https://developer.microsoft.com/microsoft-edge/webview2/"
		title, _ := windows.UTF16PtrFromString("music-dl")
		text, _ := windows.UTF16PtrFromString("无法打开 WebView2。点击确定前往下载运行时。\n" + download)
		result, _, _ := user32.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)), 1)
		if result == 1 {
			_ = exec.Command("cmd", "/c", "start", download).Start()
		}
		return
	}
	defer w.Destroy()
	w.SetSize(1350, 780, webview2.HintNone)
	m := installWindow(w, dataDir, settings)
	defer m.close()
	web.SetDesktopSettingsObserver(m.applySettings)
	defer web.SetDesktopSettingsObserver(nil)
	w.Navigate(target)
	// 托盘创建失败时必须留下可操作的窗口。
	if m.trayVisible && (i.minimized || settings.StartMinimized) {
		procShowWindow.Call(m.hwnd, swHide)
	}
	i.listen(func() { w.Dispatch(m.show) })
	w.Run()
}

func installWindow(w webview2.WebView, dir string, settings core.WebSettings) *mainWindow {
	m := &mainWindow{view: w, hwnd: uintptr(w.Window())}
	m.icons = installAppIcons(m.hwnd)
	m.closeToTray.Store(settings.CloseToTray)
	m.autoStart.Store(settings.AutoStart)
	if !attachWindow(m.hwnd, m.handle) {
		log.Print("native window controls unavailable")
		return m
	}
	name, _ := windows.UTF16PtrFromString("TaskbarCreated")
	m.taskbarCreated, _, _ = procRegisterWindowMsgW.Call(uintptr(unsafe.Pointer(name)))
	m.restoreTray()
	if err := m.toolbar.install(w, m.hwnd); err != nil {
		log.Printf("taskbar toolbar: %v", err)
	}
	lyrics, err := installLyrics(w, dir)
	if err != nil {
		log.Printf("desktop lyrics: %v", err)
		return m
	}
	m.lyrics = lyrics
	const modCtrlAltNoRepeat = 0x4003
	for id, key := range map[uintptr]uintptr{trayMenuLyrics: 'L', trayMenuLock: 'K'} {
		if ok, _, err := procRegisterHotKey.Call(m.hwnd, id, modCtrlAltNoRepeat, key); ok == 0 {
			log.Printf("Ctrl+Alt+%c unavailable: %v", key, err)
		}
	}
	return m
}

func (m *mainWindow) applySettings(s core.WebSettings) {
	m.closeToTray.Store(s.CloseToTray)
	m.autoStart.Store(s.AutoStart)
	if err := syncWindowsAutoStart(s.AutoStart, s.StartMinimized); err != nil {
		log.Printf("sync Windows autostart failed: %v", err)
	}
}

func (m *mainWindow) show() {
	if m.exiting {
		return
	}
	procShowWindow.Call(m.hwnd, swShow)
	if iconic, _, _ := procIsIconic.Call(m.hwnd); iconic != 0 {
		procShowWindow.Call(m.hwnd, swRestore)
	}
	procSetForegroundWindow.Call(m.hwnd)
}

func (m *mainWindow) handle(msg, wp, lp uintptr) bool {
	switch msg {
	case wmClose:
		if !m.exiting && m.trayVisible && m.closeToTray.Load() {
			procShowWindow.Call(m.hwnd, swHide)
			return true
		}
		m.exiting = true
		m.removeTray()
	case wmNCDestroy:
		m.close()
	case wmCommand:
		if action := taskbarActionFromCommand(wp); action != "" {
			controlPlayer(m.view, action)
			return true
		}
	case taskbarToolbarInitMsg:
		m.toolbar.initialize()
		return true
	case trayCallbackMsg:
		switch lp & 0xffff {
		case wmLButtonUp, wmLButtonDblClk:
			m.show()
		case wmRButtonUp, wmContextMenu:
			m.showContextMenu()
		}
		return true
	case wmHotKey:
		if m.lyrics == nil {
			return false
		}
		switch wp {
		case trayMenuLyrics:
			m.lyrics.enqueue("toggle")
			return true
		case trayMenuLock:
			m.lyrics.enqueue("lock")
			return true
		}
	default:
		// Explorer 重启时，托盘图标和缩略图按钮必须一起恢复。
		if msg != 0 && msg == m.taskbarCreated && !m.exiting {
			m.restoreTray()
			m.toolbar.release()
			m.toolbar.initialize()
			return true
		}
	}
	return false
}

func (m *mainWindow) close() {
	if m.hwnd == 0 {
		return
	}
	m.exiting = true
	detachWindow(m.hwnd)
	m.removeTray()
	if m.lyrics != nil {
		procUnregisterHotKey.Call(m.hwnd, trayMenuLyrics)
		procUnregisterHotKey.Call(m.hwnd, trayMenuLock)
		m.lyrics.close()
	}
	m.toolbar.release()
	m.toolbar.icons.destroy()
	m.icons.close()
	m.hwnd = 0
}

func controlPlayer(w webview2.WebView, action taskbarAction) {
	w.Eval(fmt.Sprintf(`window.musicDlTaskbarControl?.(%q)`, action))
}

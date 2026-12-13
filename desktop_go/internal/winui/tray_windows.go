package winui

import (
	"fmt"
	"log"
	"unsafe"

	"github.com/guohuiyuan/go-music-dl/core"
	"github.com/guohuiyuan/go-music-dl/internal/web"
	"golang.org/x/sys/windows"
)

const (
	trayCallbackMsg = wmApp + 0x422
	trayIconID      = 1
	wmNull          = 0x0000
	wmLButtonUp     = 0x0202
	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205
	wmContextMenu   = 0x007B

	nimAdd    = 0x00000000
	nimModify = 1
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004

	mfString       uintptr = 0x00000000
	mfChecked      uintptr = 0x00000008
	mfSeparator    uintptr = 0x00000800
	tpmRightAlign  uintptr = 0x0008
	tpmBottomAlign uintptr = 0x0020
	tpmReturnCmd   uintptr = 0x0100
	tpmRightBtn    uintptr = 0x0002

	trayMenuShowHide  uintptr = 40001
	trayMenuPlayPause uintptr = 40002
	trayMenuPrevious  uintptr = 40003
	trayMenuNext      uintptr = 40004
	trayMenuLAN       uintptr = 40005
	trayMenuAutoStart uintptr = 40006
	trayMenuExit      uintptr = 40007
	trayMenuLyrics    uintptr = 40008
	trayMenuLock      uintptr = 40009
)

var (
	procShellNotifyIconW = windows.NewLazySystemDLL("shell32.dll").NewProc("Shell_NotifyIconW")
	procCreatePopupMenu  = user32.NewProc("CreatePopupMenu")
	procAppendMenuW      = user32.NewProc("AppendMenuW")
	procTrackPopupMenu   = user32.NewProc("TrackPopupMenu")
	procDestroyMenu      = user32.NewProc("DestroyMenu")
)

type notifyIconDataW struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UTimeoutOrVer    uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         windows.GUID
	HBalloonIcon     uintptr
}

func (t *mainWindow) restoreTray() {
	data := notifyIconDataW{
		CbSize:           uint32(unsafe.Sizeof(notifyIconDataW{})),
		HWnd:             t.hwnd,
		UID:              trayIconID,
		UFlags:           nifMessage | nifIcon | nifTip,
		UCallbackMessage: trayCallbackMsg,
		HIcon:            t.icons.small.handle,
	}
	tip, _ := windows.UTF16FromString("music-dl")
	copy(data.SzTip[:], tip)
	// Explorer 可能重复广播 TaskbarCreated。先更新已有的 HWND + ID，找不到才新增。
	ok, _, _ := procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&data)))
	if ok == 0 {
		ok, _, _ = procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&data)))
	}
	t.trayVisible = ok != 0
	if !t.trayVisible {
		log.Print("system tray unavailable")
		t.show()
	}
}

func (t *mainWindow) removeTray() {
	if !t.trayVisible {
		return
	}
	data := notifyIconDataW{CbSize: uint32(unsafe.Sizeof(notifyIconDataW{})), HWnd: t.hwnd, UID: trayIconID}
	procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&data)))
	t.trayVisible = false
}

func (t *mainWindow) showContextMenu() {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)

	visible, _, _ := procIsWindowVisible.Call(t.hwnd)
	showLabel := "显示主窗口"
	if visible != 0 {
		showLabel = "隐藏到系统托盘"
	}
	appendTrayMenuItem(menu, mfString, trayMenuShowHide, showLabel)
	appendTrayMenuItem(menu, mfSeparator, 0, "")
	appendTrayMenuItem(menu, mfString, trayMenuPlayPause, "播放 / 暂停")
	appendTrayMenuItem(menu, mfString, trayMenuPrevious, "上一首")
	appendTrayMenuItem(menu, mfString, trayMenuNext, "下一首")
	appendTrayMenuItem(menu, mfSeparator, 0, "")

	if t.lyrics != nil {
		label := "显示桌面歌词"
		if t.lyrics.settings.Show {
			label = "隐藏桌面歌词"
		}
		appendTrayMenuItem(menu, mfString, trayMenuLyrics, label+"\tCtrl+Alt+L")
		if t.lyrics.settings.Show {
			lockLabel := "锁定歌词"
			if t.lyrics.locked {
				lockLabel = "解锁歌词"
			}
			appendTrayMenuItem(menu, mfString, trayMenuLock, lockLabel+"\tCtrl+Alt+K")
		}
		appendTrayMenuItem(menu, mfSeparator, 0, "")
	}
	lanInfo := web.CurrentLanControlInfo()
	lanFlags := mfString
	lanLabel := "局域网远程控制"
	if lanInfo.Enabled {
		lanFlags |= mfChecked
		if len(lanInfo.RemoteURLs) > 0 {
			lanLabel = fmt.Sprintf("局域网遥控 (%s)", lanInfo.RemoteURLs[0])
		} else {
			lanLabel = "局域网远程控制（已开启）"
		}
	}
	appendTrayMenuItem(menu, lanFlags, trayMenuLAN, lanLabel)

	autoStartFlags := mfString
	if t.autoStart.Load() {
		autoStartFlags |= mfChecked
	}
	appendTrayMenuItem(menu, autoStartFlags, trayMenuAutoStart, "随 Windows 开机自启")
	appendTrayMenuItem(menu, mfSeparator, 0, "")
	appendTrayMenuItem(menu, mfString, trayMenuExit, "退出 music-dl")

	var pt winPoint
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(t.hwnd)

	cmd, _, _ := procTrackPopupMenu.Call(
		menu,
		tpmRightAlign|tpmBottomAlign|tpmReturnCmd|tpmRightBtn,
		uintptr(pt.X),
		uintptr(pt.Y),
		0,
		t.hwnd,
		0,
	)
	procPostMessageW.Call(t.hwnd, wmNull, 0, 0)

	switch cmd {
	case trayMenuShowHide:
		if visible != 0 {
			procShowWindow.Call(t.hwnd, swHide)
		} else {
			t.show()
		}
	case trayMenuPlayPause:
		controlPlayer(t.view, taskbarActionToggle)
	case trayMenuPrevious:
		controlPlayer(t.view, taskbarActionPrevious)
	case trayMenuNext:
		controlPlayer(t.view, taskbarActionNext)
	case trayMenuLyrics:
		t.lyrics.enqueue("toggle")
	case trayMenuLock:
		t.lyrics.enqueue("lock")
	case trayMenuLAN:
		if lanInfo.Enabled && len(lanInfo.RemoteURLs) > 0 {
			go core.OpenBrowser(lanInfo.RemoteURLs[0])
			return
		}
		go toggleSetting(func(s *core.WebSettings) { s.LanControlEnabled = !s.LanControlEnabled })
	case trayMenuAutoStart:
		go toggleSetting(func(s *core.WebSettings) { s.AutoStart = !s.AutoStart })
	case trayMenuExit:
		t.exiting = true
		procPostMessageW.Call(t.hwnd, wmClose, 0, 0)
	}
}

// 写设置可能涉及磁盘和局域网服务重启，不阻塞菜单的消息循环。
func toggleSetting(change func(*core.WebSettings)) {
	if _, err := web.UpdateDesktopSettings(change); err != nil {
		log.Printf("update tray settings: %v", err)
	}
}

func appendTrayMenuItem(menu uintptr, flags uintptr, id uintptr, text string) {
	if flags&mfSeparator != 0 {
		procAppendMenuW.Call(menu, mfSeparator, 0, 0)
		return
	}
	ptr, err := windows.UTF16PtrFromString(text)
	if err != nil {
		return
	}
	procAppendMenuW.Call(menu, flags, id, uintptr(unsafe.Pointer(ptr)))
}

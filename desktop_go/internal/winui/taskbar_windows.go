package winui

import (
	"fmt"
	"log"
	"syscall"
	"unsafe"

	"github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

const (
	taskbarButtonPrevious uint32 = 0xE001
	taskbarButtonToggle   uint32 = 0xE002
	taskbarButtonNext     uint32 = 0xE003

	thbIcon    uint32 = 0x2
	thbTooltip uint32 = 0x4
	thbFlags   uint32 = 0x8

	thbfEnabled  uint32 = 0x0
	thbfDisabled uint32 = 0x1

	thbnClicked           uint32 = 0x1800
	taskbarToolbarInitMsg        = wmApp + 0x421
	// ITaskbarList3 的虚表序号，包含继承的 IUnknown 和 ITaskbarList 方法。
	comRelease            = 2
	hrInit                = 3
	thumbBarAddButtons    = 15
	thumbBarUpdateButtons = 16
)

var (
	taskbarOle32         = windows.NewLazySystemDLL("ole32.dll")
	procCoInitializeEx   = taskbarOle32.NewProc("CoInitializeEx")
	procCoCreateInstance = taskbarOle32.NewProc("CoCreateInstance")
	procCoUninitialize   = taskbarOle32.NewProc("CoUninitialize")

	clsidTaskbarList = windows.GUID{
		Data1: 0x56FDF344,
		Data2: 0xFD6D,
		Data3: 0x11D0,
		Data4: [8]byte{0x95, 0x8A, 0x00, 0x60, 0x97, 0xC9, 0xA0, 0x90},
	}
	iidTaskbarList3 = windows.GUID{
		Data1: 0xEA1AFB91,
		Data2: 0x9E28,
		Data3: 0x4B86,
		Data4: [8]byte{0x90, 0xE9, 0x9E, 0x9F, 0x8A, 0x5E, 0xEF, 0xAF},
	}
)

type taskbarAction string

const (
	taskbarActionPrevious taskbarAction = "previous"
	taskbarActionToggle   taskbarAction = "toggle"
	taskbarActionNext     taskbarAction = "next"
)

// THUMBBUTTON 以数组传给 Explorer，尾部填充必须计入元素步长。
type thumbButton struct {
	Mask, ID, Bmp uint32
	Icon          uintptr
	Tip           [260]uint16
	Flags         uint32
	_             [4]byte
}

type taskbarToolbar struct {
	hwnd               uintptr
	icons              taskbarIcons
	com                *taskbarList
	coInitialized      bool
	hasTracks, playing bool
}

type taskbarList struct{ vtable *[18]uintptr }

func (t *taskbarToolbar) install(w webview2.WebView, hwnd uintptr) error {
	icons, err := createTaskbarIcons()
	if err != nil {
		return err
	}
	// 只在 UI 线程修改播放状态和操作 COM 对象。Explorer 重建后沿用最近一次状态。
	err = w.Bind("musicDlTaskbarState", func(tracks, playing bool) {
		w.Dispatch(func() {
			playing = tracks && playing
			if t.hasTracks == tracks && t.playing == playing {
				return
			}
			t.hasTracks, t.playing = tracks, playing
			if t.com != nil {
				t.sendButtons(thumbBarUpdateButtons)
			}
		})
	})
	if err != nil {
		icons.destroy()
		return fmt.Errorf("bind playback state: %w", err)
	}
	t.hwnd, t.icons = hwnd, icons
	t.initialize()
	// 主窗口刚创建时 Explorer 可能还没有任务栏按钮。消息循环开始后重试一次。
	procPostMessageW.Call(hwnd, taskbarToolbarInitMsg, 0, 0)
	return nil
}

func (t *taskbarToolbar) initialize() {
	if t.hwnd == 0 || t.com != nil {
		return
	}
	if err := t.createTaskbarList(); err != nil {
		log.Printf("taskbar toolbar: %v", err)
		t.release()
		return
	}
	if !t.sendButtons(thumbBarAddButtons) {
		t.release()
	}
}

func (t *taskbarToolbar) sendButtons(method int) bool {
	buttons := makeThumbButtons(t.hasTracks, t.playing, t.icons)
	hr, _, _ := syscall.SyscallN(t.com.vtable[method], uintptr(unsafe.Pointer(t.com)),
		t.hwnd, uintptr(len(buttons)), uintptr(unsafe.Pointer(&buttons[0])),
	)
	if hr != 0 {
		log.Printf("ITaskbarList3 method %d failed: 0x%08X", method, uint32(hr))
	}
	return hr == 0
}

func (t *taskbarToolbar) createTaskbarList() error {
	hr, _, _ := procCoInitializeEx.Call(0, uintptr(windows.COINIT_APARTMENTTHREADED))
	switch uint32(hr) {
	case 0, uint32(windows.S_FALSE):
		t.coInitialized = true
	case uint32(windows.RPC_E_CHANGED_MODE): // 沿用已有的线程模型，不配对调用 CoUninitialize。
	default:
		return fmt.Errorf("CoInitializeEx failed: 0x%08X", uint32(hr))
	}
	var list *taskbarList
	hr, _, _ = procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidTaskbarList)), 0, uintptr(windows.CLSCTX_INPROC_SERVER),
		uintptr(unsafe.Pointer(&iidTaskbarList3)), uintptr(unsafe.Pointer(&list)),
	)
	if hr != 0 || list == nil {
		return fmt.Errorf("CoCreateInstance(ITaskbarList3) failed: 0x%08X", uint32(hr))
	}
	t.com = list
	hr, _, _ = syscall.SyscallN(list.vtable[hrInit], uintptr(unsafe.Pointer(list)))
	if hr != 0 {
		return fmt.Errorf("ITaskbarList3.HrInit failed: 0x%08X", uint32(hr))
	}
	return nil
}

func (t *taskbarToolbar) release() {
	if t.com != nil {
		syscall.SyscallN(t.com.vtable[comRelease], uintptr(unsafe.Pointer(t.com)))
		t.com = nil
	}
	if t.coInitialized {
		procCoUninitialize.Call()
		t.coInitialized = false
	}
}

func taskbarActionFromCommand(wParam uintptr) taskbarAction {
	if uint32(wParam>>16) != thbnClicked {
		return ""
	}
	switch uint32(wParam & 0xFFFF) {
	case taskbarButtonPrevious:
		return taskbarActionPrevious
	case taskbarButtonToggle:
		return taskbarActionToggle
	case taskbarButtonNext:
		return taskbarActionNext
	default:
		return ""
	}
}

func makeThumbButtons(hasTracks, playing bool, icons taskbarIcons) [3]thumbButton {
	toggleIcon := icons.play
	toggleTip := "播放"
	if playing {
		toggleIcon = icons.pause
		toggleTip = "暂停"
	}
	return [3]thumbButton{
		newThumbButton(taskbarButtonPrevious, "上一首", icons.previous, hasTracks),
		newThumbButton(taskbarButtonToggle, toggleTip, toggleIcon, hasTracks),
		newThumbButton(taskbarButtonNext, "下一首", icons.next, hasTracks),
	}
}

func newThumbButton(id uint32, tip string, icon uintptr, enabled bool) thumbButton {
	button := thumbButton{
		Mask:  thbIcon | thbTooltip | thbFlags,
		ID:    id,
		Icon:  icon,
		Flags: thbfEnabled,
	}
	if !enabled {
		button.Flags = thbfDisabled
	}
	label, err := windows.UTF16FromString(tip)
	if err == nil {
		copy(button.Tip[:len(button.Tip)-1], label)
	}
	return button
}

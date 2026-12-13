package winui

import (
	"fmt"
	"unsafe"

	"github.com/guohuiyuan/go-music-dl/winres"
	"golang.org/x/sys/windows"
)

const (
	appIconResource = 2
	imageIcon       = 1
	lrDefaultColor  = 0
	idiApplication  = 32512
)

var (
	procGetModuleHandleW         = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW")
	procLoadImageW               = user32.NewProc("LoadImageW")
	procLoadIconW                = user32.NewProc("LoadIconW")
	procCreateIcon               = user32.NewProc("CreateIcon")
	procDestroyIcon              = user32.NewProc("DestroyIcon")
	procGetSystemMetrics         = user32.NewProc("GetSystemMetrics")
	procCreateIconFromResourceEx = user32.NewProc("CreateIconFromResourceEx")
	procSendMessageW             = user32.NewProc("SendMessageW")
)

// 主窗口和托盘共用图标。只释放自行创建的句柄，不能销毁系统共享图标。
type appIcon struct {
	handle uintptr
	owned  bool
}
type appIcons struct{ small, large appIcon }

func loadAppIcon(cx, cy uintptr) appIcon {
	width, _, _ := procGetSystemMetrics.Call(cx)
	height, _, _ := procGetSystemMetrics.Call(cy)
	// 直接从项目 PNG 生成对应 DPI 的图标，无需依赖打包时的资源文件。
	icon, _, _ := procCreateIconFromResourceEx.Call(
		uintptr(unsafe.Pointer(&winres.IconPNG[0])), uintptr(len(winres.IconPNG)),
		1, 0x00030000, width, height, lrDefaultColor,
	)
	if icon != 0 {
		return appIcon{icon, true}
	}
	hInst, _, _ := procGetModuleHandleW.Call(0)
	if hInst != 0 {
		icon, _, _ := procLoadImageW.Call(hInst, appIconResource, imageIcon, width, height, lrDefaultColor)
		if icon != 0 {
			return appIcon{icon, true}
		}
	}
	icon, _, _ = procLoadIconW.Call(0, idiApplication)
	return appIcon{icon, false}
}

func installAppIcons(hwnd uintptr) appIcons {
	const wmSetIcon = 0x80
	icons := appIcons{small: loadAppIcon(49, 50), large: loadAppIcon(11, 12)} // SM_CXSMICON / SM_CXICON
	procSendMessageW.Call(hwnd, wmSetIcon, 0, icons.small.handle)
	procSendMessageW.Call(hwnd, wmSetIcon, 1, icons.large.handle)
	return icons
}

func (icons appIcons) close() {
	for _, icon := range []appIcon{icons.small, icons.large} {
		if icon.owned {
			procDestroyIcon.Call(icon.handle)
		}
	}
}

type taskbarIcons struct {
	previous uintptr
	play     uintptr
	pause    uintptr
	next     uintptr
}

// 固定的 16×16 单色图标，. 透明、+ 黑色轮廓、# 白色填充。
// 每列依次为上一首、播放、暂停、下一首。
var buttonPixels = [16][4]string{
	{"................", "................", "................", "................"},
	{"................", "................", "................", "................"},
	{"................", "................", "....+......+....", "................"},
	{"...++......++...", "....+++.........", "...+#+....+#+...", "....++......++.."},
	{"...+#+.....++...", "....+##+........", "...+#+....+#+...", "....+#+.....++.."},
	{"...+##++...++...", "....+###++......", "...+#+....+#+...", "....+##++...++.."},
	{"...+####+..++...", "....+#####+.....", "...+#+....+#+...", "....+####+..++.."},
	{"...+#####+.++...", "....+######++...", "...+#+....+#+...", "....+#####+.++.."},
	{"...+#####+.++...", "....+#######+...", "...+#+....+#+...", "....+#####+.++.."},
	{"...+####++.++...", "....+######++...", "...+#+....+#+...", "....+####++.++.."},
	{"...+###+...++...", "....+####++.....", "...+#+....+#+...", "....+###+...++.."},
	{"...+##+....++...", "....+##++.......", "...+#+....+#+...", "....+##+....++.."},
	{"...+++.....++...", "....+++.........", "...+#+....+#+...", "....+++.....++.."},
	{"................", "................", "....+......+....", "................"},
	{"................", "................", "................", "................"},
	{"................", "................", "................", "................"},
}

func createTaskbarIcons() (taskbarIcons, error) {
	var icons taskbarIcons
	for col, handle := range []*uintptr{&icons.previous, &icons.play, &icons.pause, &icons.next} {
		// 保持原位图的存储顺序：从底行开始，每行占四字节，最高位在左。
		var andBits, xorBits [64]byte
		for i := range andBits {
			andBits[i] = 0xff
		}
		for y, row := range buttonPixels {
			for x, pixel := range row[col] {
				i, bit := (15-y)*4+x/8, byte(0x80>>(x%8))
				if pixel != '.' {
					andBits[i] &^= bit
				}
				if pixel == '#' {
					xorBits[i] |= bit
				}
			}
		}
		icon, _, err := procCreateIcon.Call(0, 16, 16, 1, 1,
			uintptr(unsafe.Pointer(&andBits[0])), uintptr(unsafe.Pointer(&xorBits[0])),
		)
		if icon == 0 {
			icons.destroy()
			return taskbarIcons{}, fmt.Errorf("CreateIcon: %w", err)
		}
		*handle = icon
	}
	return icons, nil
}

func (icons *taskbarIcons) destroy() {
	for _, icon := range []uintptr{icons.previous, icons.play, icons.pause, icons.next} {
		if icon != 0 {
			procDestroyIcon.Call(icon)
		}
	}
	*icons = taskbarIcons{}
}

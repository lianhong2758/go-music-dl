package winui

import (
	"encoding/json"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	lyricsGDI           = windows.NewLazySystemDLL("gdi32.dll")
	procCreateRectRgn   = lyricsGDI.NewProc("CreateRectRgn")
	procExtCreateRegion = lyricsGDI.NewProc("ExtCreateRegion")
	procDeleteObject    = lyricsGDI.NewProc("DeleteObject")
	procSetWindowRgn    = user32.NewProc("SetWindowRgn")
)

// 将 Canvas 输出的水平连续像素段转换为 RGNDATA。行按 Y 递增，同一行内不能重叠。
func lyricsRegionData(mask string) []int32 {
	var runs [][3]int32
	if len(mask) > 2_000_000 || json.Unmarshal([]byte(mask), &runs) != nil || len(runs) == 0 || len(runs) > 100_000 {
		return nil
	}
	n := int32(len(runs))
	// RGNDATAHEADER 占 32 字节，后面每个连续段对应一个 RECT。
	data := make([]int32, 8, 8+4*len(runs))
	data[0], data[1], data[2], data[3] = 32, 1, n, n*16
	data[4], data[5] = runs[0][1], runs[0][0]
	lastY, lastX := int32(-1), int32(0)
	for _, run := range runs {
		y, left, right := run[0], run[1], run[2]
		if y < 0 || y > 8192 || left < 0 || right <= left || right > 32768 || y < lastY || (y == lastY && left < lastX) {
			return nil
		}
		data[4] = min(data[4], left)
		data[6] = max(data[6], right)
		data[7] = y + 1
		data = append(data, left, y, right, y+1)
		lastY, lastX = y, right
	}
	return data
}

func installLyricsMask(hwnd uintptr, mask string) bool {
	data := lyricsRegionData(mask)
	if len(data) == 0 {
		return false
	}
	region, _, _ := procExtCreateRegion.Call(0, uintptr(len(data)*4), uintptr(unsafe.Pointer(&data[0])))
	return setLyricsRegion(hwnd, region)
}

// 横竖切换时先裁掉旧字形。保留一个像素，避免空区域导致 WebView2 休眠并丢失尺寸变更。
func clipOldLyrics(hwnd uintptr) {
	pixel, _, _ := procCreateRectRgn.Call(0, 0, 1, 1)
	setLyricsRegion(hwnd, pixel)
}

func setLyricsRegion(hwnd, region uintptr) bool {
	if region == 0 {
		return false
	}
	if ok, _, _ := procSetWindowRgn.Call(hwnd, region, 1); ok == 0 {
		procDeleteObject.Call(region)
		return false
	}
	// 成功后区域的所有权转交给系统，只有失败时才自行释放。
	return true
}

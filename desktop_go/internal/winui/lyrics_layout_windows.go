package winui

import (
	"encoding/json"
	"log"
	"os"
)

type lyricsStyle struct {
	Size     int  `json:"size"`
	Color    int  `json:"color"`
	Mode     int  `json:"mode"`
	Delay    int  `json:"delay"`
	Vertical bool `json:"vertical"`
}

func (s lyricsStyle) valid() bool {
	return s.Size >= 18 && s.Size <= 52 && s.Color >= 0 && s.Color < 4 && s.Mode >= 0 && s.Mode < 3
}

// 横竖屏分开保存位置。坐标可为负数或零，nil 才表示还没有拖动记录。
type lyricsSettings struct {
	Show  bool        `json:"show"`
	Style lyricsStyle `json:"style"`
	X     *int32      `json:"x,omitempty"`
	Y     *int32      `json:"y,omitempty"`
	VX    *int32      `json:"vx,omitempty"`
	VY    *int32      `json:"vy,omitempty"`
}

func readLyricsSettings(path string) lyricsSettings {
	var s lyricsSettings
	if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &s) != nil {
		s = lyricsSettings{}
	}
	if !s.Style.valid() {
		s.Style = lyricsStyle{Size: 36}
	}
	return s
}

func (s lyricsSettings) save(path string) {
	data, err := json.Marshal(s)
	if err == nil {
		err = os.WriteFile(path, data, 0600)
	}
	if err != nil {
		log.Printf("save lyrics settings: %v", err)
	}
}

func (s *lyricsSettings) remember(x, y int32) {
	if s.Style.Vertical {
		s.VX, s.VY = &x, &y
	} else {
		s.X, s.Y = &x, &y
	}
}

func (s lyricsSettings) position() (x, y *int32) {
	if s.Style.Vertical {
		return s.VX, s.VY
	}
	return s.X, s.Y
}

type lyricsRect struct{ left, top, right, bottom int32 }

func (s lyricsSettings) layout(work lyricsRect, dpi int32, restore bool) lyricsRect {
	px := func(n int32) int32 { return (n*dpi + 48) / 96 }
	w, h := px(920), px(182)
	if s.Style.Vertical {
		w, h = px(240), px(760)
	}
	width, height := work.right-work.left, work.bottom-work.top
	w, h = min(w, width), min(h, height)
	x, y := work.left+(width-w)/2, work.bottom-h-px(40)
	if s.Style.Vertical {
		x, y = work.right-w-px(20), work.top+(height-h)/2
	}
	if sx, sy := s.position(); restore && sx != nil && sy != nil {
		x, y = *sx, *sy
	}
	x = max(work.left, min(x, work.right-w))
	y = max(work.top, min(y, work.bottom-h))
	return lyricsRect{x, y, x + w, y + h}
}

package winui

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestLyricsPlacementAndSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lyrics.json")
	s := readLyricsSettings(path)
	s.Show = true
	s.remember(-1000, 25)
	s.Style.Vertical = true
	s.remember(-150, 900)
	s.save(path)
	got := readLyricsSettings(path)
	if !reflect.DeepEqual(got, s) {
		t.Fatal("position or style changed")
	}
	work := lyricsRect{-1920, 0, 0, 1040}
	if r := got.layout(work, 96, true); r != (lyricsRect{-240, 280, 0, 1040}) {
		t.Fatal(r)
	}
	got.Style.Vertical = false
	if r := got.layout(work, 96, true); r != (lyricsRect{-1000, 25, -80, 207}) {
		t.Fatal(r)
	}
	if r := got.layout(work, 144, false); r != (lyricsRect{-1650, 707, -270, 980}) {
		t.Fatal(r)
	}
}

func TestLyricsRegion(t *testing.T) {
	runs := lyricsRegionData(`[[1,4,6],[1,8,10],[2,2,9]]`)
	if !reflect.DeepEqual(runs, []int32{32, 1, 3, 48, 2, 1, 10, 3, 4, 1, 6, 2, 8, 1, 10, 2, 2, 2, 9, 3}) {
		t.Fatal(runs)
	}
	for _, invalid := range []string{`[]`, `[[-1,1,2]]`, `[[1,1,3],[1,2,4]]`, `[[2,1,2],[1,1,2]]`, `[[3,1,65537]]`} {
		if lyricsRegionData(invalid) != nil {
			t.Errorf("accepted %s", invalid)
		}
	}
}

func TestLyricsBridgeActions(t *testing.T) {
	for _, msg := range []string{"toggle", "lock", "hello", `data:{"title":"测试"}`} {
		if !validPlayerMessage(msg) {
			t.Error(msg)
		}
	}
	for _, msg := range []string{"drag", "cursor", "mask:[]", "style:{}", "ready", "data:{", `data:{"id":1});alert(1)`} {
		if validPlayerMessage(msg) {
			t.Error(msg)
		}
	}
}

package winui

import (
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestTaskbarButtons(t *testing.T) {
	icons, err := createTaskbarIcons()
	if err != nil {
		t.Fatal(err)
	}
	defer icons.destroy()
	for _, tc := range []struct {
		tracks, playing bool
		icon            uintptr
		tip             string
		flags           uint32
	}{
		{false, false, icons.play, "播放", thbfDisabled},
		{true, false, icons.play, "播放", thbfEnabled},
		{true, true, icons.pause, "暂停", thbfEnabled},
	} {
		buttons := makeThumbButtons(tc.tracks, tc.playing, icons)
		if buttons[1].Icon != tc.icon || windows.UTF16ToString(buttons[1].Tip[:]) != tc.tip {
			t.Errorf("unexpected toggle button for %+v", tc)
		}
		for i, want := range []taskbarAction{"previous", "toggle", "next"} {
			b := buttons[i]
			if b.Flags != tc.flags || b.Icon == 0 || taskbarActionFromCommand(uintptr(thbnClicked<<16|b.ID)) != want {
				t.Errorf("unexpected button %d for %+v", i, tc)
			}
		}
	}
	if taskbarActionFromCommand(uintptr(taskbarButtonToggle)) != "" {
		t.Error("non-thumbnail command accepted")
	}
}

func TestThumbButtonMatchesNativeLayout(t *testing.T) {
	want := uintptr(552)
	if unsafe.Sizeof(uintptr(0)) == 4 {
		want = 544
	}
	if got := unsafe.Sizeof(thumbButton{}); got != want {
		t.Fatalf("THUMBBUTTON size = %d, want %d", got, want)
	}
}

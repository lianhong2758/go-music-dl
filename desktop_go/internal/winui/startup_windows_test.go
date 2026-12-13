package winui

import (
	"fmt"
	"os"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestDesktopInstance(t *testing.T) {
	name := fmt.Sprintf(`Local\MusicDL.Test.Go.%d`, os.Getpid())
	first, err := ClaimInstance(name, nil)
	if err != nil || first == nil {
		t.Fatal(err)
	}
	defer first.Close()
	if other, err := ClaimInstance(name, []string{"--minimized"}); err != nil || other != nil {
		t.Fatalf("minimized: %v %v", other, err)
	}
	if result, _ := windows.WaitForSingleObject(first.show, 0); result != uint32(windows.WAIT_TIMEOUT) {
		t.Fatal("minimized launch raised the window")
	}
	if other, err := ClaimInstance(name, nil); err != nil || other != nil {
		t.Fatalf("interactive: %v %v", other, err)
	}
	shown := make(chan struct{}, 1)
	first.listen(func() { shown <- struct{}{} })
	select {
	case <-shown:
	case <-time.After(2 * time.Second):
		t.Fatal("lost startup event")
	}
}

func TestAutoStartCommand(t *testing.T) {
	const exe = `C:\Program Files\music-dl.exe`
	if got := buildAutoStartCommand(exe, false); got != `"C:\Program Files\music-dl.exe"` {
		t.Error(got)
	}
	if got := buildAutoStartCommand(exe, true); got != `"C:\Program Files\music-dl.exe" --minimized` {
		t.Error(got)
	}
}

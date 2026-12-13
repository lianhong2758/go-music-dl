package winui

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	windowsRunRegistryPath  = `Software\Microsoft\Windows\CurrentVersion\Run`
	windowsRunRegistryValue = "go-music-dl"
)

func startupArgsMinimized(args []string) bool {
	for _, arg := range args {
		switch strings.ToLower(strings.TrimSpace(arg)) {
		case "--minimized", "-minimized", "--tray", "-tray":
			return true
		}
	}
	return false
}

func buildAutoStartCommand(exePath string, startMinimized bool) string {
	exePath = filepath.Clean(strings.TrimSpace(exePath))
	if exePath == "." {
		return ""
	}
	cmd := fmt.Sprintf(`"%s"`, exePath)
	if startMinimized {
		cmd += " --minimized"
	}
	return cmd
}

func syncWindowsAutoStart(enabled bool, startMinimized bool) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, windowsRunRegistryPath, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("open Windows Run registry key: %w", err)
	}
	defer key.Close()

	if !enabled {
		err = key.DeleteValue(windowsRunRegistryValue)
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	}

	exePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve executable path: %w", err)
	}
	command := buildAutoStartCommand(exePath, startMinimized)
	if command == "" {
		return errors.New("empty executable path")
	}
	return key.SetStringValue(windowsRunRegistryValue, command)
}

// Instance 持有本次启动的单实例事件和监听协程。
type Instance struct {
	minimized  bool
	show, stop windows.Handle
	done       chan struct{}
}

// ClaimInstance 返回 nil 表示已有实例。自动复位事件能保留服务启动期间收到的唤醒请求。
func ClaimInstance(name string, args []string) (*Instance, error) {
	minimized := startupArgsMinimized(args)
	ptr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	event, err := windows.CreateEvent(nil, 0, 0, ptr)
	if err == windows.ERROR_ALREADY_EXISTS && event != 0 {
		defer windows.CloseHandle(event)
		if !minimized {
			return nil, windows.SetEvent(event)
		}
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("create desktop event: %w", err)
	}
	stop, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		windows.CloseHandle(event)
		return nil, err
	}
	return &Instance{minimized: minimized, show: event, stop: stop}, nil
}

func (i *Instance) listen(show func()) {
	i.done = make(chan struct{})
	go func() {
		defer close(i.done)
		for {
			result, err := windows.WaitForMultipleObjects([]windows.Handle{i.stop, i.show}, false, windows.INFINITE)
			if err != nil {
				log.Printf("desktop instance wait: %v", err)
				return
			}
			if result != windows.WAIT_OBJECT_0+1 {
				return
			}
			show()
		}
	}()
}

// Close 先结束等待，再释放事件句柄。
func (i *Instance) Close() {
	if i.done != nil {
		windows.SetEvent(i.stop)
		<-i.done
	}
	windows.CloseHandle(i.stop)
	windows.CloseHandle(i.show)
}

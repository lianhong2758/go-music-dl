package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Finder 等启动器可能以只读目录为工作目录。先按启动目录解析用户指定的
// 相对路径，再切换工作目录，避免覆盖显式配置或把数据写到程序旁边。
func prepareDesktopDataDir() (string, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config directory: %w", err)
	}
	dir, err := filepath.Abs(filepath.Join(configDir, "music-dl"))
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	for _, env := range []struct{ name, file string }{
		{"MUSIC_DL_CONFIG_DB", "settings.db"},
		{"MUSIC_DL_COOKIE_FILE", "cookies.json"},
		{"MUSIC_DL_FAVORITES_DB", ""}, // 未显式指定时由后端选择收藏库。
	} {
		path := strings.TrimSpace(os.Getenv(env.name))
		if path == "" {
			if env.file == "" {
				continue
			}
			path = filepath.Join(dir, "data", env.file)
		}
		absolute, err := filepath.Abs(path)
		if err != nil {
			return "", fmt.Errorf("resolve %s: %w", env.name, err)
		}
		if err := os.Setenv(env.name, absolute); err != nil {
			return "", err
		}
	}
	return dir, os.Chdir(dir)
}

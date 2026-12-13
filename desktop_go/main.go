// 桌面入口只负责启动本地服务和选择平台窗口。Windows 原生交互在 internal/winui。
package main

import (
	"context"
	"log"

	"github.com/guohuiyuan/go-music-dl/internal/appshell"
)

// 数据目录必须在首次读取设置或启动 HTTP 服务之前确定。
func startDesktop() (dataDir, target string) {
	dataDir, err := prepareDesktopDataDir()
	if err != nil {
		log.Fatalf("desktop data directory setup failed: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), appshell.ReadyTimeout)
	defer cancel()
	target, err = appshell.StartDesktopServerAndWait(ctx, appshell.DefaultPort)
	if err != nil {
		log.Printf("desktop server startup probe failed: %v", err)
		target = appshell.StartupErrorDataURL(err.Error(), target)
	}
	return dataDir, target
}

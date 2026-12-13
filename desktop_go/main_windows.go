package main

import (
	"log"
	"os"

	"github.com/guohuiyuan/go-music-dl/desktop_go/internal/winui"
)

func main() {
	// 与 Rust 版共享端口和唤醒事件，避免重复启动服务或生成多个托盘图标。
	instance, err := winui.ClaimInstance(`Local\MusicDL.Rust.Desktop.Show.v1`, os.Args[1:])
	if err != nil {
		log.Fatalf("desktop instance: %v", err)
	}
	if instance == nil {
		return
	}
	defer instance.Close()
	dataDir, target := startDesktop()
	instance.Run(dataDir, target)
}

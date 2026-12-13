//go:build !windows

package main

import (
	"log"

	webview "github.com/Ghibranalj/webview_go"
)

func main() {
	_, target := startDesktop()

	w := webview.New(false)
	defer w.Destroy()
	if err := configureNativeDesktop(w); err != nil {
		log.Printf("native desktop setup failed: %v", err)
	}
	w.SetTitle("music-dl-desktop-go")
	w.SetSize(1350, 780, webview.Hint(webview.HintNone))
	w.Navigate(target)
	w.Run()
}

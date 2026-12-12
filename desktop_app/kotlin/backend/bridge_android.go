package main

/*
#include <stdlib.h>
*/
import "C"

import (
	"context"
	"os/exec"
	"time"

	"github.com/guohuiyuan/go-music-dl/core"
	"github.com/guohuiyuan/go-music-dl/internal/appshell"
)

//export musicdlStart
func musicdlStart(files, cache, libs *C.char) *C.char {
	target, err := start(C.GoString(files), C.GoString(cache), C.GoString(libs))
	if err != nil {
		target = appshell.StartupErrorDataURL(err.Error(), target)
	}
	return C.CString(target)
}

//export musicdlCheckTools
func musicdlCheckTools() C.int {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	for i, resolve := range []func() (string, error){core.ResolveFFmpegPath, core.ResolveFFprobePath} {
		path, err := resolve()
		if err != nil || exec.CommandContext(ctx, path, "-version").Run() != nil {
			return C.int(i + 1)
		}
	}
	return 0
}

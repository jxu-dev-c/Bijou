package main

import (
	"fmt"
	"log"
	"os"
	"runtime/debug"

	"github.com/jxu-dev-c/Bijou/internal/app"
)

func main() {
	// The heap is mostly reused video frames, so GC is rare (0.02% CPU measured
	// at 25); the default 100 let idle garbage add ~50 MB to the footprint.
	debug.SetGCPercent(25)
	if err := app.Run(); err != nil {
		log.Printf("bijou: fatal: %v", err)
		showStartupError(formatStartupError(err, app.LogFile()))
		os.Exit(1)
	}
}

func formatStartupError(err error, logPath string) string {
	if logPath == "" {
		return fmt.Sprintf("Bijou 启动失败：\n%v", err)
	}
	return fmt.Sprintf("Bijou 启动失败：\n%v\n\n日志文件：%s", err, logPath)
}

//go:build !windows

package cmd

import (
	"os"
	"syscall"
	"unsafe"
)

func init() {
	// Unix 终端默认 UTF-8，无需处理
}

func getTerminalHeight() int {
	ws := &winsize{}
	_, _, err := syscall.Syscall(syscall.SYS_IOCTL, os.Stdout.Fd(),
		uintptr(syscall.TIOCGWINSZ), uintptr(unsafe.Pointer(ws)))
	if err != 0 {
		return 50 // 默认值
	}
	return int(ws.Row)
}

type winsize struct {
	Row, Col       uint16
	Xpixel, Ypixel uint16
}

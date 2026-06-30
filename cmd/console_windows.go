//go:build windows

package cmd

import (
	"os"
	"syscall"
	"unsafe"
)

const (
	enableVT      = 0x0004 // ENABLE_VIRTUAL_TERMINAL_PROCESSING
	cpUTF8        = 65001
)

var (
	kernel32             = syscall.NewLazyDLL("kernel32.dll")
	procSetConsoleCP     = kernel32.NewProc("SetConsoleCP")
	procSetConsoleOutput = kernel32.NewProc("SetConsoleOutputCP")
	procGetConsoleMode   = kernel32.NewProc("GetConsoleMode")
	procSetConsoleMode   = kernel32.NewProc("SetConsoleMode")
)

func init() {
	// 1. 设置控制台编码为 UTF-8，解决中文乱码
	procSetConsoleCP.Call(cpUTF8)
	procSetConsoleOutput.Call(cpUTF8)

	// 2. 启用 ANSI 转义序列支持（Windows Terminal 原生支持，cmd.exe 需要手动启用）
	h := os.Stdout.Fd()
	var mode uint32
	procGetConsoleMode.Call(h, uintptr(unsafe.Pointer(&mode)))
	mode |= enableVT
	procSetConsoleMode.Call(h, uintptr(mode))

	// stderr 也启用
	hErr := os.Stderr.Fd()
	var modeErr uint32
	procGetConsoleMode.Call(hErr, uintptr(unsafe.Pointer(&modeErr)))
	modeErr |= enableVT
	procSetConsoleMode.Call(hErr, uintptr(modeErr))
}

// getTerminalHeight 返回终端行数
func getTerminalHeight() int {
	type coord struct {
		X, Y int16
	}
	type smallRect struct {
		Left, Top, Right, Bottom int16
	}
	type consoleScreenBufferInfo struct {
		Size              coord
		CursorPosition    coord
		Attributes        uint16
		Window            smallRect
		MaximumWindowSize coord
	}

	var info consoleScreenBufferInfo
	procGetScreenBufferInfo := kernel32.NewProc("GetConsoleScreenBufferInfo")
	procGetScreenBufferInfo.Call(os.Stdout.Fd(), uintptr(unsafe.Pointer(&info)))
	return int(info.Window.Bottom - info.Window.Top + 1)
}

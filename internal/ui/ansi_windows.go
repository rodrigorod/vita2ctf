//go:build windows

package ui

import (
	"os"
	"syscall"
	"unsafe"
)

var (
	kernel32                       = syscall.NewLazyDLL("kernel32.dll")
	procGetConsoleMode             = kernel32.NewProc("GetConsoleMode")
	procSetConsoleMode             = kernel32.NewProc("SetConsoleMode")
	enableVirtualTerminalProcessin = uint32(0x0004)
)

// enableVirtualTerminal turns on ANSI escape processing on Windows consoles when available.
func enableVirtualTerminal(f *os.File) bool {
	if f == nil {
		return false
	}
	handle := f.Fd()
	var mode uint32
	r1, _, _ := procGetConsoleMode.Call(handle, uintptr(unsafe.Pointer(&mode)))
	if r1 == 0 {
		return false
	}
	if mode&enableVirtualTerminalProcessin == 0 {
		_, _, _ = procSetConsoleMode.Call(handle, uintptr(mode|enableVirtualTerminalProcessin))
	}
	return true
}

//go:build windows

package main

import (
	"os"
	"syscall"
	"unsafe"
)

const (
	enableVirtualTerminalProcessing = 0x0004
)

var (
	kernel32           = syscall.NewLazyDLL("kernel32.dll")
	procGetConsoleMode = kernel32.NewProc("GetConsoleMode")
	procSetConsoleMode = kernel32.NewProc("SetConsoleMode")
)

// enableVT turns on Console Virtual Terminal Processing
// (ENABLE_VIRTUAL_TERMINAL_PROCESSING) so that the console interprets the ANSI
// escape sequences used for the colored debug() output. On Windows 10+ conhost
// and Windows Terminal this makes the brown debug text render; without it the
// escape codes would show as raw junk. It is a no-op when stdout is redirected
// (GetConsoleMode fails), in which case output stays plain.
func enableVT() {
	h := syscall.Handle(os.Stdout.Fd())
	var mode uint32
	r, _, _ := procGetConsoleMode.Call(uintptr(h), uintptr(unsafe.Pointer(&mode)))
	if r == 0 {
		return // not a console — leave output plain
	}
	procSetConsoleMode.Call(uintptr(h), uintptr(mode|enableVirtualTerminalProcessing))
}

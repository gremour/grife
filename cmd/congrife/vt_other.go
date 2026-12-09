//go:build !windows

package main

// enableVT is a no-op on Unix-like systems: their terminals interpret ANSI
// escape sequences natively, so nothing needs to be switched on.
func enableVT() {}

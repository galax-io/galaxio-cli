//go:build linux || darwin

package main

import (
	"os"
	"syscall"
	"unsafe"
)

// isTerminal reports whether f is a terminal: the kernel gives the device
// terminal attributes, as isatty(3) asks.
func isTerminal(f *os.File) bool {
	var termios syscall.Termios

	_, _, err := syscall.Syscall6(syscall.SYS_IOCTL, f.Fd(), ioctlReadTermios,
		uintptr(unsafe.Pointer(&termios)), 0, 0, 0)

	return err == 0
}

// understandsEscapes reports whether f is a terminal that says it understands
// escape sequences: TERM names a terminal that is not dumb.
func understandsEscapes(f *os.File) bool {
	term := os.Getenv("TERM")

	return isTerminal(f) && term != "" && term != "dumb"
}

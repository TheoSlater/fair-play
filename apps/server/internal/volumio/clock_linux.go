//go:build linux

package volumio

import (
	"syscall"
	"unsafe"
)

func monotonicBase() float64 {
	var ts syscall.Timespec
	const clockMonotonic = 1
	if _, _, errno := syscall.Syscall(syscall.SYS_CLOCK_GETTIME, clockMonotonic, uintptr(unsafe.Pointer(&ts)), 0); errno != 0 {
		return 1000
	}
	return float64(ts.Nano()) / 1e9
}

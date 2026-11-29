package main

import "syscall"

// Nothing calls remount, so the linker drops it.
//
//go:noinline
func remount() syscall.Errno {
	_, _, errno := syscall.Syscall6(syscall.SYS_MOUNT, 0, 0, 0, 0, 0, 0)
	return errno
}

func main() {
	println("no call")
}

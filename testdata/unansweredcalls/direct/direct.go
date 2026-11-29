package main

import "syscall"

//go:noinline
func remount() syscall.Errno {
	_, _, errno := syscall.Syscall6(syscall.SYS_MOUNT, 0, 0, 0, 0, 0, 0)
	return errno
}

func main() {
	syscall.Syscall(syscall.SYS_GETPID, 0, 0, 0)
	println(remount())
}

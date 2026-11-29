// Package unix stands in for golang.org/x/sys/unix: a function that takes
// the number of a call, and wrappers around it.
package unix

import "syscall"

const (
	sysUmount2 = 39
	sysMount   = 40
	sysGetpid  = 172
)

//go:noinline
func Syscall(trap, a1, a2, a3 uintptr) (r1, r2 uintptr, err syscall.Errno) {
	return syscall.Syscall(trap, a1, a2, a3)
}

// Mount stays a function of its own, and it issues its call in mount.
//
//go:noinline
func Mount() syscall.Errno {
	return mount()
}

//go:noinline
func mount() syscall.Errno {
	_, _, errno := Syscall(sysMount, 0, 0, 0)
	return errno
}

// Unmount is small, so the compiler puts its body in the caller.
func Unmount() syscall.Errno {
	_, _, errno := Syscall(sysUmount2, 0, 0, 0)
	return errno
}

// Getpid issues a call that every host answers.
func Getpid() uintptr {
	pid, _, _ := Syscall(sysGetpid, 0, 0, 0)
	return pid
}

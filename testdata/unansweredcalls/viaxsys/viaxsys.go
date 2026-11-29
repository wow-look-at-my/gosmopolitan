package main

import "golang.org/x/sys/unix"

//go:noinline
func attach() bool {
	return unix.Mount() != 0
}

//go:noinline
func detach() bool {
	return unix.Unmount() != 0
}

func main() {
	println(unix.Getpid(), attach(), detach())
}

package main

import "golang.org/x/sys/unix"

//go:noinline
func attach() bool {
	return unix.Mount() != 0
}

//go:noinline
func enter() bool {
	return unix.Setns() != 0
}

func main() {
	println(unix.Getpid(), attach(), enter())
}

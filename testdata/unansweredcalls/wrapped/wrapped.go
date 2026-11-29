package main

import "syscall"

//go:noinline
func attach() error {
	return syscall.Mount("none", "/mnt", "tmpfs", 0, "")
}

func main() {
	println(attach() != nil)
}

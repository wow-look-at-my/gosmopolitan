// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

package syscall_test

import (
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// Each test runs against the eventfd the host gives and against this
// package's emulation.

const (
	efdSemaphore = 0x1
	efdNonblock  = 0x800
	efdCloexec   = 0x80000
)

type eventfdMaker struct {
	name string
	make func(initial uint32, flags int) (int, error)
}

func eventfdHost(initial uint32, flags int) (int, error) {
	fd, _, errno := syscall.Syscall(syscall.SYS_EVENTFD2, uintptr(initial), uintptr(flags), 0)
	if errno != 0 {
		return -1, errno
	}
	return int(fd), nil
}

func eventfdMakers(t *testing.T) []eventfdMaker {
	if runtime.CosmoHostOS() == "windows" {
		t.Skip("a Windows host has no eventfd: docs/STUBS-INVENTORY.md")
	}
	return []eventfdMaker{
		{"host", eventfdHost},
		{"emulation", syscall.EventfdEmulatedForTest},
	}
}

func eventfdNew(t *testing.T, maker eventfdMaker, initial uint32, flags int) int {
	t.Helper()
	fd, err := maker.make(initial, flags)
	if err != nil {
		t.Fatalf("eventfd2(%d, %#x): %v", initial, flags, err)
	}
	t.Cleanup(func() { syscall.Close(fd) })
	return fd
}

func eventfdRead(fd int) (uint64, error) {
	var value uint64
	n, err := syscall.Read(fd, (*[8]byte)(unsafe.Pointer(&value))[:])
	if err != nil {
		return 0, err
	}
	if n != 8 {
		return 0, syscall.EIO
	}
	return value, nil
}

func eventfdWrite(fd int, value uint64) error {
	n, err := syscall.Write(fd, (*[8]byte)(unsafe.Pointer(&value))[:])
	if err == nil && n != 8 {
		return syscall.EIO
	}
	return err
}

func eventfdWant(t *testing.T, fd int, want uint64) {
	t.Helper()
	got, err := eventfdRead(fd)
	if err != nil {
		t.Fatalf("read: %v, want the value %d", err, want)
	}
	if got != want {
		t.Fatalf("read the value %d, want %d", got, want)
	}
}

func eventfdWantErrno(t *testing.T, what string, err error, want syscall.Errno) {
	t.Helper()
	if err != want {
		t.Fatalf("%s: %v, want %v", what, err, want)
	}
}

type eventfdPollFd struct {
	Fd      int32
	Events  int16
	Revents int16
}

const (
	eventfdPollIn  = 0x1
	eventfdPollOut = 0x4
)

// eventfdPoll reports what a ppoll with no wait shows for fd.
func eventfdPoll(t *testing.T, fd int) int16 {
	t.Helper()
	fds := [1]eventfdPollFd{{Fd: int32(fd), Events: eventfdPollIn | eventfdPollOut}}
	var zero syscall.Timespec
	_, _, errno := syscall.Syscall6(syscall.SYS_PPOLL, uintptr(unsafe.Pointer(&fds[0])), 1, uintptr(unsafe.Pointer(&zero)), 0, 0, 0)
	if errno != 0 {
		t.Fatalf("ppoll: %v", errno)
	}
	return fds[0].Revents
}

func TestEventfdCount(t *testing.T) {
	for _, maker := range eventfdMakers(t) {
		t.Run(maker.name, func(t *testing.T) {
			fd := eventfdNew(t, maker, 0, efdNonblock|efdCloexec)
			_, err := eventfdRead(fd)
			eventfdWantErrno(t, "read of a zero count", err, syscall.EAGAIN)
			if err := eventfdWrite(fd, 3); err != nil {
				t.Fatalf("write: %v", err)
			}
			if err := eventfdWrite(fd, 4); err != nil {
				t.Fatalf("write: %v", err)
			}
			eventfdWant(t, fd, 7)
			_, err = eventfdRead(fd)
			eventfdWantErrno(t, "read after the count went to zero", err, syscall.EAGAIN)

			withInitial := eventfdNew(t, maker, 5, efdNonblock)
			eventfdWant(t, withInitial, 5)
		})
	}
}

func TestEventfdSemaphore(t *testing.T) {
	for _, maker := range eventfdMakers(t) {
		t.Run(maker.name, func(t *testing.T) {
			fd := eventfdNew(t, maker, 2, efdNonblock|efdSemaphore)
			eventfdWant(t, fd, 1)
			if eventfdPoll(t, fd)&eventfdPollIn == 0 {
				t.Fatal("not readable with one left")
			}
			eventfdWant(t, fd, 1)
			_, err := eventfdRead(fd)
			eventfdWantErrno(t, "read of an empty semaphore", err, syscall.EAGAIN)
		})
	}
}

func TestEventfdRefusals(t *testing.T) {
	for _, maker := range eventfdMakers(t) {
		t.Run(maker.name, func(t *testing.T) {
			fd := eventfdNew(t, maker, 1, efdNonblock)
			var short [4]byte
			_, err := syscall.Read(fd, short[:])
			eventfdWantErrno(t, "read into a short buffer", err, syscall.EINVAL)
			_, err = syscall.Write(fd, short[:])
			eventfdWantErrno(t, "write of a short buffer", err, syscall.EINVAL)
			eventfdWantErrno(t, "write of the value no count holds", eventfdWrite(fd, ^uint64(0)), syscall.EINVAL)
			eventfdWant(t, fd, 1)

			if err := eventfdWrite(fd, ^uint64(0)-1); err != nil {
				t.Fatalf("write of the largest count: %v", err)
			}
			eventfdWantErrno(t, "write past the largest count", eventfdWrite(fd, 1), syscall.EAGAIN)

			_, err = maker.make(0, 0x4)
			eventfdWantErrno(t, "a flag that does not exist", err, syscall.EINVAL)
		})
	}
}

func TestEventfdPoll(t *testing.T) {
	for _, maker := range eventfdMakers(t) {
		t.Run(maker.name, func(t *testing.T) {
			fd := eventfdNew(t, maker, 0, efdNonblock)
			if got := eventfdPoll(t, fd); got != eventfdPollOut {
				t.Fatalf("a zero count polls as %#x, want writable alone", got)
			}
			if err := eventfdWrite(fd, 1); err != nil {
				t.Fatalf("write: %v", err)
			}
			if err := eventfdWrite(fd, 1); err != nil {
				t.Fatalf("write: %v", err)
			}
			if got := eventfdPoll(t, fd); got != eventfdPollIn|eventfdPollOut {
				t.Fatalf("a count polls as %#x, want readable and writable", got)
			}
			eventfdWant(t, fd, 2)
			if got := eventfdPoll(t, fd); got != eventfdPollOut {
				t.Fatalf("after the read it polls as %#x, want writable alone", got)
			}
		})
	}
}

func TestEventfdFlags(t *testing.T) {
	for _, maker := range eventfdMakers(t) {
		t.Run(maker.name, func(t *testing.T) {
			for _, flags := range []int{0, efdNonblock, efdCloexec, efdNonblock | efdCloexec} {
				fd := eventfdNew(t, maker, 0, flags)
				descriptor, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_GETFD, 0)
				if errno != 0 {
					t.Fatalf("F_GETFD: %v", errno)
				}
				if got, want := descriptor&syscall.FD_CLOEXEC != 0, flags&efdCloexec != 0; got != want {
					t.Errorf("flags %#x: close-on-exec is %v, want %v", flags, got, want)
				}
				status, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_GETFL, 0)
				if errno != 0 {
					t.Fatalf("F_GETFL: %v", errno)
				}
				if got, want := status&syscall.O_NONBLOCK != 0, flags&efdNonblock != 0; got != want {
					t.Errorf("flags %#x: nonblocking is %v, want %v", flags, got, want)
				}
			}
		})
	}
}

func TestEventfdBlockingRead(t *testing.T) {
	for _, maker := range eventfdMakers(t) {
		t.Run(maker.name, func(t *testing.T) {
			fd := eventfdNew(t, maker, 0, 0)
			type result struct {
				value uint64
				err   error
			}
			done := make(chan result, 1)
			go func() {
				value, err := eventfdRead(fd)
				done <- result{value, err}
			}()
			select {
			case got := <-done:
				t.Fatalf("a read of a zero count returned %d, %v", got.value, got.err)
			case <-time.After(50 * time.Millisecond):
			}
			if err := eventfdWrite(fd, 9); err != nil {
				t.Fatalf("write: %v", err)
			}
			select {
			case got := <-done:
				if got.err != nil || got.value != 9 {
					t.Fatalf("the read returned %d, %v, want 9", got.value, got.err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("the write did not wake the read")
			}
		})
	}
}

func TestEventfdDup(t *testing.T) {
	for _, maker := range eventfdMakers(t) {
		t.Run(maker.name, func(t *testing.T) {
			fd := eventfdNew(t, maker, 0, efdNonblock)
			copyFd, err := syscall.Dup(fd)
			if err != nil {
				t.Fatalf("dup: %v", err)
			}
			t.Cleanup(func() { syscall.Close(copyFd) })
			if err := eventfdWrite(copyFd, 6); err != nil {
				t.Fatalf("write to the copy: %v", err)
			}
			eventfdWant(t, fd, 6)

			if err := eventfdWrite(fd, 2); err != nil {
				t.Fatalf("write: %v", err)
			}
			if err := syscall.Close(fd); err != nil {
				t.Fatalf("close: %v", err)
			}
			eventfdWant(t, copyFd, 2)

			var pipe [2]int
			if err := syscall.Pipe2(pipe[:], syscall.O_CLOEXEC); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				syscall.Close(pipe[0])
				syscall.Close(pipe[1])
			})
			if err := syscall.Dup3(pipe[0], copyFd, 0); err != nil {
				t.Fatalf("dup3 over the eventfd: %v", err)
			}
			if _, err := syscall.Write(pipe[1], []byte("pipe-data")); err != nil {
				t.Fatal(err)
			}
			buf := make([]byte, 16)
			n, err := syscall.Read(copyFd, buf)
			if err != nil || string(buf[:n]) != "pipe-data" {
				t.Fatalf("read of the descriptor a pipe replaced: %q, %v", buf[:n], err)
			}
		})
	}
}

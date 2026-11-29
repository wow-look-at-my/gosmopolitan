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

// Each test runs against the timerfd the host gives and against this
// package's emulation.

const (
	tfdNonblock  = 0x800
	tfdAbstime   = 0x1
	tfdMonotonic = 1
)

type timerfdMaker struct {
	name string
	make func(clock, flags int) (int, error)
	set  func(fd, flags int, value, old *syscall.TimerfdSpecForTest) error
	get  func(fd int, value *syscall.TimerfdSpecForTest) error
}

func timerfdHostMake(clock, flags int) (int, error) {
	fd, _, errno := syscall.RawSyscall(syscall.SYS_TIMERFD_CREATE, uintptr(clock), uintptr(flags), 0)
	if errno != 0 {
		return -1, errno
	}
	return int(fd), nil
}

func timerfdHostSet(fd, flags int, value, old *syscall.TimerfdSpecForTest) error {
	_, _, errno := syscall.RawSyscall6(syscall.SYS_TIMERFD_SETTIME, uintptr(fd), uintptr(flags), uintptr(unsafe.Pointer(value)), uintptr(unsafe.Pointer(old)), 0, 0)
	if errno != 0 {
		return errno
	}
	return nil
}

func timerfdHostGet(fd int, value *syscall.TimerfdSpecForTest) error {
	_, _, errno := syscall.RawSyscall(syscall.SYS_TIMERFD_GETTIME, uintptr(fd), uintptr(unsafe.Pointer(value)), 0)
	if errno != 0 {
		return errno
	}
	return nil
}

func timerfdMakers(t *testing.T) []timerfdMaker {
	if runtime.CosmoHostOS() == "windows" {
		t.Skip("a Windows host has no timerfd: docs/STUBS-INVENTORY.md")
	}
	return []timerfdMaker{
		{"host", timerfdHostMake, timerfdHostSet, timerfdHostGet},
		{"emulation", syscall.TimerfdEmulatedForTest, syscall.TimerfdSetEmulatedForTest, syscall.TimerfdGetEmulatedForTest},
	}
}

func timerfdNew(t *testing.T, maker timerfdMaker, flags int) int {
	t.Helper()
	fd, err := maker.make(tfdMonotonic, flags)
	if err != nil {
		t.Fatalf("timerfd_create(%#x): %v", flags, err)
	}
	t.Cleanup(func() { syscall.Close(fd) })
	return fd
}

func timerfdArm(t *testing.T, maker timerfdMaker, fd int, first, interval time.Duration) {
	t.Helper()
	spec := syscall.TimerfdSpecForTest{Interval: syscall.NsecToTimespec(int64(interval)), Value: syscall.NsecToTimespec(int64(first))}
	if err := maker.set(fd, 0, &spec, nil); err != nil {
		t.Fatalf("timerfd_settime: %v", err)
	}
}

func timerfdCount(fd int) (uint64, error) {
	var count uint64
	n, err := syscall.Read(fd, (*[8]byte)(unsafe.Pointer(&count))[:])
	if err != nil {
		return 0, err
	}
	if n != 8 {
		return 0, syscall.EIO
	}
	return count, nil
}

func TestTimerfdFiresOnce(t *testing.T) {
	for _, maker := range timerfdMakers(t) {
		t.Run(maker.name, func(t *testing.T) {
			fd := timerfdNew(t, maker, 0)
			const first = 30 * time.Millisecond
			start := time.Now()
			timerfdArm(t, maker, fd, first, 0)
			var left syscall.TimerfdSpecForTest
			if err := maker.get(fd, &left); err != nil {
				t.Fatalf("timerfd_gettime: %v", err)
			}
			if rest := time.Duration(syscall.TimespecToNsec(left.Value)); rest <= 0 || rest > first {
				t.Errorf("the timer has %v left, want more than zero and no more than %v", rest, first)
			}
			count, err := timerfdCount(fd)
			if err != nil {
				t.Fatalf("read: %v", err)
			}
			if count != 1 {
				t.Errorf("the timer fired %d times, want 1", count)
			}
			if waited := time.Since(start); waited < first {
				t.Errorf("the read returned after %v, before the %v of the timer", waited, first)
			}
			if err := maker.get(fd, &left); err != nil {
				t.Fatalf("timerfd_gettime: %v", err)
			}
			if left != (syscall.TimerfdSpecForTest{}) {
				t.Errorf("a timer that fired once still has %+v", left)
			}
		})
	}
}

func TestTimerfdCountsEachInterval(t *testing.T) {
	for _, maker := range timerfdMakers(t) {
		t.Run(maker.name, func(t *testing.T) {
			fd := timerfdNew(t, maker, 0)
			const interval = 10 * time.Millisecond
			start := time.Now()
			timerfdArm(t, maker, fd, interval, interval)
			time.Sleep(6 * interval)
			count, err := timerfdCount(fd)
			if err != nil {
				t.Fatalf("read: %v", err)
			}
			// The count is the whole intervals that went by, and the read is after the sleep.
			most := uint64(time.Since(start) / interval)
			if count < 5 || count > most {
				t.Errorf("the timer fired %d times, want from 5 to %d", count, most)
			}
			if again, err := timerfdCount(fd); err != nil || again == 0 {
				t.Errorf("the next read: %d, %v, want a count", again, err)
			}
		})
	}
}

func TestTimerfdNonblockAndUnset(t *testing.T) {
	for _, maker := range timerfdMakers(t) {
		t.Run(maker.name, func(t *testing.T) {
			fd := timerfdNew(t, maker, tfdNonblock)
			if _, err := timerfdCount(fd); err != syscall.EAGAIN {
				t.Errorf("a read of a timer that is not set: %v, want EAGAIN", err)
			}
			const first = 20 * time.Millisecond
			timerfdArm(t, maker, fd, first, 0)
			if _, err := timerfdCount(fd); err != syscall.EAGAIN {
				t.Errorf("a read before the timer fires: %v, want EAGAIN", err)
			}
			// A new setting of zero stops the timer.
			var old syscall.TimerfdSpecForTest
			if err := maker.set(fd, 0, &syscall.TimerfdSpecForTest{}, &old); err != nil {
				t.Fatalf("timerfd_settime: %v", err)
			}
			if rest := time.Duration(syscall.TimespecToNsec(old.Value)); rest <= 0 || rest > first {
				t.Errorf("the setting before had %v left, want more than zero and no more than %v", rest, first)
			}
			time.Sleep(2 * first)
			if _, err := timerfdCount(fd); err != syscall.EAGAIN {
				t.Errorf("a read of a timer that was stopped: %v, want EAGAIN", err)
			}
			var small [4]byte
			if _, err := syscall.Read(fd, small[:]); err != syscall.EINVAL {
				t.Errorf("a read of four bytes: %v, want EINVAL", err)
			}
			if _, err := syscall.Write(fd, make([]byte, 8)); err != syscall.EINVAL {
				t.Errorf("a write: %v, want EINVAL", err)
			}
		})
	}
}

// timerfdPoll reports whether a ppoll finds fd readable within limit.
func timerfdPoll(t *testing.T, fd int, limit time.Duration) bool {
	t.Helper()
	const pollIn = 0x1
	entry := struct {
		fd      int32
		events  int16
		revents int16
	}{fd: int32(fd), events: pollIn}
	wait := syscall.NsecToTimespec(int64(limit))
	for {
		n, _, errno := syscall.Syscall6(syscall.SYS_PPOLL, uintptr(unsafe.Pointer(&entry)), 1, uintptr(unsafe.Pointer(&wait)), 0, 0, 0)
		if errno == syscall.EINTR {
			continue
		}
		if errno != 0 {
			t.Fatalf("ppoll: %v", errno)
		}
		return n == 1 && entry.revents&pollIn != 0
	}
}

func TestTimerfdPollAndAbsoluteTime(t *testing.T) {
	for _, maker := range timerfdMakers(t) {
		t.Run(maker.name, func(t *testing.T) {
			fd := timerfdNew(t, maker, tfdNonblock)
			if timerfdPoll(t, fd, 10*time.Millisecond) {
				t.Fatal("a poll finds a timer that is not set readable")
			}
			var now syscall.Timespec
			if _, _, errno := syscall.RawSyscall(syscall.SYS_CLOCK_GETTIME, tfdMonotonic, uintptr(unsafe.Pointer(&now)), 0); errno != 0 {
				t.Fatalf("clock_gettime: %v", errno)
			}
			due := syscall.TimespecToNsec(now) + int64(30*time.Millisecond)
			spec := syscall.TimerfdSpecForTest{Value: syscall.NsecToTimespec(due)}
			if err := maker.set(fd, tfdAbstime, &spec, nil); err != nil {
				t.Fatalf("timerfd_settime to a point in time: %v", err)
			}
			if !timerfdPoll(t, fd, 5*time.Second) {
				t.Fatal("a poll never finds the timer readable")
			}
			if count, err := timerfdCount(fd); err != nil || count != 1 {
				t.Errorf("the read after the poll: %d, %v, want 1", count, err)
			}
			if timerfdPoll(t, fd, 10*time.Millisecond) {
				t.Error("a poll finds the timer readable after the read took its count")
			}
		})
	}
}

func TestTimerfdCopyNamesTheSameTimer(t *testing.T) {
	for _, maker := range timerfdMakers(t) {
		t.Run(maker.name, func(t *testing.T) {
			fd := timerfdNew(t, maker, tfdNonblock)
			copied, err := syscall.Dup(fd)
			if err != nil {
				t.Fatalf("dup: %v", err)
			}
			defer syscall.Close(copied)
			timerfdArm(t, maker, fd, 10*time.Millisecond, 0)
			if !timerfdPoll(t, copied, 5*time.Second) {
				t.Fatal("a poll of the copy never finds the timer readable")
			}
			if count, err := timerfdCount(copied); err != nil || count != 1 {
				t.Errorf("a read of the copy: %d, %v, want 1", count, err)
			}
		})
	}
}

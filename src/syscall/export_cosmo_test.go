// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

package syscall

import (
	"unsafe"
)

func Tcgetpgrp(fd int) (pgid int32, err error) {
	_, _, errno := Syscall6(SYS_IOCTL, uintptr(fd), uintptr(TIOCGPGRP), uintptr(unsafe.Pointer(&pgid)), 0, 0, 0)
	if errno != 0 {
		return -1, errno
	}
	return pgid, nil
}

func Tcsetpgrp(fd int, pgid int32) (err error) {
	_, _, errno := Syscall6(SYS_IOCTL, uintptr(fd), uintptr(TIOCSPGRP), uintptr(unsafe.Pointer(&pgid)), 0, 0, 0)
	if errno != 0 {
		return errno
	}
	return nil
}

// Exports for bigbuf_cosmo_test.go. The test has to live in package
// syscall_test - an in-package test cannot import testing here - so the
// macOS struct conversions need a window.

var (
	OpenAuxvForTest              = openAuxv
	DarwinStatfsToLinuxForTest   = darwinStatfsToLinux
	DarwinMntFlagsToLinuxForTest = darwinMntFlagsToLinux
	DarwinUtsnameToLinuxForTest  = darwinUtsnameToLinux
)

// Exports for inotify_cosmo_test.go.

type InotifyQueueForTest = inotifyQueue

const InotifyQueueMaxForTest = inotifyQueueMax

var KernelLeaseWaitsForTest = kernelLeaseWaits

func (queue *inotifyQueue) PushForTest(wd int32, mask, cookie uint32, name string) {
	queue.push(wd, mask, cookie, name)
}

func (queue *inotifyQueue) RecordsForTest() [][]byte {
	return queue.records
}

// InotifyRechecksForTest drives the recheck timer of an instance with no source.
type InotifyRechecksForTest struct{ ino inotifyInstance }

func (test *InotifyRechecksForTest) Recheck(path string, millis uint32, again func()) {
	test.ino.busy.L = &test.ino.mu
	test.ino.recheck(path, millis, again)
}

func (test *InotifyRechecksForTest) Age(millis uint32) { test.ino.ageRechecks(millis) }

func (test *InotifyRechecksForTest) Pending() int { return len(test.ino.rechecks) }

// InotifyLiveForTest counts the instances that have not let go of everything.
func InotifyLiveForTest() int {
	return int(inotifyLive.Load())
}

// InotifyDoneForTest returns what closes when an instance has let go of
// everything, or nil for any other descriptor.
func InotifyDoneForTest(fd int) <-chan struct{} {
	inotifies.Lock()
	defer inotifies.Unlock()
	if ino := inotifies.m[fd]; ino != nil {
		return ino.done
	}
	return nil
}

const (
	AppleMntRdonlyForTest  = appleMNT_RDONLY
	AppleMntSyncForTest    = appleMNT_SYNCHRONOUS
	AppleMntNoexecForTest  = appleMNT_NOEXEC
	AppleMntNosuidForTest  = appleMNT_NOSUID
	AppleMntNodevForTest   = appleMNT_NODEV
	AppleMntNoatimeForTest = appleMNT_NOATIME

	LinuxStRdonlyForTest  = linuxST_RDONLY
	LinuxStNosuidForTest  = linuxST_NOSUID
	LinuxStNodevForTest   = linuxST_NODEV
	LinuxStNoexecForTest  = linuxST_NOEXEC
	LinuxStSyncForTest    = linuxST_SYNCHRONOUS
	LinuxStNoatimeForTest = linuxST_NOATIME
)

// Export for timerfd_cosmo_test.go and memfd_cosmo_test.go: the emulations, on a host that has the calls.
type TimerfdSpecForTest = timerfdSpec

func TimerfdEmulatedForTest(clock, flags int) (int, error) {
	fd, _, errno := timerfdCreate(uintptr(clock), uintptr(flags))
	if errno != 0 {
		return -1, errno
	}
	return int(fd), nil
}

func TimerfdSetEmulatedForTest(fd, flags int, value, old *timerfdSpec) error {
	if errno := timerfdSet(fd, uintptr(flags), value, old); errno != 0 {
		return errno
	}
	return nil
}

func TimerfdGetEmulatedForTest(fd int, value *timerfdSpec) error {
	if errno := timerfdGet(fd, value); errno != 0 {
		return errno
	}
	return nil
}

const MemfdCreateForTest = sysMemfdCreate

// Export for pipecalls_cosmo_test.go and atcalls_cosmo_test.go.
const (
	Openat2ForTest  = sysOpenat2
	ExecveatForTest = sysExecveat
)

type OpenHowForTest = openHow

func SpliceEmulatedForTest(from int, fromAt *int64, to int, toAt *int64, length int, flags int) (int, error) {
	moved, errno := spliceCopy(from, fromAt, to, toAt, length, uintptr(flags))
	if errno != 0 {
		return 0, errno
	}
	return int(moved), nil
}

func VmspliceEmulatedForTest(fd int, vectors []Iovec, flags int) (int, error) {
	wrote, errno := vmspliceWrite(fd, uintptr(unsafe.Pointer(&vectors[0])), uintptr(len(vectors)), uintptr(flags))
	if errno != 0 {
		return 0, errno
	}
	return int(wrote), nil
}

func Openat2EmulatedForTest(dirfd int, path string, how *openHow, size uintptr) (int, error) {
	text, err := BytePtrFromString(path)
	if err != nil {
		return -1, err
	}
	fd, errno := openAt2(uintptr(dirfd), uintptr(unsafe.Pointer(text)), how, size)
	if errno != 0 {
		return -1, errno
	}
	return int(fd), nil
}

func ExecveatEmulatedForTest(dirfd int, path string, argv, envp []*byte, flags int) error {
	text, err := BytePtrFromString(path)
	if err != nil {
		return err
	}
	return execveAt(dirfd, text, uintptr(unsafe.Pointer(&argv[0])), uintptr(unsafe.Pointer(&envp[0])), uintptr(flags))
}

func MemfdEmulatedForTest(name string, flags int) (int, error) {
	text, err := BytePtrFromString(name)
	if err != nil {
		return -1, err
	}
	fd, errno := memfdCreate(text, uintptr(flags))
	if errno != 0 {
		return -1, errno
	}
	return int(fd), nil
}

// Export for eventfd_cosmo_test.go: the emulation, on a host that has an eventfd of its own.
func EventfdEmulatedForTest(initial uint32, flags int) (int, error) {
	fd, _, errno := eventfdCreate(SYS_EVENTFD2, uintptr(initial), uintptr(flags))
	if errno != 0 {
		return -1, errno
	}
	return int(fd), nil
}

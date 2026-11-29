// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// waitid_cosmo.go holds what waitid means on Linux and on Apple: the options and the record of a child.

package cosmo

// Linux waitid options, and Apple's where the value differs. WNOHANG and
// WEXITED have one value on both.
const (
	waitidNoHang         = 0x1
	waitidExited         = 0x4
	linuxWaitidStopped   = 0x2
	linuxWaitidContinued = 0x8
	linuxWaitidNoWait    = 0x01000000
	appleWaitidStopped   = 0x8
	appleWaitidContinued = 0x10
	appleWaitidNoWait    = 0x20
)

// waitidMaxType is P_PGID, the last id type both systems have.
const waitidMaxType = 2

// Child codes that carry a signal number in si_status. Both systems give
// them these values.
const (
	cldKilled    = 2
	cldDumped    = 3
	cldTrapped   = 4
	cldStopped   = 5
	cldContinued = 6
)

const waitidLinuxSIGCHLD = 17

// DarwinWaitidOptions maps the options of a Linux waitid to Apple's. The
// second result is false for an option Apple has no equal of.
//
//go:nosplit
func DarwinWaitidOptions(linux uintptr) (apple uintptr, ok bool) {
	const known = waitidNoHang | waitidExited | linuxWaitidStopped | linuxWaitidContinued | linuxWaitidNoWait
	if linux&^uintptr(known) != 0 {
		return 0, false
	}
	apple = linux & (waitidNoHang | waitidExited)
	if linux&linuxWaitidStopped != 0 {
		apple |= appleWaitidStopped
	}
	if linux&linuxWaitidContinued != 0 {
		apple |= appleWaitidContinued
	}
	if linux&linuxWaitidNoWait != 0 {
		apple |= appleWaitidNoWait
	}
	return apple, true
}

// AppleChildInfo is Apple's siginfo_t, with the fields waitid fills named.
type AppleChildInfo struct {
	Signo  int32
	Errno  int32
	Code   int32
	Pid    int32
	Uid    uint32
	Status int32
	_      [80]byte
}

// LinuxChildInfo is the start of Linux's siginfo_t as waitid fills it. The
// fields of the child come after padding that Apple does not have.
type LinuxChildInfo struct {
	Signo  int32
	Errno  int32
	Code   int32
	_      int32
	Pid    int32
	Uid    uint32
	Status int32
}

// DarwinChildInfoToLinux writes what Apple's waitid reported as Linux
// reports it. A signal number in the status becomes Linux's. With no child
// to report, as after WNOHANG, the record stays zero.
//
//go:nosplit
func DarwinChildInfoToLinux(dst *LinuxChildInfo, src *AppleChildInfo) {
	*dst = LinuxChildInfo{}
	if src.Pid == 0 {
		return
	}
	dst.Signo = waitidLinuxSIGCHLD
	dst.Code = src.Code
	dst.Pid = src.Pid
	dst.Uid = src.Uid
	dst.Status = src.Status
	switch src.Code {
	case cldKilled, cldDumped, cldTrapped, cldStopped, cldContinued:
		if linux, ok := darwinXlatSignalA2L(uintptr(src.Status)); ok {
			dst.Status = int32(linux)
		}
	}
}

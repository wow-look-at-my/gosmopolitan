// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// thread_cosmo.go holds what the calls about a thread and its process mean on Linux and on Apple.

package cosmo

// Flags of faccessat2. Linux and Apple give each a different value.
const (
	linuxAccessEffective = 0x200
	linuxAccessNoFollow  = 0x100
	appleAccessEffective = 0x10
	appleAccessNoFollow  = 0x20
)

// DarwinAccessFlags maps the flags of a Linux faccessat2 to Apple's. The
// second result is false for a flag Apple has no equal of.
//
//go:nosplit
func DarwinAccessFlags(linux uintptr) (apple uintptr, ok bool) {
	if linux&^(linuxAccessEffective|linuxAccessNoFollow) != 0 {
		return 0, false
	}
	if linux&linuxAccessEffective != 0 {
		apple |= appleAccessEffective
	}
	if linux&linuxAccessNoFollow != 0 {
		apple |= appleAccessNoFollow
	}
	return apple, true
}

// AppleProcessInfo is the record proc_pidinfo writes for a process. Its
// layout is struct proc_bsdinfo of Apple's sys/proc_info.h.
type AppleProcessInfo struct {
	Flags      uint32
	Status     uint32
	ExitStatus uint32
	Pid        uint32
	Parent     uint32
	User       uint32
	Group      uint32
	RealUser   uint32
	RealGroup  uint32
	SavedUser  uint32
	SavedGroup uint32
	_          uint32
	Command    [16]byte
	Name       [32]byte
	Files      uint32
	ProcGroup  uint32
	JobControl uint32
	Terminal   uint32
	Foreground uint32
	Nice       int32
	StartSec   uint64
	StartUsec  uint64
}

// appleProcessInfoFlavor is PROC_PIDTBSDINFO, the request for that record.
const appleProcessInfoFlavor = 3

// LinuxThreadNameSize is the size of the name of a Linux thread, with its last zero byte.
const LinuxThreadNameSize = 16

// The prctl options that name the calling thread.
const (
	prctlSetName = 15
	prctlGetName = 16
)

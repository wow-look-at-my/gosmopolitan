// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// statx on a macOS host, over the stat calls.

package syscall

import (
	"internal/runtime/syscall/cosmo"
	"unsafe"
)

const (
	// linuxSTATX_BASIC_STATS is the fields a stat fills.
	linuxSTATX_BASIC_STATS = 0x7ff
	linuxSTATX_RESERVED    = 0x80000000

	linuxAT_NO_AUTOMOUNT    = 0x800
	linuxAT_EMPTY_PATH      = 0x1000
	linuxAT_STATX_SYNC_TYPE = 0x6000

	statxPathMax = 4096
)

type linuxStatxTime struct {
	Sec  int64
	Nsec uint32
	_    int32
}

// linuxStatx is Linux's struct statx.
type linuxStatx struct {
	Mask           uint32
	Blksize        uint32
	Attributes     uint64
	Nlink          uint32
	Uid            uint32
	Gid            uint32
	Mode           uint16
	_              uint16
	Ino            uint64
	Size           uint64
	Blocks         uint64
	AttributesMask uint64
	Atime          linuxStatxTime
	Btime          linuxStatxTime
	Ctime          linuxStatxTime
	Mtime          linuxStatxTime
	RdevMajor      uint32
	RdevMinor      uint32
	DevMajor       uint32
	DevMinor       uint32
	_              [14]uint64
}

// darwinStatxTrap reports whether trap is statx on a host with none.
//
//go:nosplit
func darwinStatxTrap(trap uintptr) bool {
	return trap == sysStatx && cosmo.Darwin()
}

// darwinStatxSyscall serves a trapped statx. The pointers may be into the
// caller's stack, and the work below can grow that stack.
//
//go:nosplit
func darwinStatxSyscall(dirfd, path, flags, mask, buf uintptr) (r1, r2 uintptr, err Errno) {
	return epollResult(0, statxOverStat(int(int32(dirfd)), (*byte)(unsafe.Pointer(path)), int(flags), uint32(mask), (*linuxStatx)(unsafe.Pointer(buf))))
}

// statxOverStat answers statx with what fstatat or fstat reports. The mask
// of the answer names the basic fields alone, as it does on a Linux file
// system that keeps no more.
func statxOverStat(dirfd int, path *byte, flags int, mask uint32, out *linuxStatx) Errno {
	if path == nil || out == nil {
		return EFAULT
	}
	const known = AT_SYMLINK_NOFOLLOW | linuxAT_NO_AUTOMOUNT | linuxAT_EMPTY_PATH | linuxAT_STATX_SYNC_TYPE
	if mask&linuxSTATX_RESERVED != 0 || flags&^known != 0 || flags&linuxAT_STATX_SYNC_TYPE == linuxAT_STATX_SYNC_TYPE {
		return EINVAL
	}
	name := make([]byte, 0, 64)
	for {
		char := *(*byte)(unsafe.Add(unsafe.Pointer(path), len(name)))
		if char == 0 {
			break
		}
		if len(name) == statxPathMax {
			return ENAMETOOLONG
		}
		name = append(name, char)
	}
	var st Stat_t
	var failure error
	switch {
	case len(name) > 0:
		failure = fstatat(dirfd, string(name), &st, flags&AT_SYMLINK_NOFOLLOW)
	case flags&linuxAT_EMPTY_PATH == 0:
		return ENOENT
	case dirfd == _AT_FDCWD:
		failure = fstatat(dirfd, ".", &st, 0)
	default:
		failure = Fstat(dirfd, &st)
	}
	if failure != nil {
		return failure.(Errno)
	}
	*out = linuxStatx{
		Mask:      linuxSTATX_BASIC_STATS,
		Blksize:   uint32(st.Blksize),
		Nlink:     uint32(st.Nlink),
		Uid:       st.Uid,
		Gid:       st.Gid,
		Mode:      uint16(st.Mode),
		Ino:       st.Ino,
		Size:      uint64(st.Size),
		Blocks:    uint64(st.Blocks),
		Atime:     linuxStatxTime{Sec: int64(st.Atim.Sec), Nsec: uint32(st.Atim.Nsec)},
		Ctime:     linuxStatxTime{Sec: int64(st.Ctim.Sec), Nsec: uint32(st.Ctim.Nsec)},
		Mtime:     linuxStatxTime{Sec: int64(st.Mtim.Sec), Nsec: uint32(st.Mtim.Nsec)},
		RdevMajor: statxMajor(uint64(st.Rdev)),
		RdevMinor: statxMinor(uint64(st.Rdev)),
		DevMajor:  statxMajor(uint64(st.Dev)),
		DevMinor:  statxMinor(uint64(st.Dev)),
	}
	return 0
}

// statxMajor and statxMinor split a device number as Linux packs one, so
// the pair names the device that a stat of the same file reports.
func statxMajor(dev uint64) uint32 {
	return uint32((dev>>32)&0xfffff000) | uint32((dev>>8)&0xfff)
}

func statxMinor(dev uint64) uint32 {
	return uint32((dev>>12)&0xffffff00) | uint32(dev&0xff)
}

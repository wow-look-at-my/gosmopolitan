// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// xsyscalls_cosmo_amd64.go holds the amd64 numbers of the calls checkXsysCalls issues.

package main

const (
	xsysFsetxattr    = 190
	xsysFgetxattr    = 193
	xsysFlistxattr   = 196
	xsysRemovexattr  = 197
	xsysFremovexattr = 199
	xsysExitGroup    = 231
	xsysGetitimer    = 36
	xsysSetitimer    = 38
	xsysClockGetres  = 229
	xsysTimes        = 100
	xsysFadvise      = 221
	xsysPreadv2      = 327
	xsysPwritev2     = 328
	xsysStatx        = 332
	xsysSysinfo      = 99

	xsysClockNanosleep = 230
	xsysSigprocmask    = 14
	xsysSyncfs         = 306
	xsysCopyFileRange  = 326
	xsysCloseRange     = 436

	xsysClockSettime = 227
	xsysSethostname  = 170
	xsysSettimeofday = 164
	xsysShmget       = 29
	xsysShmctl       = 31
	xsysShmat        = 30
	xsysShmdt        = 67

	xsysSyncFileRange = 277
	xsysGetaffinity   = 204
	xsysSchedYield    = 24
	xsysTkill         = 200
	xsysTgkill        = 234
	xsysSigpending    = 127
	xsysGetresuid     = 118
	xsysGetresgid     = 120
	xsysGetrlimit     = 97
	xsysSetrlimit     = 160
	xsysPrctl         = 157
	xsysFaccessat2    = 439
)

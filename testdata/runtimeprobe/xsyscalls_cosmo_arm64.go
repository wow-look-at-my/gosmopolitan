// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// xsyscalls_cosmo_arm64.go holds the arm64 numbers of the calls checkXsysCalls issues.

package main

const (
	xsysFsetxattr    = 7
	xsysFgetxattr    = 10
	xsysFlistxattr   = 13
	xsysRemovexattr  = 14
	xsysFremovexattr = 16
	xsysExitGroup    = 94
	xsysGetitimer    = 102
	xsysSetitimer    = 103
	xsysClockGetres  = 114
	xsysTimes        = 153
	xsysFadvise      = 223
	xsysPreadv2      = 286
	xsysPwritev2     = 287
	xsysStatx        = 291
	xsysSysinfo      = 179

	xsysClockNanosleep = 115
	xsysSigprocmask    = 135
	xsysSyncfs         = 267
	xsysCopyFileRange  = 285
	xsysCloseRange     = 436

	xsysClockSettime = 112
	xsysSethostname  = 161
	xsysSettimeofday = 170
	xsysShmget       = 194
	xsysShmctl       = 195
	xsysShmat        = 196
	xsysShmdt        = 197
)

// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// atcalls_cosmo_arm64.go holds sysOpenat2 and sysExecveat.

package syscall

// The numbers of openat2 and execveat.
const (
	sysOpenat2  = SYS_OPENAT2
	sysExecveat = SYS_EXECVEAT
)

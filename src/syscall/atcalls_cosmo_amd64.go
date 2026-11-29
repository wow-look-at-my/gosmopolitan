// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// atcalls_cosmo_amd64.go holds sysOpenat2 and sysExecveat.

package syscall

// The numbers of openat2 and execveat, which the table of this architecture does not carry.
const (
	sysOpenat2  = 437
	sysExecveat = 322
)

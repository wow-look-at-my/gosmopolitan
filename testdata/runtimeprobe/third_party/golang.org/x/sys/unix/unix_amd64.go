// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

package unix

import "syscall"

//go:noescape
func gettimeofday(tv *syscall.Timeval) (err syscall.Errno)

// Gettimeofday reads the clock through the assembly, as the module does on amd64.
func Gettimeofday(tv *syscall.Timeval) error {
	if errno := gettimeofday(tv); errno != 0 {
		return errno
	}
	return nil
}

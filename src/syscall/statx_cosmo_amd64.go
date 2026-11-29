// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// statx_cosmo_amd64.go holds sysStatx.

package syscall

// sysStatx is the number of statx, which the table of this architecture does not carry.
const sysStatx = 332

// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// filerange_cosmo_amd64.go holds sysCloseRange.

package syscall

// sysCloseRange is the number of close_range, which the table of this architecture does not carry.
const sysCloseRange = 436

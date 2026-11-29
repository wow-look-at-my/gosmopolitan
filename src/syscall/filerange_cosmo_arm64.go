// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// filerange_cosmo_arm64.go holds sysCloseRange.

package syscall

// sysCloseRange is the number of close_range.
const sysCloseRange = SYS_CLOSE_RANGE

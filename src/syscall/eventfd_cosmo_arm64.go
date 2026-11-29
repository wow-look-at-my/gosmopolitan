// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// eventfd_cosmo_arm64.go holds eventfdOldTrap.

package syscall

// eventfdOldTrap is a number no call has: the arm64 table has only eventfd2.
const eventfdOldTrap = ^uintptr(4)

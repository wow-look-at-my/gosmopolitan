// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// eventfd_cosmo_amd64.go holds eventfdOldTrap.

package syscall

// eventfdOldTrap is the number of the eventfd call that takes no flags.
const eventfdOldTrap = SYS_EVENTFD

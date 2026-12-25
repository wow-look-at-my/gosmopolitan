// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

package modload

import "testing"

func TestOrgForkBranchTakesOnlyABranch(t *testing.T) {
	const place = "github.com/wow-look-at-my/go-m"
	for rev, want := range map[string]string{
		"": "", "latest": "", "upgrade": "", "patch": "", "HEAD": "", "v0.0.0": "",
		"main": "main", "topic/next": "topic/next", "v1": "v1", "abc": "abc",
	} {
		got, err := OrgForkBranch(place, rev)
		if err != nil || got != want {
			t.Errorf("OrgForkBranch(%q) = %q, %v, want %q", rev, got, err, want)
		}
	}
	for _, rev := range []string{"v1.2.3", "v0.0.0-20260102030405-0123456789ab", "0123456", "0123456789abcdef0123456789abcdef01234567"} {
		if got, err := OrgForkBranch(place, rev); err == nil {
			t.Errorf("OrgForkBranch(%q) = %q, want an error", rev, got)
		}
	}
}

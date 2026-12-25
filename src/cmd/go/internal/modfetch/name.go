// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

// name.go holds NameAt.

package modfetch

import (
	"context"
	"io/fs"
	pathpkg "path"

	"cmd/go/internal/modfetch/codehost"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
)

// NameAt returns the name in the go.mod file for path at rev, which is a
// version, a branch or a query for the newest. It reads the repository, so that
// path and name can disagree. A path that only a proxy serves does not exist here.
func (f *Fetcher) NameAt(ctx context.Context, path, rev string) (name string, err error) {
	err = TryProxies(func(proxy string) error {
		repo, err := lookup(f, ctx, proxy, path)
		if err != nil {
			return err
		}
		r, ok := repo.(*codeRepo)
		if !ok {
			return fs.ErrNotExist
		}
		var info *codehost.RevInfo
		switch rev {
		case "", "HEAD", "latest", "upgrade", "patch":
			info, err = r.code.Latest(ctx)
		default:
			if module.IsPseudoVersion(rev) {
				if rev, err = module.PseudoVersionRev(rev); err != nil {
					return err
				}
			}
			info, err = r.code.Stat(ctx, rev)
		}
		if err != nil {
			return err
		}
		data, err := r.code.ReadFile(ctx, info.Name, pathpkg.Join(r.codeDir, "go.mod"), codehost.MaxGoMod)
		name = modfile.ModulePath(data)
		return err
	})
	return name, err
}

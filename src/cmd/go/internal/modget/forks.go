// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

package modget

import (
	"context"
	"fmt"
	"os"
	"slices"

	"cmd/go/internal/base"
	"cmd/go/internal/modload"
	"cmd/go/internal/orgmod"
	"cmd/go/internal/str"

	"golang.org/x/mod/module"
)

// dropForks handles each PLACE@none that names a fork in go.mod, and returns the
// other queries. The build then has the original again.
func dropForks(ld *modload.Loader, ctx context.Context, queries []*query) []*query {
	modload.LoadModFile(ld, ctx)
	var places []string
	queries = slices.DeleteFunc(queries, func(q *query) bool {
		if q.version != "none" || !modload.HasForkAt(ld, q.pattern) {
			return false
		}
		places = append(places, q.pattern)
		return true
	})
	if len(places) > 0 {
		modload.EditForks(ld, ctx, nil, places)
	}
	return queries
}

// foundFork reports whether the module m that q resolved to is a fork. It
// records the fork for useForks.
func (r *resolver) foundFork(ld *modload.Loader, ctx context.Context, q *query, m module.Version) bool {
	if m.Path == "" || q.version == "none" || !str.HasPathPrefix(q.pattern, m.Path) ||
		r.initialSelected(m.Path) != "none" || modload.Replacement(ld, m).Path != "" {
		// A module that this build already has under its path is not a fork. Its
		// new version has a new name, and an import has to follow that.
		return false
	}
	name := modload.ForkName(ld, ctx, m)
	if name == "" {
		return false
	}
	fork := modload.Fork{Name: name, Place: m}
	if orgmod.IsOrg(m.Path) {
		var err error
		if fork.Branch, err = modload.OrgForkBranch(m.Path, q.version); err != nil {
			reportError(q, err)
		}
	}
	if r.forks == nil {
		r.forks = map[*query]modload.Fork{}
	}
	r.forks[q] = fork
	return true
}

// moveToMajor reports whether q found nothing because it names the plain
// repository of a fork whose name ends in a major version. It records the path
// to ask for, for useForks.
func (r *resolver) moveToMajor(ld *modload.Loader, ctx context.Context, q *query) bool {
	if q.patternIsLocal || q.isWildcard() || q.version == "none" || q.pattern == "all" {
		return false
	}
	_, path := modload.MajorFork(ld, ctx, q.pattern, q.version)
	if path == "" {
		return false
	}
	if r.moved == nil {
		r.moved = map[*query]string{}
	}
	r.moved[q] = path
	return true
}

// useForks puts the forks that the queries found in go.mod, and returns the
// queries with the names of their packages in place of the paths of the forks.
func (r *resolver) useForks(ld *modload.Loader, ctx context.Context, queries []*query) []*query {
	var forks []modload.Fork
	var next []*query
	for _, q := range queries {
		arg, fork := q.raw, r.forks[q]
		if arg == "" {
			arg = q.pattern
		}
		if fork.Name != "" {
			if !slices.Contains(forks, fork) {
				forks = append(forks, fork)
				fmt.Fprintf(os.Stderr, "go: building %s from its fork %s\n", fork.Name, fork.Place)
			}
			version := r.initialSelected(fork.Name)
			if version == "none" {
				version = modload.ZeroVersion(fork.Name)
			}
			arg = fork.Rename(q.pattern) + "@" + version
		}
		if path := r.moved[q]; path != "" {
			if arg = path; q.rawVersion != "" {
				arg += "@" + q.rawVersion
			}
		}
		renamed, err := newQuery(ld, arg)
		if err != nil {
			base.Fatal(err)
		}
		if q.raw == "" {
			renamed.raw = ""
		}
		next = append(next, renamed)
	}
	modload.EditForks(ld, ctx, forks, nil)
	return next
}

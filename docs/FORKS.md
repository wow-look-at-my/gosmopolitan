# Forks and copies of a dependency

To change a dependency, fork its repository. The fork builds as it is. Nobody renames its module, and no import changes in the fork or in its users.

```bash
go get github.com/wow-look-at-my/go-crypto
```

```go.mod
require golang.org/x/crypto v0.62.0

replace golang.org/x/crypto => github.com/wow-look-at-my/go-crypto v0.0.0
```

## Name and place

A module has a name, which its `go.mod` file declares. It has a place, which is the path it is fetched from. Upstream Go refuses a module whose place is not its name. This toolchain reads that module as a fork. The code is `src/cmd/go/internal/modload/forks.go`.

| What you write | What it does |
|---|---|
| `go get PLACE`, `go get PLACE/pkg@v1.2.3` | records the fork as a `replace` line, and requires the name |
| `go get PLACE@none` | drops the fork, so the original builds again |
| `require PLACE v1.2.3` | builds with the fork. `go mod tidy` writes the usual form |
| `go install PLACE/cmd/x@latest`, `go run PLACE/cmd/x@latest` | builds the command from the fork |
| `go list -m PLACE`, `go mod download PLACE` | takes the place for the name |
| `import "PLACE/pkg"` | fails, and the error has the import path to use |

- `go get PLACE@BRANCH` of an org repository writes `// branch=BRANCH` on the `replace` line, since the build of an org repository follows a branch. A version or a commit there is an error.
- The name of a library can end in a major version, such as `/v2`. Take the plain repository of the fork then. `go get` adds the version to the place, which the module system asks for.
- The generators of a fork run by the rule for its name (docs/GENDEP.md). The fork has the generated files of the original in its repository.
- `go get` prints `building NAME from its fork PLACE`.
- A comment on the `require` line, such as `// branch=NAME`, moves to the `replace` line.
- A module that the build has already under its path is no fork when a new version changes its name. That is a rename. The error says so.

## Forks of dependencies

The `replace` lines of an org module that name a fork reach each build that uses the module. The user of the module writes nothing. A build records the checksum of such a fork in `go.sum` by itself, unless it has an explicit `-mod` flag. A `replace` line of the main module comes first. Org modules with multiple forks of one library are an error until the main module picks one.

A module outside the org cannot do that. Its `replace` lines stay its own, as upstream. If they did not, any dependency can swap a library of the whole program. When such a module requires a fork by its place, the error has the `go mod edit` command that takes the fork over.

## No copies

A build refuses a `vendor` directory with Go code in it. `go mod vendor` and `-mod=vendor` fail. GOPATH mode refuses an import that resolves to a copy. The code is `src/cmd/go/internal/modload/vendored.go`.

- The commands that only read and write `go.mod` still run next to a copy, such as `go mod tidy`.
- A `vendor` directory of another language is left alone.
- `src` and `src/cmd` of this repository have a `vendor` directory, since they build before there is a module cache. `TESTGO_VENDOR` gives the test binary of `cmd/go` the same for a small module. The `go` command does not read it.

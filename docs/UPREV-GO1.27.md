# Uprevving the fork to go1.27.0

This is the record of the go1.26.5 -> go1.27.0 merge. This file is the detail a minor-version bump needs and a patch bump does not.

## Why a minor bump conflicts and a patch bump does not

The fork's TAGS of the history merges release. A patch tag (go1.26.4, go1.26.5) sits on `release-branch.go1.26`, so merging the next patch tag replays a handful of backports and conflicts on VERSION alone. A small tag sits on a NEW release branch cut from master. As a result, the merge base moves back to the point where `release-branch.go1.26` left. Every backport the fork already carries then meets upstream's own version of the same change, and git reports it as a conflict even though.

go1.26.5 -> go1.27.0: 1,748 upstream commits, conflicted files, of which 29 were pure release-branch-versus-master noise.

## Triage: separate noise from real disagreement

```sh
git diff --name-only go1.26.5 HEAD -- <conflicted file>
```

An empty result means the fork never edited that file since the tag. It has no stake in the conflict and upstream's.

```sh
git show :3:<file> > <file>   # stage 3 is "theirs"
```

29 of the files resolved this way, including all and the SIMD generator output. Do this pass first. What remains is small enough to read.

## Resolutions worth knowing about

- **`src/net/http/h2_bundle.go` is gone.** go1.27 deleted the generated bundle and moved HTTP/2 into `src/net/http/internal/http2/`, an ordinary in-tree package. `golang.org/x/net/http2` is no longer synchronized with std. The fork never edited the bundle. The deletion is accepted as-is.
- **`runtime/os_linux32.go` was upstreamed.** The fork's kernel-version selection of the 64-bit time syscalls is now upstream's code, so upstream's file wins whole. It additionally replaces the `setNsec` downgrade with `mustDowncastToTimespec32`.
- **The fork's vendored `x/tools` backports are superseded.** go1.27 vendors a newer x/tools that already contains them. After resolving, the vendored byte of the tree matches go1.27.0 for byte. Only `klauspost/compress` (the linker's zstd DWARF encoder) is re-added on top of upstream's module files.
- **`funcNamePiecesForPrint` returns pieces now**, not three. The fork's `printFuncName` keeps its table-aliasing prefix argument and passes all five.
- **`adjustframe` moved its dead-frame check** below the frame-pointer adjustment. The fork's non-allocating `funcnamePieces` debug print moves with it: `funcname` allocates in this fork, and allocating during a stack copy is not an option.
- **`mkinlcall` takes both `loopDepth` and `profile`.** The fork threads the first for loop-aware inlining. Go1.27 added the second.
- **wasm opcodes are a union.** The fork's threads-proposal atomics (0xFE) and upstream's SIMD (0xFD) both extend the same enum. `anames.go` is generated: check the union with `go run ../stringer.go -i a.out.go -o <tmp> -p wasm` and diff.

## Rules a patch bump needs too

- **A vendored module is a submodule here.** Upstream edits files inside it, so git reports a change/delete and a file/directory conflict. Remove upstream's files, restore the gitlink with `git reset HEAD -- <path>`, then check out the commit upstream vendors and `git add` the path.
- **The x/tools line follows x/mod.** Each x/mod release requires an x/tools release. The `replace` line in `src/cmd/go.mod` names that x/tools release on its left side. The go.mod file, the go.sum file and modules.txt all name the same x/mod version. Upstream can vendor a pseudo-version that sorts below the x/mod this fork requires. Take the first tagged release that holds the change.
- **A new export-data version is a fork version.** `internal/pkgbits` spends V5 and V6 on fork fields. Give an upstream field the next free number. Make the same change in gosmopolitan_tools on the branch of the same name. A new number only adds a version. The tools side can merge first.
- **A Windows runtime fix has a second home.** `os_cosmo_nt_*.go` copies the shape of `os_windows.go` and `signal_windows.go`, and no conflict names it. Read `git diff <old tag> <new tag> -- 'src/runtime/*_windows.go'` against those files.
- **A test that writes a package variable calls `t.Serial`.** `go vet` finds a direct write in a test function. It does not find one in a helper, so read upstream's new helpers.
- **A `.syso` file must be the real object.** The go command refuses a file that is not an object. An LFS pointer is not one. Run `git lfs pull` before `make.bash` in a clone that skips LFS.

## Internal APIs a minor bump moves under the fork

These break the build rather than a build tag, so `go build std` for cosmo is not enough on its own — build every port the fork.

- `decoderune` takes and returns a `uint` index.
- The ssa generator's `regMask` is a struct (`v1`, `v2`) with `union`/`addReg` methods, not a scalar. Do not hand-merge `opGen.go`. Run `go run -C=_gen .` in `cmd/compile/internal/ssa` and commit what it writes.
- `internal/runtime/atomic` exports its linknames from `linkname.go` under `//go:linknamestd`, and a second `//go:linkname` for the same name is now a compile error.
- `mutexMLocksDelta` for mutexes scale `gp.m.locks`. An M can tell it releases its last mutex even with preemption disabled for other. Every lock implementation must use it.

## The linker's cross-package reference check

go1.27's `cmd/link` rejects a reference from one std package's assembly to another package's symbol unless the DEFINING object carries a linkname push. Shapes bit the cosmo port:

1. **A Go var shadowed by an assembly definition.** `runtime.__hostos` and `runtime.__syslib` had a Go `var` carrying `//go:linkname` AND a `DATA`/`GLOBL` pair in the. The assembly definition is what the linker resolves, so the push never reached it. Fix: delete the assembly definitions and let the Go declarations own the symbols. The rt0 stubs still write them.
2. **Assembly-only helpers.** The check's own comment names the remedy: it looks for a linkname on the symbol's ABI wrapper, which a Go declaration creates. The translation helpers take their arguments in registers and are not callable from Go. Their declarations say so, and exist only to carry the push.

`grep -rhoE 'runtime·[A-Za-z0-9_]+' --include='*.s' src/syscall src/internal/runtime/syscall` lists every symbol subject to this check.

## What was verified

- `make.bash` on linux/amd64.
- `GOOS=cosmo go build std` for amd64 and arm64.
- `go build std` for js/wasm and wasip1/wasm, each also under `GOWASM=threads`.
- `go test -short go/build cmd/internal/moddeps`.
- A fat APE of `testdata/fizzbuzz` and of `testdata/runtimeprobe`, both with their `.dbg` sidecar, executed on linux/amd64.
- The full `testdata/ape/apetest` suite against both binaries.

# The shared build cache

The cache is `github.com/wow-look-at-my/go-s3-server/cacheclient`, a submodule under `src/cmd/vendor/`. Every part of it lives there. That means the directory on disk, the store under that directory, the broker, and the layering between them. `cmd/go/internal/cache` is a view of it for the go command.

## What each side owns

`cacheclient` owns caching. Its `cachedisk` package is the half that speaks to no network, so a program forbidden to depend on `net` can hold a cache anyway. `cmd/go`'s bootstrap build is that program, and `store_bootstrap.go` is where it takes the directory alone.

| file | what it is |
|---|---|
| `cachedisk/diskcache.go` | the directory: entry files, output files, the trim |
| `cachedisk/disklock.go` | the lock a writer takes, and the atomic file write |
| `cachedisk/diskhash.go` | `HashSize`, and the verify-mode record of what produced a key |
| `cachedisk/tier.go` | `Tiered`, so a trace can name which tier answered |
| `disk.go` | those names again, for a consumer that holds the whole client |
| `storetier.go` | the store under the directory, and which one answered |
| `brokerowner.go` | the owner: the hello queue, and a channel per child |
| `brokerchild.go` | the cache a child holds, which is its channel to the owner |
| `brokerwire.go` | the record each request and each reply is |
| `brokerflight.go` | one lookup and one store per action, however many ask |
| `opencache.go` | `OpenCache`, which decides owner or child |

`cmd/go/internal/cache` owns what the go command knows and the cache does not.

| file | what it is |
|---|---|
| `gocache.go` | the type names, the delegating helpers, and `GetMmap` |
| `actionhash.go` | the action hash: what a key MEANS is the go command's |
| `store.go` | reading the environment, naming the target and module, and the notice sink |
| `store_bootstrap.go` | the directory alone, for a build that may not have net |
| `default.go` | `GOCACHE`, and opening the cache once per process |
| `trace.go` | recording each lookup onto a build's trace lane |

A change to how the cache behaves goes in `cacheclient` and rides its branch. See CLAUDE.md, "A cmd/go change that needs a new client API rides the client's own branch."

## One build, one owner

A build is not one process. A test suite starts thousands of go commands a minute. A cache each of them opens for itself charges each of them separately. Each pays an index write, a trim, a connection to the store, and an exit held open to drain its own uploads. Measured, that is about 0.75 s in any process with something to upload.

The first go command opens the directory. It puts the store under it and serves both over shared memory, through `github.com/wow-look-at-my/go-ipc`. `serveBroker` creates a hello queue and names it in `GO_BUILDCACHE_BROKER`, so every process it starts finds it. A child creates a duplex channel of its own and names that channel on the hello queue. The owner then opens it. The channel exists before the owner hears of it, so the open never races the create.

A child holds a `brokerCache`. It has no `DiskCache`, no key index, and no connection to the store. It asks for an action and gets back the identity of a file the owner has already written. It then opens that file. The layout is the owner's, and the child computes the same name from the same directory.

That leaves one writer for the directory. So the trim has a single owner. The invariant `Cache.Close` describes is then enforceable rather than hoped for.

The owner holds the only connection to the store. Against a TLS endpoint that connection is HTTP/2, so the whole build costs one TLS handshake. The first request runs alone, because the transport dials a connection for each request that arrives before it learns the protocol. Every answer is read to its end before the client closes or cancels it, so an HTTP/1.1 endpoint keeps its connections too. Sessions stay in memory for one build and are never stored across go commands. Depth: `connreuse_test.go` in `cacheclient`.

The environment decides the shape:

- `GO_BUILDCACHE_BROKER` names a live owner's hello queue. A process that finds it set becomes a child, once the owner answers with the directory it writes into. A process that finds it unset becomes the owner. A name outlives the process that made it. So the owner's reply is what decides, not the name.
- `GO_BUILDCACHE_BROKER_OFF` makes every process open the cache for itself, which is what a bisect of a broker-shaped problem wants.

A test binary and a `go run` program are started with the environment the go command was started with. They do not get the go command's own environment. So `initDefaultCache` appends `cacheclient.BrokerEnviron()` to `cfg.OrigEnv`. A child started without those entries opens the directory for itself, which is the whole thing this exists to stop.

## Nothing spins

Every wait is a park. A send into a ring with room makes no system call at all. A side with nothing to read parks on a kernel wait rather than looking again. A second asker for an action already in flight blocks on `close(chan)`. Nothing polls, and no wait has a sleep in it.

`brokerflight.go` is the dedup, for both directions:

- **Get.** The first asker owns the flight and does the lookup. Everyone else parks on its channel. The owner closes the channel from a deferred call. A panic in the lookup then wakes the waiters rather than stranding them forever.
- **Put.** Two children that built the same object offer it at once. The first one's store is the one that happens. The rest park, then read the entry it produced. One body is read and stored one time.

The key leaves the map before the channel closes. The next ask therefore starts a flight of its own, rather than reading a result that is already spent.

## The channel carries no bodies

A request is a record: a correlation ID, the action ID, and a path for a put. A reply is the same ID, the output ID, the size, the mtime and the tier. The bytes are already in the cache directory, under the name the output ID gives them, and both processes can open that directory. A put names its body by path for the same reason. The owner reads that path before it answers. The child may therefore exit the moment `Put` returns.

A build compiles in parallel, so its replies come back in whatever order the owner finishes. The correlation ID is what puts each reply back in the hand of the caller waiting for it.

Each request has a local form. The owner answers it from the directory alone, and the store never hears of the action. `cache.Local` selects it, in the owner and in a child. The module index goes that way. The store refuses an index. A lookup there is a miss on every fresh machine.

A caller holding an open file names that file. One holding anything else spills to a temporary file first. The bytes have to reach another process. A path is what this protocol carries.

## A checkout is not in the key

Upstream keys a package of the main module on the directory it sits in, because its compile writes that directory into the object. A CI runner, a developer checkout and a git worktree each hold the tree at another path. Each then compiled every package of the module again, under a key no other machine asks for. A build with `-trimpath` and a test without it compiled each package twice on one machine for the same reason.

The go command now compiles such a package as `-trimpath` does. The compile names its source by module path, and the key names the module in place of the directory. One object serves every checkout, with the flag or without it. A module that a replace directive points at a directory takes the same route, under `module@version`. A package with cgo or SWIG keeps its directory, because the C compiler and the cgo tool write that path too. So does a package whose `-gcflags` carry a `-trimpath` of their own: those flags name its source.

The binary still names the files on disk. `writeLinkImportcfg` adds a `sourcedir module=directory` line for each such module. The linker rewrites each file name under the module to the directory, in the pclntab file table and in the DWARF line tables (`expandSourceDir`). A stack trace, `runtime.Caller` and a debugger read the same paths as before. A link with `-trimpath` gets no such line and keeps the module path.

What follows from one object for every checkout:

- **The link is per checkout.** The `sourcedir` lines are in the link's action ID.
- **A test result is per checkout.** The compiles no longer tell checkouts apart, and the binary does. `checkoutWord` adds the module directories to the test identity. It reads them from the compiles the tested package reaches, not from the whole binary. A package that only shares the binary leaves the result alone.
- **Tool output is stored trimmed.** `trimSourceDir` rewrites each file position in what the cache keeps, and `restoreSourceDir` puts the directory back at each print. A warning then names the file of the checkout that prints it. Both rewrite a position anywhere in the module, because the compiler reports an inlined call where its body is. Text that is no position stays as written.
- **A vet result is shared, and its text is not always.** The facts carry no path. A stdout stream that names a local directory, as `-json` does, is stored under a key with the package directory in it. A fix archive is too.

Code: `cmd/go/internal/work/moduledir.go` and `cmd/link/internal/ld/sourcedir.go`. `build_cache_moduledir_path.txt` and `vet_cache_checkout.txt` hold it.

## The standard library is not keyed on -trimpath

The compiler names a GOROOT file as `$GOROOT/src/...` on every machine, so the object of a standard package holds no directory. Upstream still gives `-trimpath` a second form of it, named by import path, under a second key. A build with the flag and a test without it then compiled every standard package twice for each compiler and each target.

The go command now compiles a GOROOT package the same way with the flag and without it. The flag is not in the key. A link with `-trimpath` gets the line `sourcedir $GOROOT/src=`. The linker takes that prefix off each file name, so the binary names `runtime/proc.go` as before. A go command with no GOROOT tree gets the same line, because it has no file to name.

A package with cgo or SWIG keeps the forms, and so does one whose `-gcflags` carry a `-trimpath`.

Code: `cmd/go/internal/work/moduledir.go` and `cmd/link/internal/ld/sourcedir.go`. `build_cache_goroot_trimpath.txt` holds it.

## A tool ID names the tool's source

Every compile key holds the ID of the compiler, so a new ID compiles every package of every project again. The ID must therefore change when the compiler changes, and at no other time.

The ID was the content of the archives the tool links. That content follows the host the tool is built for. A go command built for cosmo links the cosmo files of `runtime` and `syscall`. Each change to those files gave its compiler a new ID. The compiler source was the same, and the Linux build of that commit kept its ID. The compiler built for another host had a third ID.

The ID is now a hash of source files. The walk starts at the tool's main package. It reads each file the build selects that names no operating system, no architecture and no cgo, by file name or by build constraint. It follows the imports of those files only. A file for one platform is not in the ID, and neither is a package that only such files import.

Go builds are reproducible across hosts: the compiler writes the same object wherever it runs. The code of one host therefore cannot decide the output. The compiler that built the tool is not in the ID for the same reason. What follows:

- **One ID for every host.** The Linux, macOS and Windows builds of one entries of the commit share cache, and so do both payloads of an APE.
- **One ID for every build of the same source.** The bootstrap stages agree at once, and a publish stamp changes nothing.
- **A change to the shared source of `runtime` or of any package the compiler imports still moves the ID.** So does a change under `cmd/compile`.

A package with no directory to read gives the content ID of its archive. Code: `cmd/go/internal/work/toolids.go`, and `PlatformConstrained` in `cmd/go/internal/imports`.

The ID reads the source files that `cmd/dist` generates too, such as `cmd/internal/objabi/zbootstrap.go`. A tree that another program prepares must hold each of them with the bytes `cmd/dist` writes. A tree without one names another compiler.

### The table of calls is in the compile key, not in the ID

`cmd/internal/cosmoape/calls.go` lists the Linux calls that a macOS host does not answer. The compiler reads that table for a cosmo/arm64 compile and for no other target. Each change to the macOS emulation edits the table. With the table in the ID, each such change compiled every package of every target again.

No tool ID reads `calls.go` (`keyedSources` in `toolids.go`). The key of each cosmo/arm64 compile carries the ID of the table instead (`darwinCallsKey` in `cosmocalls.go`). A change to the table then moves the cosmo/arm64 keys and leaves every other target in the cache. `calls.go` declares the table and nothing else, and `TestCallsFileDeclaresTheTableAlone` holds it to that.

## One salt for every build of a version

Each key starts with a salt: the version of the go command, with every trailing `.r<run>` taken off. The VERSION file of the tree can end in such a stamp, and a publish adds one more. A build from source and a published build of that source then hash under one salt. Code: `stripPublishStamp` in `cmd/go/internal/cache/actionhash.go`.

## An archive is stamped with its content, not its action

Upstream stamps `actionID/contentID` into every package archive. The action ID names the inputs of one compile, so a compile with a different flag and the same object code writes a different file. Every key then holds its own bytes, and a store that addresses objects by content keeps a copy per key.

This toolchain stamps `contentID/contentID` into the archive. The go command keeps `actionID/contentID` in memory, in `a.buildID`, and a cache hit puts the action ID back from the key it asked for. Compiles whose output is the same now store one archive, and the dashboard's content-id comparison reads it as unchanged. The installed archive is the exception: `useCache` reads its action ID from the file. An install writes the full build ID into its copy. Depth: "Archive stamps" in `src/cmd/go/internal/work/buildid.go`.

The store's upload guard accepts both stamps. It checks the content half against the body, and the `action-id` metadata against the key.

## Tiers, and which one answered

`storeTier` puts the store under the disk cache. Disk stays authoritative. A hit there answers with no request at all. A body the store serves is written to disk before it is handed back. So a caller reads a file either way.

The look-ahead pool has somewhere to put what it fetches, which is what turns it on. `OnBatchEntries` writes an object to disk before the build asks for it. The ask is then a local read.

A hit served over the network reads exactly like one off local disk unless the cache says otherwise. That is the most useful thing a cache trace can say. So `Tiered` reports it. `DiskCache` answers `disk`. `storeTier` answers whichever tier served the body. `brokerCache` answers the tier the owner named in its reply.

`cmd/go/internal/cache/trace.go` records it on the build's trace lane, one slice per lookup and per store.

## Configuration

`GO_BUILDCACHE_CONFIG` configures the store. `openStore` reads it, then names what this build IS: the target it produces (`GOOS/GOARCH`), the toolchain version, and the main module. The module is not known when the cache opens. So `modload` calls `cache.SetSharedModule` once it knows, and that reaches the open store.

A run with `CI` set and no configuration is an error rather than a quiet local build. A build that silently stops sharing is how a cache regression hides. A store that is configured but cannot be reached is a slower build rather than a broken one. It says so on stderr.

The cache describes itself as it runs: which process owns it, what each tier answered, and what it moved.

The routine success reporting is always on: the index size on every go command, and a summary per batch. A cache in trouble reports as well.

`GOCACHELOG` names a file that takes those notices in place of stderr. A go command's output is DATA to whoever ran it, and tests across this tree run `go list` and read the answer. A routine line on that stream becomes a package name, a directory, or a file path somebody then opens. `dist test` sets the variable and prints the file at the end, so an outage reaches the build's output and never a test's.

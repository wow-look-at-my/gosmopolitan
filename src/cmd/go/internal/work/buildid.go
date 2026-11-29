// Copyright 2017 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"cmd/go/internal/base"
	"cmd/go/internal/cache"
	"cmd/go/internal/cfg"
	"cmd/go/internal/fsys"
	"cmd/go/internal/str"
	"cmd/internal/buildid"
	"cmd/internal/objabi"
	"cmd/internal/pathcache"
	"cmd/internal/quoted"
	"cmd/internal/telemetry/counter"
)

// Build IDs
//
// Go packages and binaries are stamped with build IDs that record both
// the action ID, which is a hash of the inputs to the action that produced
// the packages or binary, and the content ID, which is a hash of the action
// output, namely the archive or binary itself. The hash is the same one
// used by the build artifact cache (see cmd/go/internal/cache), but
// truncated when stored in packages and binaries, as the full length is not
// needed and is a bit unwieldy. The precise form is
//
//	actionID/[.../]contentID
//
// where the actionID and contentID are prepared by buildid.HashToString below.
// and are found by looking for the first or last slash.
// Usually the buildID is simply actionID/contentID, but see below for an
// exception.
//
// The build ID serves two primary purposes.
//
// 1. The action ID half allows installed packages and binaries to serve as
// one-element cache entries. If we intend to build math.a with a given
// set of inputs summarized in the action ID, and the installed math.a already
// has that action ID, we can reuse the installed math.a instead of rebuilding it.
//
// 2. The content ID half allows the easy preparation of action IDs for steps
// that consume a particular package or binary. The content hash of every
// input file for a given action must be included in the action ID hash.
// Storing the content ID in the build ID lets us read it from the file with
// minimal I/O, instead of reading and hashing the entire file.
// This is especially effective since packages and binaries are typically
// the largest inputs to an action.
//
// Separating action ID from content ID is important for reproducible builds.
// The compiler is compiled with itself. If an output were represented by its
// own action ID (instead of content ID) when computing the action ID of
// the next step in the build process, then the compiler could never have its
// own input action ID as its output action ID (short of a miraculous hash collision).
// Instead we use the content IDs to compute the next action ID, and because
// the content IDs converge, so too do the action IDs and therefore the
// build IDs and the overall compiler binary. See cmd/dist's cmdbootstrap
// for the actual convergence sequence.
//
// The “one-element cache” purpose is a bit more complex for installed
// binaries. For a binary, like cmd/gofmt, there are two steps: compile
// cmd/gofmt/*.go into main.a, and then link main.a into the gofmt binary.
// We do not install gofmt's main.a, only the gofmt binary. Being able to
// decide that the gofmt binary is up-to-date means computing the action ID
// for the final link of the gofmt binary and comparing it against the
// already-installed gofmt binary. But computing the action ID for the link
// means knowing the content ID of main.a, which we did not keep.
// To sidestep this problem, each binary actually stores an expanded build ID:
//
//	actionID(binary)/actionID(main.a)/contentID(main.a)/contentID(binary)
//
// (Note that this can be viewed equivalently as:
//
//	actionID(binary)/buildID(main.a)/contentID(binary)
//
// Storing the buildID(main.a) in the middle lets the computations that care
// about the prefix or suffix halves ignore the middle and preserves the
// original build ID as a contiguous string.)
//
// During the build, when it's time to build main.a, the gofmt binary has the
// information needed to decide whether the eventual link would produce
// the same binary: if the action ID for main.a's inputs matches and then
// the action ID for the link step matches when assuming the given main.a
// content ID, then the binary as a whole is up-to-date and need not be rebuilt.
//
// This is all a bit complex and may be simplified once we can rely on the
// main cache, but at least at the start we will be using the content-based
// staleness determination without a cache beyond the usual installed
// package and binary locations.

const buildIDSeparator = "/"

// actionID returns the action ID half of a build ID.
func actionID(buildID string) string {
	i := strings.Index(buildID, buildIDSeparator)
	if i < 0 {
		return buildID
	}
	return buildID[:i]
}

// contentID returns the content ID half of a build ID.
func contentID(buildID string) string {
	return buildID[strings.LastIndex(buildID, buildIDSeparator)+1:]
}

// Archive stamps
//
// A package archive this toolchain compiles carries contentID/contentID, not
// actionID/contentID. The action ID names the inputs of one compile. Two
// compiles with different inputs and the same output, a -gcflags that
// changed nothing for one, then produce one archive, byte for byte. The
// build cache stores the bytes under each action ID, and a store that
// addresses its objects by content keeps one copy. An installed archive is
// the exception: useCache reads its action ID from the file to decide that
// the install is up to date, so an install writes the full build ID back.
// A build ID the go command holds in memory is always actionID/contentID.

// archiveStampScheme names the stamp archiveStamp writes. A compile's action
// ID includes it. Change it when archiveStamp changes.
const archiveStampScheme = "content/content"

// archiveStamp is the stamp a package archive carries for build ID buildID.
func archiveStamp(buildID string) string {
	content := contentID(buildID)
	return content + buildIDSeparator + content
}

// archiveBuildID is the build ID of an archive whose stamp is stamp, when
// actionID is the action that produced it. It takes a content stamp and the
// full build ID an installed archive carries.
func archiveBuildID(actionID, stamp string) string {
	return actionID + buildIDSeparator + contentID(stamp)
}

// restampArchive writes buildID into the archive at file, which carries a
// content stamp. An installed archive is the one place a file stamp must
// name its action.
func restampArchive(file, buildID string) error {
	stamp, err := buildid.ReadFile(file)
	if err != nil {
		return err
	}
	if stamp != archiveStamp(buildID) {
		// Either the file names its action already, or a -buildid flag chose
		// the stamp, and then no hit reads it.
		return nil
	}
	r, err := os.Open(file)
	if err != nil {
		return err
	}
	matches, _, err := buildid.FindAndHash(r, stamp, 0)
	r.Close()
	if err != nil {
		return err
	}
	w, err := os.OpenFile(file, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	if err := buildid.Rewrite(w, matches, buildID); err != nil {
		w.Close()
		return err
	}
	return w.Close()
}

// Export IDs
//
// A compile reads nothing of an imported package but its export data: the
// __.PKGDEF entry of the archive, which holds the package's types, the bodies
// of its inlinable functions and the escape facts of its functions. The
// object code in the rest of the archive is read only by the linker. So the
// action ID of a compile hashes each import's export ID, a hash of that entry
// with the import's own build ID left out, and not the import's content ID. A
// change to a function body the export data does not carry changes the
// content ID of that one package and leaves every importer's compile a hit;
// links, which hash content IDs, still see it.

// exportKey is the cache key of the export ID of the compile with action ID id.
func exportKey(id cache.ActionID) cache.ActionID {
	return cache.Subkey(id, "export")
}

// importID returns the ID that a compile of a package importing dep's package
// hashes for it: dep's export ID for a gc compile, its content ID otherwise.
func (builder *Builder) importID(dep *Action) string {
	if dep.Mode == "build-install" {
		// installAction put itself in the build action's place; the compile is
		// its first dependency.
		dep = dep.Deps[0]
	}
	if dep.Mode != "build" || cfg.BuildToolchainName != "gc" {
		return contentID(dep.buildID)
	}
	if dep.exportID != "" {
		return dep.exportID
	}
	if builder.IsCmdList || cfg.BuildN || !dep.needBuild && !builder.NeedExport {
		// The import was looked up and not compiled. Its build ID holds its
		// action ID, so this compile's key misses exactly when the import's does.
		return contentID(dep.buildID)
	}
	base.Fatalf("go: internal error: compile of %s finished with no export ID", dep.Package.ImportPath)
	panic("unreachable")
}

// loadExportID reads the export ID stored with the compile act is about to
// reuse. A compile without one is not reused: its importers could not be keyed.
func loadExportID(act *Action) bool {
	if act.Mode != "build" || cfg.BuildToolchainName != "gc" {
		return true
	}
	stored, _, err := cache.GetBytes(act.cache(), exportKey(act.actionID))
	if err != nil {
		return false
	}
	act.exportID = string(stored)
	return true
}

// exportID returns the export ID of the archive file, whose own build ID is
// buildID.
func exportID(file, buildID string) (string, error) {
	archive, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer archive.Close()
	pkgdef, err := exportData(archive)
	if err != nil {
		return "", fmt.Errorf("%s: %v", file, err)
	}
	_, hash, err := buildid.FindAndHash(pkgdef, buildID, 0)
	if err != nil {
		return "", fmt.Errorf("%s: %v", file, err)
	}
	return buildid.HashToString(hash), nil
}

// exportData returns the __.PKGDEF entry of archive, which the compiler
// writes first.
func exportData(archive *os.File) (*io.SectionReader, error) {
	const magic = "!<arch>\n"
	const headerSize = 60
	var head [len(magic) + headerSize]byte
	if _, err := io.ReadFull(archive, head[:]); err != nil {
		return nil, err
	}
	if string(head[:len(magic)]) != magic {
		return nil, fmt.Errorf("not an archive")
	}
	header := head[len(magic):]
	if name := strings.TrimRight(string(header[:16]), " "); name != "__.PKGDEF" {
		return nil, fmt.Errorf("first archive entry is %q, not __.PKGDEF", name)
	}
	size, err := strconv.ParseInt(strings.TrimRight(string(header[48:58]), " "), 10, 64)
	if err != nil {
		return nil, fmt.Errorf("__.PKGDEF size: %v", err)
	}
	return io.NewSectionReader(archive, int64(len(head)), size), nil
}

// toolID returns the unique ID to use for the current copy of the
// named tool (asm, compile, cover, link).
//
// It is important that if the tool changes (for example a compiler bug is fixed
// and the compiler reinstalled), toolID returns a different string, so that old
// package archives look stale and are rebuilt (with the fixed compiler).
// This suggests using a content hash of the tool binary, as stored in the build ID.
//
// We ask the tool binary to tell us its own build ID using the "-V=full" flag
// supported by all tools, rather than opening the binary ourselves. Then we
// know we're getting the build ID of the compiler that will actually run
// during the build. (How does the compiler binary know its own content hash?
// We store it there using updateBuildID after the standard link step.)
//
// A final twist is that we'd prefer to have reproducible builds for release toolchains.
// It should be possible to cross-compile for Windows from either Linux or Mac
// or Windows itself and produce the same binaries, bit for bit. If the tool ID,
// which influences the action ID half of the build ID, is based on the content ID,
// then the Linux compiler binary and Mac compiler binary will have different tool IDs
// and therefore produce executables with different action IDs.
// To avoid this problem, for releases we use the release version string instead
// of the compiler binary's content hash. This assumes that all compilers built
// on all different systems are semantically equivalent, which is of course only true
// modulo bugs. (Producing the exact same executables also requires that the different
// build setups agree on details like $GOROOT and file name paths, but at least the
// tool IDs do not make it impossible.)
func (b *Builder) toolID(name string) string {
	return b.toolIDCache.Do(name, func() string {
		path := base.ToolCmd(name)
		desc := "go tool " + name

		// Special case: -{vet,fix}tool overrides usual cmd/{vet,fix}
		// for testing or supplying an alternative analysis tool.
		// (We use only "vet" terminology in the action graph.)
		if name == "vet" {
			path = VetTool
			desc = strings.Join(VetTool, " ")
		}

		var id string
		if linkedHere(name, path) && objabi.FullVersionCarriesBuildID() {
			// The tool is this binary, so its -V=full line is known here. A
			// run of it starts the whole toolchain binary for that one line.
			id = toolIDFromField("buildID=" + objabi.ToolBuildID(name))
		} else {
			cmdline := str.StringList(path, "-V=full")
			cmd := exec.Command(cmdline[0], cmdline[1:]...)
			var stdout, stderr strings.Builder
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			if err := cmd.Run(); err != nil {
				if stderr.Len() > 0 {
					os.Stderr.WriteString(stderr.String())
				}
				base.Fatalf("go: error obtaining buildID for %s: %v", desc, err)
			}

			line := stdout.String()
			var ok bool
			id, ok = parseToolID(name, name == "vet", line)
			if !ok {
				base.Fatalf("go: parsing buildID from %s -V=full: unexpected output:\n\t%s", desc, line)
			}
		}
		// A binary that stands in for a tool, such as cmd/compile's test
		// binary, carries no stamped build ID and prints an empty one. An
		// empty tool ID is one every such binary shares, and a build cache
		// then serves objects across incompatible compilers. Hash the file.
		if id == "" {
			id = b.fileHash(path[0])
			if id == "" {
				base.Fatalf("go: %s prints no build ID and cannot be hashed", desc)
			}
		}
		// vet and fix are one binary here, so their content IDs agree and a
		// fix run would read vet's cached output. The tool's name tells them
		// apart, and it is a name rather than a path so the key travels.
		if name == "vet" {
			id = toolWord(path) + " " + id
		}
		return id
	})
}

// linkedHere reports whether path starts the tool called name inside this
// executable, as "<self> tool <name>", and the file at that path is still
// this process's own image.
func linkedHere(name string, path []string) bool {
	return base.Linked(name) && slices.Equal(path, base.ToolCmd(name)) && base.SelfUnchanged()
}

// toolWord answers the name a tool command line runs: the word after "tool"
// for a linked tool, else the program's base name without its suffix.
func toolWord(cmdline []string) string {
	if len(cmdline) >= 3 && cmdline[len(cmdline)-2] == "tool" {
		return cmdline[len(cmdline)-1]
	}
	return strings.TrimSuffix(filepath.Base(cmdline[len(cmdline)-1]), cfg.ToolExeSuffix())
}

// parseToolID computes the tool ID from one line of "-V=full" output printed
// by the named tool, reporting ok=false if the line is malformed.
//
// Tool binaries on the development branch print a trailing "buildID=" field
// carrying the binary's own build ID, and so does every build of the
// Cosmopolitan fork, which stamps the same release-style version
// (go1.26.4cosmo) into every build (see objabi's versionFlag). Whenever that
// field is present, the tool ID is the content ID part of the field. A tool
// the go command linked prints the ID of its source there (see
// toolSourceID), so the ID describes what the tool is, not what version it
// claims to be: two toolchains with different compiler source must never
// share tool IDs, or build caches (GOCACHE and any shared tier under it)
// will serve stale, ABI-incompatible objects across them. The source is the
// same in each of make.bash's bootstrap stages, so the stages agree;
// GOEXPERIMENT variation stays visible because experiments are hashed into
// action IDs separately (see buildActionID and linkActionID) and baked-in
// experiments change the source files the tool is built from.
//
// For plain releases the tool ID is the whole line (version and any
// X:experiment suffix), which keeps official release builds reproducible
// across build hosts.
func parseToolID(name string, isVetTool bool, line string) (id string, ok bool) {
	f := strings.Fields(line)
	if len(f) < 3 || f[0] != name && !isVetTool || f[1] != "version" || strings.Contains(f[2], "devel") && !strings.HasPrefix(f[len(f)-1], "buildID=") {
		return "", false
	}
	if strings.HasPrefix(f[len(f)-1], "buildID=") {
		return toolIDFromField(f[len(f)-1]), true
	}
	// For a release, the output is like: "compile version go1.9.1 X:framepointer".
	// Use the whole line.
	return strings.TrimSpace(line), true
}

// toolIDFromField answers the tool ID for the "buildID=<id>" field of a
// -V=full line. An unstamped tool prints an empty ID, which is reported as
// empty, never as the constant "buildID=": toolID hashes the file for it.
// Otherwise it is the content ID part of the field. An ID with no separator
// keeps the "buildID=" prefix, and the tool IDs already in caches carry it.
func toolIDFromField(field string) string {
	if field == "buildID=" {
		return ""
	}
	return contentID(field)
}

// gccToolID returns the unique ID to use for a tool that is invoked
// by the GCC driver. This is used particularly for gccgo, but this can also
// be used for gcc, g++, gfortran, etc.; those tools all use the GCC
// driver under different names. The approach used here should also
// work for sufficiently new versions of clang. Unlike toolID, the
// name argument is the program to run. The language argument is the
// type of input file as passed to the GCC driver's -x option.
//
// For these tools we have no -V=full option to dump the build ID,
// but we can run the tool with -v -### to reliably get the compiler proper
// and hash that.
//
// In order to get reproducible builds for released compilers, we
// detect a released compiler by the absence of "experimental" in the
// --version output, and in that case we just use the version string.
//
// gccToolID also returns the underlying executable for the compiler.
// The caller assumes that stat of the exe can be used, combined with the id,
// to detect changes in the underlying compiler. The returned exe can be empty,
// which means to rely only on the id.
func (b *Builder) gccToolID(name, language string) (id, exe string, err error) {
	//TODO: Use par.Cache instead of a mutex and a map. See Builder.toolID.
	key := name + "." + language
	b.id.Lock()
	id = b.gccToolIDCache[key]
	exe = b.gccToolIDCache[key+".exe"]
	b.id.Unlock()

	if id != "" {
		return id, exe, nil
	}

	// Invoke the driver with -### to see the subcommands and the
	// version strings. Use -x to set the language. Pretend to
	// compile an empty file on standard input.
	cmdline := str.StringList(name, "-###", "-x", language, "-c", "-")
	cmd := exec.Command(cmdline[0], cmdline[1:]...)
	// Force untranslated output so that we see the string "version".
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", "", fmt.Errorf("%s: %v; output: %q", name, err, out)
	}

	version := ""
	lines := strings.Split(string(out), "\n")
	for _, line := range lines {
		fields := strings.Fields(line)
		for i, field := range fields {
			if strings.HasSuffix(field, ":") {
				// Avoid parsing fields of lines like "Configured with: …", which may
				// contain arbitrary substrings.
				break
			}
			if field == "version" && i < len(fields)-1 {
				// Check that the next field is plausibly a version number.
				// We require only that it begins with an ASCII digit,
				// since we don't know what version numbering schemes a given
				// C compiler may use. (Clang and GCC mostly seem to follow the scheme X.Y.Z,
				// but in https://go.dev/issue/64619 we saw "8.3 [DragonFly]", and who knows
				// what other C compilers like "zig cc" might report?)
				next := fields[i+1]
				if len(next) > 0 && next[0] >= '0' && next[0] <= '9' {
					version = line
					break
				}
			}
		}
		if version != "" {
			break
		}
	}
	if version == "" {
		return "", "", fmt.Errorf("%s: can not find version number in %q", name, out)
	}

	if !strings.Contains(version, "experimental") {
		// This is a release. Use this line as the tool ID.
		id = version
	} else {
		// This is a development version. The first line with
		// a leading space is the compiler proper.
		compiler := ""
		for _, line := range lines {
			if strings.HasPrefix(line, " ") && !strings.HasPrefix(line, " (in-process)") {
				compiler = line
				break
			}
		}
		if compiler == "" {
			return "", "", fmt.Errorf("%s: can not find compilation command in %q", name, out)
		}

		fields, _ := quoted.Split(compiler)
		if len(fields) == 0 {
			return "", "", fmt.Errorf("%s: compilation command confusion %q", name, out)
		}
		exe = fields[0]
		if !strings.ContainsAny(exe, `/\`) {
			if lp, err := pathcache.LookPath(exe); err == nil {
				exe = lp
			}
		}
		id, err = buildid.ReadFile(exe)
		if err != nil {
			return "", "", err
		}

		// If we can't find a build ID, use a hash.
		if id == "" {
			id = b.fileHash(exe)
		}
	}

	b.id.Lock()
	b.gccToolIDCache[key] = id
	b.gccToolIDCache[key+".exe"] = exe
	b.id.Unlock()

	return id, exe, nil
}

// Check if assembler used by gccgo is GNU as.
func assemblerIsGas() bool {
	cmd := exec.Command(BuildToolchain.compiler(), "-print-prog-name=as")
	assembler, err := cmd.Output()
	if err == nil {
		cmd := exec.Command(strings.TrimSpace(string(assembler)), "--version")
		out, err := cmd.Output()
		return err == nil && strings.Contains(string(out), "GNU")
	} else {
		return false
	}
}

// gccgoBuildIDFile creates an assembler file that records the
// action's build ID in an SHF_EXCLUDE section for ELF files or
// in a CSECT in XCOFF files.
func (b *Builder) gccgoBuildIDFile(a *Action) (string, error) {
	sfile := a.Objdir + "_buildid.s"

	var buf bytes.Buffer
	if cfg.Goos == "aix" {
		fmt.Fprintf(&buf, "\t.csect .go.buildid[XO]\n")
	} else if (cfg.Goos != "solaris" && cfg.Goos != "illumos") || assemblerIsGas() {
		fmt.Fprintf(&buf, "\t"+`.section .go.buildid,"e"`+"\n")
	} else if cfg.Goarch == "sparc" || cfg.Goarch == "sparc64" {
		fmt.Fprintf(&buf, "\t"+`.section ".go.buildid",#exclude`+"\n")
	} else { // cfg.Goarch == "386" || cfg.Goarch == "amd64"
		fmt.Fprintf(&buf, "\t"+`.section .go.buildid,#exclude`+"\n")
	}
	fmt.Fprintf(&buf, "\t.byte ")
	for i := 0; i < len(a.buildID); i++ {
		if i > 0 {
			if i%8 == 0 {
				fmt.Fprintf(&buf, "\n\t.byte ")
			} else {
				fmt.Fprintf(&buf, ",")
			}
		}
		fmt.Fprintf(&buf, "%#02x", a.buildID[i])
	}
	fmt.Fprintf(&buf, "\n")
	if cfg.Goos != "solaris" && cfg.Goos != "illumos" && cfg.Goos != "aix" {
		secType := "@progbits"
		if cfg.Goarch == "arm" {
			secType = "%progbits"
		}
		fmt.Fprintf(&buf, "\t"+`.section .note.GNU-stack,"",%s`+"\n", secType)
		fmt.Fprintf(&buf, "\t"+`.section .note.GNU-split-stack,"",%s`+"\n", secType)
	}

	if err := b.Shell(a).writeFile(sfile, buf.Bytes()); err != nil {
		return "", err
	}

	return sfile, nil
}

// buildID returns the build ID found in the given file.
// If no build ID is found, buildID returns the content hash of the file.
func (b *Builder) buildID(file string) string {
	b.id.Lock()
	id := b.buildIDCache[file]
	b.id.Unlock()

	if id != "" {
		return id
	}

	id, err := buildid.ReadFile(file)
	if err != nil {
		id = b.fileHash(file)
	}

	b.id.Lock()
	b.buildIDCache[file] = id
	b.id.Unlock()

	return id
}

// fileHash returns the content hash of the named file.
func (b *Builder) fileHash(file string) string {
	sum, err := cache.FileHash(fsys.Actual(file))
	if err != nil {
		return ""
	}
	return buildid.HashToString(sum)
}

var (
	counterCacheHit  = counter.New("go/buildcache/hit")
	counterCacheMiss = counter.New("go/buildcache/miss")

	stdlibRecompiled        = counter.New("go/buildcache/stdlib-recompiled")
	stdlibRecompiledIncOnce = sync.OnceFunc(stdlibRecompiled.Inc)
)

// testRunActions returns the run actions of the tests a link action's binary
// holds, if running them is all the binary is needed for. Each run reaches
// the link through a test barrier of its own.
func testRunActions(a *Action) []*Action {
	var runs []*Action
	for _, barrier := range a.triggers {
		if barrier.Mode != "test barrier" {
			return nil
		}
		var runAction *Action
		for _, t := range barrier.triggers {
			if t.Mode == "test run" {
				if runAction != nil {
					return nil
				}
				runAction = t
			}
		}
		if runAction == nil || runAction.TryCache == nil {
			return nil
		}
		runs = append(runs, runAction)
	}
	return runs
}

// testResultsCached reports whether every test a link action's binary holds
// has a cached result, which makes the link unnecessary. Each run is asked
// even after one misses: asking is what records the key a run's result is
// saved under, and a run never asked here is found by no later build.
func testResultsCached(b *Builder, a *Action) bool {
	runs := testRunActions(a)
	if len(runs) == 0 {
		return false
	}
	cached := true
	for _, ra := range runs {
		if !ra.TryCache(b, ra, a) {
			cached = false
		}
	}
	return cached
}

// useCache tries to satisfy the action a, which has action ID actionHash,
// by using a cached result from an earlier build.
// If useCache decides that the cache can be used, it sets a.buildID
// and a.built for use by parent actions and then returns true.
// Otherwise it sets a.buildID to a temporary build ID for use in the build
// and returns false. When useCache returns false the expectation is that
// the caller will build the target and then call updateBuildID to finish the
// build ID computation.
// When useCache returns false, it may have initiated buffering of output
// during a's work. The caller should defer b.flushOutput(a), to make sure
// that flushOutput is eventually called regardless of whether the action
// succeeds. The flushOutput call must happen after updateBuildID.
func (b *Builder) useCache(a *Action, actionHash cache.ActionID, target string, printOutput bool) (ok bool) {
	// This is the decision the rest of the build hangs off: a hit here means
	// no compile happens at all, and in a trace that would otherwise read as
	// an action that did nothing for no reason.
	if a.lane().Enabled() {
		start := time.Now()
		defer func() {
			outcome := "miss"
			if ok {
				outcome = "hit"
			}
			a.traceStep("cache lookup", start, map[string]any{
				"outcome":       outcome,
				"lookup_target": target,
			})
		}()
	}

	// The second half of the build ID here is a placeholder for the content hash.
	// It's important that the overall buildID be unlikely verging on impossible
	// to appear in the output by chance, but that should be taken care of by
	// the actionID half; if it also appeared in the input that would be like an
	// engineered 120-bit partial SHA256 collision.
	a.actionID = actionHash
	actionID := buildid.HashToString(actionHash)
	if a.json != nil {
		a.json.ActionID = actionID
	}
	contentID := actionID // temporary placeholder, likely unique
	a.buildID = actionID + buildIDSeparator + contentID

	// Executable binaries also record the main build ID in the middle.
	// See "Build IDs" comment above.
	if a.Mode == "link" {
		mainpkg := a.Deps[0]
		a.buildID = actionID + buildIDSeparator + mainpkg.buildID + buildIDSeparator + contentID
	}

	defer func() {
		// Increment counters for cache hits and misses based on the return value
		// of this function.
		if ok {
			counterCacheHit.Inc()
		} else {
			if a.Package != nil && a.Package.Standard {
				stdlibRecompiledIncOnce()
			}
			counterCacheMiss.Inc()
		}
	}()

	c := a.cache()

	if target != "" {
		buildID, _ := buildid.ReadFile(target)
		if strings.HasPrefix(buildID, actionID+buildIDSeparator) && loadExportID(a) {
			a.buildID = buildID
			if a.json != nil {
				a.json.BuildID = a.buildID
			}
			a.built = target
			// Poison a.Target to catch uses later in the build.
			a.Target = "DO NOT USE - " + a.Mode
			return true
		}
		// Special case for building a main package: if the only thing we
		// want the package for is to link a binary, and the binary is
		// already up-to-date, then to avoid a rebuild, report the package
		// as up-to-date as well. See "Build IDs" comment above.
		// TODO(rsc): Rewrite this code to use a TryCache func on the link action.
		if !b.NeedExport && a.Mode == "build" && len(a.triggers) == 1 && a.triggers[0].Mode == "link" {
			if id := strings.Split(buildID, buildIDSeparator); len(id) == 4 && id[1] == actionID {
				// Temporarily assume a.buildID is the package build ID
				// stored in the installed binary, and see if that makes
				// the upcoming link action ID a match. If so, report that
				// we built the package, safe in the knowledge that the
				// link step will not ask us for the actual package file.
				// Note that (*Builder).LinkAction arranged that all of
				// a.triggers[0]'s dependencies other than a are also
				// dependencies of a, so that we can be sure that,
				// other than a.buildID, b.linkActionID is only accessing
				// build IDs of completed actions.
				oldBuildID := a.buildID
				a.buildID = id[1] + buildIDSeparator + id[2]
				linkID := buildid.HashToString(b.linkActionID(a.triggers[0]))
				if id[0] == linkID {
					// Best effort attempt to display output from the compile and link steps.
					// If it doesn't work, it doesn't work: reusing the cached binary is more
					// important than reprinting diagnostic information.
					if printOutput {
						showStdout(b, c, a, compileOutputKey)      // compile output
						showStdout(b, c, a, linkOutputKey) // link output
					}

					// Poison a.Target to catch uses later in the build.
					a.Target = "DO NOT USE - main build pseudo-cache Target"
					a.built = "DO NOT USE - main build pseudo-cache built"
					if a.json != nil {
						a.json.BuildID = a.buildID
					}
					return true
				}
				// Otherwise restore old build ID for main build.
				a.buildID = oldBuildID
			}
		}
	}

	// TODO(matloob): If we end up caching all executables, the test executable will
	// already be cached so building it won't do any work. But for now we won't
	// cache all executables and instead only want to cache some:
	// we only cache executables produced for 'go run' (and soon, for 'go tool').
	//
	// Special case for linking a test binary: if the only thing we
	// want the binary for is to run its tests, and every test result is cached,
	// then to avoid the link step, report the link as up-to-date.
	// We avoid the nested build ID problem in the previous special case
	// by recording the test results in the cache under the action ID half.
	if testResultsCached(b, a) {
		// Best effort attempt to display output from the compile and link steps.
		// If it doesn't work, it doesn't work: reusing the test result is more
		// important than reprinting diagnostic information.
		if printOutput {
			showStdout(b, c, a.Deps[0], compileOutputKey)      // compile output
			showStdout(b, c, a.Deps[0], linkOutputKey) // link output
		}

		// Poison a.Target to catch uses later in the build.
		a.Target = "DO NOT USE -  pseudo-cache Target"
		a.built = "DO NOT USE - pseudo-cache built"
		return true
	}

	// A compile hit through its lazy record reads no archive.
	if b.lazyEnabled(a) && cache.Retrievable(c, a.actionID) {
		if record, ok := readLazy(a, c); ok {
			if printOutput {
				if err := showStdout(b, c, a, compileOutputKey); err != nil {
					a.output = []byte{}
					return false
				}
			}
			b.adoptLazy(a, c, record)
			a.Target = "DO NOT USE - using cache"
			if a.json != nil {
				a.json.BuildID = a.buildID
			}
			if p := a.Package; p != nil && target != "" {
				p.Stale = true
				p.StaleReason = "not installed but available in build cache"
			}
			return true
		}
	}

	// Check to see if the action output is cached.
	if file, entry, err := cache.GetFile(c, actionHash); err == nil {
		if a.Mode == "preprocess PGO profile" {
			// Preprocessed PGO profiles don't embed a build ID, so
			// skip the build ID lookup.
			// TODO(prattmic): better would be to add a build ID to the format.
			a.built = file
			a.Target = "DO NOT USE - using cache"
			return true
		}
		if buildID, err := buildid.ReadFile(file); err == nil && loadExportID(a) {
			if printOutput {
				switch a.Mode {
				case "link":
					// A hit without its output entry is a miss, as for a compile.
					// Otherwise the link output, -dumpdep for example, is gone.
					if err := showStdout(b, c, a, linkOutputKey); err != nil {
						a.output = []byte{}
						return false
					}
				default:
					// updateBuildID stores this entry for every build it
					// finishes, empty or not, so one that will not come back is
					// one the cache lost. Reusing the object without it hands
					// back a compile whose diagnostics are gone, which reads as
					// a package that had none. Take the miss and compile, and
					// open the buffer the miss at the end of this func opens:
					// the action writes into it and cacheOutput demands it.
					if err := showStdout(b, c, a, compileOutputKey); err != nil { // compile output
						a.output = []byte{}
						return false
					}
				}
			}
			a.built = file
			a.Target = "DO NOT USE - using cache"
			if a.Mode == "build" {
				// The file carries a content stamp. See "Archive stamps" above.
				buildID = archiveBuildID(actionID, buildID)
			}
			a.buildID = buildID
			if b.lazyEnabled(a) {
				// The lazy record is missing, or the hit above would have used it. The next build then reads no archive.
				storeLazy(c, a, entry.OutputID, entry.Size)
			}
			if a.json != nil {
				a.json.BuildID = a.buildID
			}
			if p := a.Package; p != nil && target != "" {
				p.Stale = true
				// Clearer than explaining that something else is stale.
				p.StaleReason = "not installed but available in build cache"
			}
			return true
		}
	}

	// If we've reached this point, we can't use the cache for the action.
	if p := a.Package; p != nil && !p.Stale {
		p.Stale = true
		p.StaleReason = "build ID mismatch"
		if b.IsCmdList {
			// Since we may end up printing StaleReason, include more detail.
			for _, p1 := range p.Internal.Imports {
				if p1.Stale && p1.StaleReason != "" {
					if strings.HasPrefix(p1.StaleReason, "stale dependency: ") {
						p.StaleReason = p1.StaleReason
						break
					}
					if strings.HasPrefix(p.StaleReason, "build ID mismatch") {
						p.StaleReason = "stale dependency: " + p1.ImportPath
					}
				}
			}
		}
	}

	// Begin saving output for later writing to cache.
	a.output = []byte{}
	return false
}

// The cache keeps a compile's or a link's output under these subkeys, as the
// tool wrote it. An entry under an older subkey holds formatted output, so it
// is never read.
const (
	compileOutputKey = "tool-output"
	linkOutputKey    = "link-tool-output"
)

// actionDir is the directory a's tool output names its files against.
func actionDir(a *Action) string {
	if a.Package == nil {
		return ""
	}
	return a.Package.Dir
}

func showStdout(b *Builder, c cache.Cache, a *Action, key string) error {
	actionID := a.actionID

	stdout, stdoutEntry, err := cache.GetBytes(c, cache.Subkey(actionID, key))
	if err != nil {
		return err
	}

	if len(stdout) > 0 {
		sh := b.Shell(a)
		if cfg.BuildX || cfg.BuildN {
			sh.ShowCmd("", "%s  # internal", joinUnambiguously(str.StringList("cat", c.OutputFile(stdoutEntry.OutputID))))
		}
		if !cfg.BuildN {
			sh.Printf("%s", formatToolOutput(restoreSourceDir(string(stdout), a.Package), actionDir(a)))
		}
	}
	return nil
}

// flushOutput flushes the output being queued in a.
func (b *Builder) flushOutput(a *Action) {
	if len(a.output) > 0 {
		b.Shell(a).Printf("%s", formatToolOutput(restoreSourceDir(string(a.output), a.Package), actionDir(a)))
	}
	a.output = nil
}

// updateBuildID updates the build ID in the target written by action a.
// It requires that useCache was called for action a and returned false,
// and that the build was then carried out and given the temporary
// a.buildID to record as the build ID in the resulting package or binary.
// updateBuildID computes the final content ID and updates the build IDs
// in the binary.
//
// Keep in sync with src/cmd/buildid/buildid.go
func (b *Builder) updateBuildID(a *Action, target string) error {
	sh := b.Shell(a)

	if cfg.BuildX || cfg.BuildN {
		sh.ShowCmd("", "%s # internal", joinUnambiguously(str.StringList("go", "tool", "buildid", "-w", target)))
		if cfg.BuildN {
			return nil
		}
	}

	c := a.cache()

	// Cache output from compile/link, even if we don't do the rest.
	switch a.Mode {
	case "build":
		cache.PutBytes(c, cache.Subkey(a.actionID, compileOutputKey), a.output)
	case "link":
		// An up-to-date installed binary knows only the main package's action ID,
		// so the output goes there too. A link hit reads its own entry.
		for _, a1 := range a.Deps {
			if p1 := a1.Package; p1 != nil && p1.Name == "main" {
				cache.PutBytes(c, cache.Subkey(a1.actionID, linkOutputKey), a.output)
				break
			}
		}
		cache.PutBytes(c, cache.Subkey(a.actionID, linkOutputKey), a.output)
	}

	// Find occurrences of old ID and compute new content-based ID.
	r, err := os.Open(target)
	if err != nil {
		return err
	}
	matches, hash, err := buildid.FindAndHash(r, a.buildID, 0)
	r.Close()
	if err != nil {
		return err
	}
	newID := a.buildID[:strings.LastIndex(a.buildID, buildIDSeparator)] + buildIDSeparator + buildid.HashToString(hash)
	if len(newID) != len(a.buildID) {
		return fmt.Errorf("internal error: build ID length mismatch %q vs %q", a.buildID, newID)
	}
	// The archive on disk gets the content stamp. The action knows its own
	// action ID, and the file stamp is where the action half differs from one
	// archive to the next. See archiveStamp.
	fileID := newID
	if a.Mode == "build" && cfg.BuildToolchainName == "gc" {
		if a.exportID, err = exportID(target, a.buildID); err != nil {
			return err
		}
		cache.PutBytes(c, exportKey(a.actionID), []byte(a.exportID))
		fileID = archiveStamp(newID)
	}

	// Replace with new content-based ID.
	a.buildID = newID
	if a.json != nil {
		a.json.BuildID = a.buildID
	}
	if len(matches) == 0 {
		// Assume the user specified -buildid= to override what we were going to choose.
		// A package carrying no build ID cannot be validated on a hit, so
		// only a linked binary is still cached.
		if a.Mode == "link" {
			return b.cacheOutput(a, target)
		}
		return nil
	}

	// Replace the build id in the file with the content-based ID.
	w, err := os.OpenFile(target, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	err = buildid.Rewrite(w, matches, fileID)
	if err != nil {
		w.Close()
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}

	// Cache package builds and linked binaries alike. A link is the longest
	// action in a build of this toolchain's own binaries, and useCache reads
	// a stored one back through the same lookup as a package.
	if a.Mode == "build" || a.Mode == "link" {
		return b.cacheOutput(a, target)
	}
	return nil
}

// cacheOutput stores the file a build or link action wrote under the
// action's ID.
func (b *Builder) cacheOutput(a *Action, target string) error {
	c := a.cache()
	r, err := os.Open(target)
	if err != nil {
		return nil
	}
	if a.output == nil {
		panic("internal error: a.output not set")
	}
	outputID, size, err := c.Put(a.actionID, r)
	r.Close()
	if err == nil && a.Mode == "build" && cfg.BuildToolchainName == "gc" {
		storeLazy(c, a, outputID, size)
	}
	if err == nil && cfg.BuildX {
		b.Shell(a).ShowCmd("", "%s # internal", joinUnambiguously(str.StringList("cp", target, c.OutputFile(outputID))))
	}
	if b.NeedExport {
		if err != nil {
			return err
		}
		a.Package.Export = c.OutputFile(outputID)
		a.Package.BuildID = a.buildID
	}
	return nil
}

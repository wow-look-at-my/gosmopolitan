# The go.mod line that upstream go refuses

A module that needs this fork says so in its `go.mod`:

```
godebug requires-go-toolchain=1
```

Upstream go checks each `godebug` key of the main module against the settings it knows. It does not know this one, so every upstream go command stops before it reads a package:

```
go: error loading go.mod:
go.mod:5: unknown godebug "requires-go-toolchain"
```

This fork accepts the key (`modload.ForkGodebug`, in `cmd/go/internal/modload/init.go`). The line is a mark and not a setting:

- Its only value is `1`. Any other value fails the load.
- No binary carries it in its default `GODEBUG` (`cmd/go/internal/load/godebug.go`).
- A `//go:debug` comment cannot set it.
- Only the main module's line is read, as for every `godebug` line. A dependency's line changes nothing.

go-toolchain writes the line into each module it builds. `cmd/go/testdata/script/godebug_fork_only.txt` holds the behavior down.

#!/usr/bin/env bash
# toolid-hosts.sh -- a go command built for another host prints the tool IDs of this host's, and compiles the same archives.
set -euo pipefail

root=$PWD
export PATH="$root/bin:$root/misc/cosmo:$PATH"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# One architecture is enough: the ID reads no file that names an architecture either.
GOOS=cosmo GOARCH=amd64 GOCOSMOFAT=0 go build -trimpath -o "$work/go.com" cmd/go/main

for tool in compile link asm; do
	here=$(go tool "$tool" -V=full)
	there=$(/bin/sh "$work/go.com" tool "$tool" -V=full)
	echo "$tool: $here"
	if [ "$here" != "$there" ]; then
		echo "the $tool ID follows the host the go command is built for" >&2
		echo "  this host:   $here" >&2
		echo "  cosmo/amd64: $there" >&2
		echo "GODEBUG=gocachehash=1 on each build prints the lines each ID reads, under HASH[tool cmd/$tool]" >&2
		exit 1
	fi
done

# One ID for go commands is safe only when both compile the same archive. Neither go command is
# built for this target. Each has its own cache and no shared store, so neither reads what the
# other wrote.
archives() {
	env -u CI -u GO_BUILDCACHE_CONFIG -u GO_BUILDCACHE_BROKER GOROOT="$root" GOFLAGS= GOCACHE="$work/cache-$1" GOOS=windows GOARCH=amd64 \
		"${@:2}" list -export -deps -f '{{.ImportPath}} {{.BuildID}}' text/template regexp testing
}
archives here go >"$work/here.txt"
archives there /bin/sh "$work/go.com" >"$work/there.txt"
if ! diff "$work/here.txt" "$work/there.txt" >"$work/archives.diff"; then
	echo "the two go commands report one compiler ID and compile different archives for windows/amd64" >&2
	cat "$work/archives.diff" >&2
	exit 1
fi
echo "archives: $(wc -l <"$work/here.txt") packages are the same from each go command"

#!/usr/bin/env bash
# toolid-hosts.sh -- a go command built for another host prints the tool IDs of this.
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

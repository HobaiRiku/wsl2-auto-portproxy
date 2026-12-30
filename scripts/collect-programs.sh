#!/bin/sh
# Copies the programs that GoReleaser built to <output>/<arch>/wslpp.exe.
# Usage: scripts/collect-programs.sh <output>   (run in the repository root)
set -eu

output=$1
mkdir "$output"

for arch in amd64 arm64; do
	# GoReleaser adds the instruction set level: wslpp_windows_amd64_v1.
	set -- dist/wslpp_windows_"$arch"*/wslpp.exe
	[ $# -eq 1 ] && [ -f "$1" ] || { echo "expected one $arch program in dist, found: $*" >&2; exit 1; }
	mkdir "$output/$arch"
	cp "$1" "$output/$arch/wslpp.exe"
done

#!/bin/sh
# Writes resource_windows_<arch>.syso, which go build puts into wslpp.exe: the
# version information shown in the Details tab of its file properties.
# Usage: scripts/versioninfo.sh <version>   (run in the repository root)
set -eu

TOOL=github.com/josephspurrier/goversioninfo/cmd/goversioninfo@v1.7.0

# make passes v2.0.1 and GoReleaser 2.0.1; both must give the same strings.
version=${1#v}

# The numeric fields hold 1.2.3 only. A build without a tag gets 0.0.0.
numbers=$(printf '%s\n' "$version" | sed -n 's/^\([0-9][0-9]*\)\.\([0-9][0-9]*\)\.\([0-9][0-9]*\)\([-+].*\)\{0,1\}$/\1 \2 \3/p')
# shellcheck disable=SC2086 # split into three arguments
set -- ${numbers:-0 0 0}

for arch in amd64 arm64; do
	arm=false
	[ "$arch" = arm64 ] && arm=true
	# The tool runs here, whatever platform is being built.
	env -u GOOS -u GOARCH go run "$TOOL" -64 -arm="$arm" -o "resource_windows_$arch.syso" \
		-file-version "$1.$2.$3.0" -product-version "$version" \
		-ver-major "$1" -ver-minor "$2" -ver-patch "$3" -ver-build 0 \
		-product-ver-major "$1" -product-ver-minor "$2" -product-ver-patch "$3" -product-ver-build 0 \
		versioninfo.json
done

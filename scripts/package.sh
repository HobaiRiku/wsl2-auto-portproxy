#!/bin/sh
# Packs wslpp.exe for each architecture into the zip files of a release and
# writes SHA256SUMS.
# Usage: scripts/package.sh <version> <programs> <output>   (run in the repository root)
#   <programs> holds amd64/wslpp.exe and arm64/wslpp.exe
#   <output>   must not exist yet, so that no old file ends up in a release
set -eu

version=${1#v}
programs=$2
output=$3

mkdir "$output"

for arch in amd64 arm64; do
	# -j leaves out the folders: all three files are at the top of the zip.
	zip -q -X -j "$output/wslpp_${version}_windows_$arch.zip" LICENSE README.md "$programs/$arch/wslpp.exe"
done

cd "$output"
if command -v sha256sum >/dev/null; then
	sha256sum wslpp_*.zip >SHA256SUMS
else
	shasum -a 256 wslpp_*.zip >SHA256SUMS
fi
cat SHA256SUMS

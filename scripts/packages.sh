#!/bin/sh
# Renders the AUR's PKGBUILD and Homebrew's cask of a release, with the sums of
# its checksums.txt: scripts/packages.sh v0.1.0 checksums.txt outdir
set -eu
version="${1#v}" sums="$2" out="$3"
here="$(cd "$(dirname "$0")/../packaging" && pwd)"
sum() {
	s="$(awk -v file="$1" '$2 == file { print $1 }' "$sums")"
	[ -n "$s" ] || { echo "no checksum of $1 in $sums" >&2; exit 1; }
	echo "$s"
}
linux_amd64="$(sum gockup_linux_amd64.tar.gz)"
linux_arm64="$(sum gockup_linux_arm64.tar.gz)"
darwin_amd64="$(sum gockup_darwin_amd64.tar.gz)"
darwin_arm64="$(sum gockup_darwin_arm64.tar.gz)"
mkdir -p "$out"
for f in PKGBUILD gockup.rb; do
	sed -e "s/@VERSION@/$version/" \
		-e "s/@SHA_LINUX_AMD64@/$linux_amd64/" -e "s/@SHA_LINUX_ARM64@/$linux_arm64/" \
		-e "s/@SHA_DARWIN_AMD64@/$darwin_amd64/" -e "s/@SHA_DARWIN_ARM64@/$darwin_arm64/" \
		"$here/$f" >"$out/$f"
done

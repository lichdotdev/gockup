#!/bin/sh
# Installs the latest gockup release, with its launcher, and registers its MCP
# server with Claude Code. On Arch with yay or paru it comes from the AUR, unless
# GOCKUP_BIN or GOCKUP_VERSION asks for another place or release.
set -eu

repo="https://github.com/lichdotdev/gockup"
bin="${GOCKUP_BIN:-$HOME/.local/bin}"

case "$(uname -s)" in
Linux) os=linux ;;
Darwin) os=darwin ;;
*) echo "no install script for $(uname -s): download gockup from $repo/releases" >&2; exit 1 ;;
esac
case "$(uname -m)" in
x86_64 | amd64) arch=amd64 ;;
arm64 | aarch64) arch=arm64 ;;
*) echo "no gockup release for $(uname -m): build it from source, $repo" >&2; exit 1 ;;
esac

# aur_helper prints the AUR helper to install with; none for root, which they refuse.
aur_helper() {
	if [ "$os" != linux ] || [ "$(id -u)" = 0 ] || [ -n "${GOCKUP_BIN:-}${GOCKUP_VERSION:-}" ]; then return 1; fi
	command -v pacman >/dev/null || return 1
	for helper in yay paru; do
		if command -v "$helper" >/dev/null; then
			echo "$helper"
			return
		fi
	done
	return 1
}

from_aur() {
	echo "installing gockup-bin from the AUR with $1"
	# piped to sh, the script itself is the input: the helper asks on the terminal
	if (: </dev/tty) 2>/dev/null; then
		"$1" -S gockup-bin </dev/tty
	else
		"$1" -S --noconfirm gockup-bin </dev/null
	fi
	bin=/usr/bin
}

from_release() {
	if [ -n "${GOCKUP_VERSION:-}" ]; then
		from="$repo/releases/download/v${GOCKUP_VERSION#v}"
	else
		from="$repo/releases/latest/download"
	fi
	file="gockup_${os}_$arch.tar.gz"
	tmp="$(mktemp -d)"
	trap 'rm -rf "$tmp"' EXIT
	cd "$tmp"
	curl -fsSL -o "$file" "$from/$file"
	curl -fsSL -o checksums.txt "$from/checksums.txt"
	grep " $file\$" checksums.txt >sum
	if command -v sha256sum >/dev/null; then sha256sum -c sum >/dev/null; else shasum -a 256 -c sum >/dev/null; fi
	tar xzf "$file"
	mkdir -p "$bin"
	if [ "$os" = darwin ]; then
		mkdir -p "$HOME/Applications"
		rm -rf "$HOME/Applications/gockup.app"
		cp -R gockup.app "$HOME/Applications/"
		ln -sf "$HOME/Applications/gockup.app/Contents/MacOS/gockup" "$bin/gockup"
	else
		install -m 755 gockup "$bin/gockup"
		GOCKUP_BIN="$bin" ./desktop.sh .
	fi
}

if helper="$(aur_helper)"; then
	from_aur "$helper"
else
	from_release
fi
if ! version="$("$bin/gockup" version)"; then
	echo "gockup is at $bin/gockup but does not start: on Linux it needs EGL, Wayland, X11 and xkbcommon, $repo#requirements" >&2
	exit 1
fi
echo "installed gockup $version in $bin"
case ":$PATH:" in
*":$bin:"*) ;;
*) echo "add $bin to your PATH" ;;
esac

first="$(command -v gockup || true)"
if [ -n "$first" ] && ! cmp -s "$first" "$bin/gockup"; then
	echo "another gockup, $first, comes first on your PATH: remove it to use this one"
fi

if command -v claude >/dev/null; then
	# from /: a server the current directory's project alone has does not count
	if (cd / && claude mcp get gockup) >/dev/null 2>&1; then
		echo "Claude Code already has a gockup MCP server"
	else
		claude mcp add --scope user gockup -- "$bin/gockup" mcp
	fi
else
	echo "add it to your MCP client: $bin/gockup mcp (stdio)"
fi

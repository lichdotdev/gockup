#!/bin/sh
# Installs the latest gockup release, with its launcher, and registers its MCP server with Claude Code.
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
fi
if ! version="$("$bin/gockup" version)"; then
	echo "gockup is at $bin/gockup but does not start: on Linux it needs EGL, Wayland, X11 and xkbcommon, $repo#requirements" >&2
	exit 1
fi
echo "installed gockup $version in $bin"
if [ "$os" = linux ]; then GOCKUP_BIN="$bin" ./desktop.sh .; fi
case ":$PATH:" in
*":$bin:"*) ;;
*) echo "add $bin to your PATH" ;;
esac

if command -v claude >/dev/null; then
	if claude mcp get gockup >/dev/null 2>&1; then
		echo "Claude Code already has a gockup MCP server"
	else
		claude mcp add --scope user gockup -- "$bin/gockup" mcp
	fi
else
	echo "add it to your MCP client: $bin/gockup mcp (stdio)"
fi

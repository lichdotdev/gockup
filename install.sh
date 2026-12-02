#!/bin/sh
# Installs gockup from a checkout and registers its MCP server with Claude Code.
# A checkout, not go install ...@latest: Go refuses that for a module whose go.mod
# has a replace, and gockup's replaces gioui.org with the lichdotdev fork.
set -eu

dir="${GOCKUP_HOME:-$HOME/.local/share/gockup}"
repo="${GOCKUP_REPO:-https://github.com/lichdotdev/gockup}"

for tool in git go; do
	command -v "$tool" >/dev/null || { echo "gockup needs $tool on PATH" >&2; exit 1; }
done

if [ -d "$dir/.git" ]; then
	git -C "$dir" pull --ff-only --quiet
else
	git clone --quiet "$repo" "$dir"
fi
go install -C "$dir" ./cmd/gockup

bin="$(go env GOBIN)"
[ -n "$bin" ] || bin="$(go env GOPATH)/bin"
echo "installed $bin/gockup"

if command -v claude >/dev/null; then
	if claude mcp get gockup >/dev/null 2>&1; then
		echo "Claude Code already has a gockup MCP server"
	else
		claude mcp add --scope user gockup -- "$bin/gockup" mcp
	fi
else
	echo "add it to your MCP client: $bin/gockup mcp (stdio)"
fi

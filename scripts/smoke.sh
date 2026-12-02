#!/bin/sh
# Starts the window with the command given and checks that it is up, serving
# MCP, and still there seconds later: scripts/smoke.sh gockup
set -eu
url=http://127.0.0.1:7531/mcp
ask() { curl -fsS --max-time 5 -H 'Content-Type: application/json' -d '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_design_systems","arguments":{}}}' "$url"; }
"$@" &
for _ in $(seq 1 30); do
	if ask >/dev/null 2>&1; then break; fi
	sleep 1
done
sleep 8
ask | grep -q 'material: ready' || { echo "the window is not up" >&2; exit 1; }
echo "the window is up"

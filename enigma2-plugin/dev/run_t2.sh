#!/usr/bin/env bash
# T2 (docs/PLAN_TV_LIBRARY_FOLDERS.md, round T): the plugin's page controllers against the real backend of this tree.
# Builds the backend, then runs tests/integration with DREAMHUB_T2_BACKEND pointing at it. No device, no install, nothing on
# 8090 or 8765: every run starts its own backend on a free loopback port with an empty data directory and a fresh tree T.
#   enigma2-plugin/dev/run_t2.sh                 all scenarios
#   enigma2-plugin/dev/run_t2.sh test_t2_p0_trash  one module (any unittest arguments)
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
repo="$(cd "$here/../.." && pwd)"
out="$(mktemp -d)"
trap 'rm -rf "$out"' EXIT
(cd "$repo/backend" && go build -o "$out/dreamhub" ./cmd/dreamhub)
cd "$here/../tests/integration"
export DREAMHUB_T2_BACKEND="$out/dreamhub"
# No exec: the shell must stay alive for the EXIT trap to remove the build.
if [ "$#" -gt 0 ]; then
    python3 -m unittest "$@"
else
    python3 -m unittest discover -s . -p 'test_t2*.py' -v
fi

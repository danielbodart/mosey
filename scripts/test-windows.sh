#!/usr/bin/env bash
# The tests of each package that the Windows mosey links
# (windows-packages.sh), run on Windows: CI's windows job. The server's
# packages do not build there, so go test ./... cannot run. A test of
# the Unix rules pins its OS and runs here too; a test of a Unix-only
# mechanism skips and says why.
#
# It runs only on a Windows host: Linux cannot run a Windows test binary.
# Run it in Git Bash, as CI does.
#
# usage: scripts/test-windows.sh [go test flags]
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
if [ "$(go env GOHOSTOS)" != windows ]; then
    echo "test-windows: this runs the tests on a Windows host only" >&2
    exit 1
fi
mapfile -t pkgs < <(scripts/windows-packages.sh)
CGO_ENABLED=0 go test "$@" "${pkgs[@]}"

#!/usr/bin/env bash
# The packages of the module that cmd/mosey or cmd/moseygui links for
# windows/ARCH, one a line. The Windows mosey is a client only [D: Dan,
# 2026-12-24], and moseygui is that client in a window, so only these
# build for Windows: vet-windows.sh vets them, and test-windows.sh runs
# their tests on Windows. cmd/moseygui is a module of its own (G2), so
# go list runs in its directory, and only the root module's packages
# are kept. ARCH is GOARCH's name (amd64, arm64); with none, it is go
# env GOARCH.
#
# usage: scripts/windows-packages.sh [ARCH]
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
arch=${1:-$(go env GOARCH)}
module=$(go list -m)
list() { GOOS=windows GOARCH=$arch CGO_ENABLED=0 go list -deps "$@"; }
mapfile -t pkgs < <({ list ./cmd/mosey; (cd cmd/moseygui && list .); } | grep -E "^$module(/|$)" | grep -vx "$module/cmd/moseygui" | sort -u)
if [ ${#pkgs[@]} -eq 0 ]; then
    echo "windows-packages: no package of $module for windows/$arch" >&2
    exit 1
fi
printf '%s\n' "${pkgs[@]}"

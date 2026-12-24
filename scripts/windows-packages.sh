#!/usr/bin/env bash
# The packages of the module that cmd/mosey links for windows/ARCH, one
# a line. The Windows mosey is a client only [D: Dan, 2026-12-24], so
# only these build for Windows: vet-windows.sh vets them, and
# test-windows.sh runs their tests on Windows. ARCH is GOARCH's name
# (amd64, arm64); with none, it is go env GOARCH.
#
# usage: scripts/windows-packages.sh [ARCH]
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
arch=${1:-$(go env GOARCH)}
module=$(go list -m)
mapfile -t pkgs < <(GOOS=windows GOARCH=$arch go list -deps ./cmd/mosey | grep -E "^$module(/|$)")
if [ ${#pkgs[@]} -eq 0 ]; then
    echo "windows-packages: no package of $module for windows/$arch" >&2
    exit 1
fi
printf '%s\n' "${pkgs[@]}"

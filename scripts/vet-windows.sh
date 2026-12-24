#!/usr/bin/env bash
# The Windows mosey is a client only [D: Dan, 2026-12-24]. So go vet
# ./... cannot run for windows: the server's packages do not build there.
# This vets each package of the module that cmd/mosey links for
# windows/amd64 and windows/arm64, with its tests, and builds cmd/mosey
# for both. A package that the Windows binary does not link is not
# vetted here.
#
# usage: scripts/vet-windows.sh
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
module=$(go list -m)
for arch in amd64 arm64; do
    mapfile -t pkgs < <(GOOS=windows GOARCH=$arch go list -deps ./cmd/mosey | grep -E "^$module(/|$)")
    if [ ${#pkgs[@]} -eq 0 ]; then
        echo "vet-windows: no package of $module for windows/$arch" >&2
        exit 1
    fi
    GOOS=windows GOARCH=$arch CGO_ENABLED=0 go vet "${pkgs[@]}"
    GOOS=windows GOARCH=$arch CGO_ENABLED=0 go build -o /dev/null ./cmd/mosey
done

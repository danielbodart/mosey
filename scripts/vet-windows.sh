#!/usr/bin/env bash
# The Windows mosey is a client only [D: Dan, 2026-12-24]. So go vet
# ./... cannot run for windows: the server's packages do not build there.
# This vets each package of the module that cmd/mosey or cmd/moseygui
# links for windows/amd64 and windows/arm64 (windows-packages.sh), with
# its tests, and builds cmd/mosey for both. cmd/moseygui is a module of
# its own (G2), so it is vetted and built in its directory. It needs no
# cgo on Windows, because Gio calls the Windows DLLs from Go. It is linked
# as a GUI-subsystem program, as scripts/build.sh links it, so it never
# shows a console (G1 as amended 2026-12-24). A package that neither
# Windows binary links is not vetted here.
#
# usage: scripts/vet-windows.sh
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
for arch in amd64 arm64; do
    mapfile -t pkgs < <(scripts/windows-packages.sh "$arch")
    export GOOS=windows GOARCH=$arch CGO_ENABLED=0
    go vet "${pkgs[@]}"
    go build -o /dev/null ./cmd/mosey
    (cd cmd/moseygui && go vet . && go build -ldflags=-H=windowsgui -o /dev/null .)
    unset GOOS GOARCH
done

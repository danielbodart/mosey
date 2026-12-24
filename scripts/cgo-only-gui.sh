#!/usr/bin/env bash
# cgo only in cmd/moseygui, a Go module of its own (G2 in
# docs/plans/gui-and-platforms.md): with cgo on, no package of the root
# module may have cgo files, for any platform a release ships for. The
# one exception is internal/testkit/guiload, which only darwin tests import
# (GO2). cmd/moseygui is not under ./... here, because it is another
# module.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
allowed=github.com/danielbodart/mosey/internal/testkit/guiload
for t in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 android/arm64 windows/amd64 windows/arm64; do
  found=$(CGO_ENABLED=1 GOOS=${t%/*} GOARCH=${t#*/} go list -f '{{if .CgoFiles}}{{.ImportPath}}{{end}}' ./... | grep -vx "$allowed" || true)
  if [ -n "$found" ]; then
    echo "cgo outside cmd/moseygui (G2) for $t:" >&2
    echo "$found" >&2
    exit 1
  fi
done

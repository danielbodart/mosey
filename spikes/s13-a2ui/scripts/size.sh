#!/usr/bin/env bash
# Builds the four size programs as mosey's releases are built (static,
# CGO_ENABLED=0, stripped, -trimpath) and prints each one's size and its
# difference from base: the cost of each codec (S13 FINDINGS). The
# mosey* programs do the same with mosey's app.Main linked in, which
# already holds reflect and encoding/json.
#
# Usage: scripts/size.sh [GOOS/GOARCH ...]   (default linux/amd64)
set -euo pipefail
cd "$(dirname "$0")/.."
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT
targets=("$@")
[ ${#targets[@]} -gt 0 ] || targets=(linux/amd64)
for t in "${targets[@]}"; do
  for v in base json cbor tlv moseybase moseyjson moseycbor moseytlv; do
    # env inside mise exec: the spike's mise.toml turns cgo on for Gio.
    GOMAXPROCS=${GOMAXPROCS:-2} nice -n 15 mise exec -- env GOOS="${t%/*}" GOARCH="${t#*/}" CGO_ENABLED=0 \
      go build -trimpath -ldflags="-s -w" -o "$out/$v" "./cmd/size/$v"
  done
  base=$(stat -c %s "$out/base") mbase=$(stat -c %s "$out/moseybase")
  echo "$t: base $base bytes"
  for v in json cbor tlv; do
    s=$(stat -c %s "$out/$v")
    echo "$t: $v $s bytes, +$((s - base)) ($(( (s - base) / 1024 )) KiB)"
  done
  echo "$t: mosey $mbase bytes"
  for v in json cbor tlv; do
    s=$(stat -c %s "$out/mosey$v")
    echo "$t: mosey+$v $s bytes, +$((s - mbase)) ($(( (s - mbase) / 1024 )) KiB)"
  done
done

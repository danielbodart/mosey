#!/usr/bin/env bash
# Builds an S13 command that needs cgo (the headless shot): zig cc and
# S8's Nix pins for the C headers and libraries, as S9 builds. Nothing
# here ships. The run path holds the Nix store's Vulkan loader and libEGL,
# for NixOS. Everything else in S13 builds with CGO_ENABLED=0.
#
# Usage: scripts/build.sh ./cmd/NAME OUT
set -euo pipefail
cd "$(dirname "$0")/.."
pkg=${1:?usage: scripts/build.sh ./cmd/NAME OUT}
out=${2:?usage: scripts/build.sh ./cmd/NAME OUT}

nixout() { nix-build --no-out-link ../s8-gio/static-libs.nix -A "$1"; }
pc=""
for a in wayland.dev xkbcommon.dev libffi.dev libglvnd.dev; do
  pc="$pc:$(nixout "$a")/lib/pkgconfig"
done
pkgconfig=$(nixout pkg-config)
vk=$(nixout vulkan-headers)
wrapper=$(mktemp -d)
trap 'rm -rf "$wrapper"' EXIT
printf '#!/bin/sh\nexec %s/bin/pkg-config --static "$@"\n' "$pkgconfig" >"$wrapper/pkg-config"
chmod +x "$wrapper/pkg-config"
rpath="$(nixout libglvnd)/lib:$(nixout vulkan-loader)/lib"

# -O2: without it zig cc builds with UBSan and the link fails (S8 §2).
GOMAXPROCS=${GOMAXPROCS:-2} nice -n 15 mise exec -- env \
  CC="zig cc -target x86_64-linux-gnu.2.39" \
  PKG_CONFIG="$wrapper/pkg-config" PKG_CONFIG_PATH="${pc#:}" \
  CGO_CFLAGS="-O2 -g -I$vk/include" \
  go build -tags nox11 -ldflags "-s -w -extldflags=-Wl,-rpath,$rpath" -o "$out" "$pkg"
echo "built $out"

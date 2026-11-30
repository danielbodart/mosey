#!/usr/bin/env bash
# Builds an S8 command as the GUI would ship on Linux (option B, Dan
# 2026-11-30): cgo with zig cc, Wayland and Vulkan only, the C libraries
# inside the binary, and nothing from the system but libc.so.6 at glibc
# 2.39 or older and the GPU driver.
#
# Usage: scripts/build.sh ./cmd/NAME OUT
set -euo pipefail
cd "$(dirname "$0")/.."
pkg=${1:?usage: scripts/build.sh ./cmd/NAME OUT}
out=${2:?usage: scripts/build.sh ./cmd/NAME OUT}

# The glibc floor: the newest RHEL long-term release (10) has 2.39. The
# newest Debian, SUSE and Ubuntu long-term releases have later versions.
glibc=2.39

nixout() { nix-build --no-out-link static-libs.nix -A "$1"; }
pc=""
# RENDER=vulkan is Vulkan only (the noopengl tag): only libc.so.6 from the
# system. RENDER=both keeps OpenGL, which Gio tries first, and adds the
# system's libEGL.so.1.
render=${RENDER:-vulkan}
case $render in
vulkan) tags=nox11,noopengl allowed="libc.so.6 " ;;
both) tags=nox11 allowed="libEGL.so.1 libc.so.6 " ;;
*) echo "RENDER is vulkan or both" >&2; exit 2 ;;
esac
pcpkgs="wayland.dev xkbcommon.dev libffi.dev"
[ "$render" = both ] && pcpkgs="$pcpkgs libglvnd.dev"
for a in $pcpkgs; do
  pc="$pc:$(nixout "$a")/lib/pkgconfig"
done
pkgconfig=$(nixout pkg-config)
vk=$(nixout vulkan-headers)
binutils=$(nixout binutils)

# cgo runs pkg-config for each #cgo pkg-config line. --static makes it
# name the libraries' own dependencies (libffi for wayland-client).
wrapper=$(mktemp -d)
trap 'rm -rf "$wrapper"' EXIT
printf '#!/bin/sh\nexec %s/bin/pkg-config --static "$@"\n' "$pkgconfig" >"$wrapper/pkg-config"
chmod +x "$wrapper/pkg-config"

# NIXRPATH=1 puts the Nix store's libEGL and Vulkan loader on the binary's
# run path, for running it on NixOS, which has neither in a standard
# path. The spawner starts proto and emu with a clean environment, so
# LD_LIBRARY_PATH does not reach them; a run path does, as a Nix package
# would set it. A release build has no run path.
ldextra=""
if [ "${NIXRPATH:-}" = 1 ]; then
  ldextra="-extldflags=-Wl,-rpath,$(nixout libglvnd)/lib:$(nixout vulkan-loader)/lib"
fi

# moseygui's default font, from nixpkgs, embedded with go:embed. The
# copies are build output, not source (.gitignore).
if [ -d cmd/moseygui ]; then
  jb=$(nixout jetbrains-mono)/share/fonts/truetype
  mkdir -p cmd/moseygui/fonts
  for f in Regular Bold Italic BoldItalic; do
    install -m 644 "$jb/JetBrainsMono-$f.ttf" cmd/moseygui/fonts/
  done
fi

# -O2 is Go's default CGO_CFLAGS. With no -O flag, zig cc builds in debug
# mode with UBSan on, and the link then fails on missing UBSan symbols.
GOMAXPROCS=${GOMAXPROCS:-4} nice mise exec -- env \
  CC="zig cc -target x86_64-linux-gnu.$glibc" \
  PKG_CONFIG="$wrapper/pkg-config" PKG_CONFIG_PATH="${pc#:}" \
  CGO_CFLAGS="-O2 -g -I$vk/include" \
  go build -tags "$tags" -ldflags "-s -w $ldextra" -o "$out" "$pkg"

# The floor is a claim, so check it. A nixpkgs update can bring archives
# that call newer glibc symbols, and zig's -target does not stop that,
# because the archives were not compiled by zig.
newest=$("$binutils/bin/objdump" -T "$out" | grep -o 'GLIBC_[0-9.]*' | sed 's/GLIBC_//' | sort -uV | tail -1)
if [ "$(printf '%s\n%s\n' "$newest" "$glibc" | sort -V | tail -1)" != "$glibc" ]; then
  echo "$out needs glibc $newest, newer than the floor $glibc" >&2
  exit 1
fi
needed=$("$binutils/bin/readelf" -d "$out" | sed -n 's/.*(NEEDED).*\[\(.*\)\]/\1/p' | tr '\n' ' ')
if [ "$needed" != "$allowed" ]; then
  echo "$out needs $needed; only $allowed is allowed" >&2
  exit 1
fi
echo "$out: needs $needed(glibc $newest or later)"

#!/usr/bin/env bash
# moseygui for Linux, as a release ships it (G3 in
# docs/plans/gui-and-platforms.md, S8 §2): cgo with zig cc, Wayland only,
# OpenGL and Vulkan, the C libraries inside the binary, and from the
# system only libc.so.6 at glibc 2.39 or newer, and libEGL.so.1.
#
# usage: scripts/build-gui.sh [OUT]   (default: dist/linux-amd64/moseygui)
#
# It needs Nix (nix/gui-build.nix) for the C libraries and zig, and mise
# for Go. Only linux/amd64 for now: arm64 needs the static archives built
# for it.
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"
root=$PWD
out=${1:-dist/linux-amd64/moseygui}
case $out in /*) ;; *) out="$root/$out" ;; esac
mkdir -p "$(dirname "$out")"
version=$(scripts/version.sh)

# The glibc floor: the newest RHEL long-term release (10) has 2.39; the
# newest Debian, SUSE and Ubuntu long-term releases have later versions.
glibc=2.39
# What the binary may need from the system, sorted as readelf lists them.
allowed="libEGL.so.1 libc.so.6 "

nixout() { nix-build --no-out-link nix/gui-build.nix -A "$1"; }
pc=""
for a in wayland.dev xkbcommon.dev libffi.dev libglvnd.dev; do
  pc="$pc:$(nixout "$a")/lib/pkgconfig"
done
pkgconfig=$(nixout pkg-config)
vk=$(nixout vulkan-headers)
binutils=$(nixout binutils)
zig=$(nixout zig)

# cgo runs pkg-config for each #cgo pkg-config line. --static makes it
# name the libraries' own dependencies (libffi for wayland-client).
wrapper=$(mktemp -d)
trap 'rm -rf "$wrapper"' EXIT
printf '#!/bin/sh\nexec %s/bin/pkg-config --static "$@"\n' "$pkgconfig" >"$wrapper/pkg-config"
chmod +x "$wrapper/pkg-config"

# zig keeps its cache under the home directory; a CI runner or a sandbox
# may have none that is writable.
export ZIG_GLOBAL_CACHE_DIR=${ZIG_GLOBAL_CACHE_DIR:-$root/.cache/zig}

# nox11: Wayland only (G3). -O2 is Go's default CGO_CFLAGS: with no -O
# flag, zig cc builds in debug mode with UBSan on, and the link then fails
# on missing UBSan symbols (S8 §2). CGO_ENABLED is set inside mise exec,
# because the root mise.toml sets it to 0 for everything else (D1).
cgo() {
  mise exec -- env CGO_ENABLED=1 \
    CC="$zig/bin/zig cc -target x86_64-linux-gnu.$glibc" \
    PKG_CONFIG="$wrapper/pkg-config" PKG_CONFIG_PATH="${pc#:}" \
    CGO_CFLAGS="-O2 -g -I$vk/include" \
    "$@"
}
cd cmd/moseygui >/dev/null
# The root module's go vet does not reach this module, and it needs cgo.
cgo go vet -tags nox11 ./...
# app.ID is the Wayland app ID. Without it Gio takes the file's name,
# and GNOME matches the window to moseygui.desktop only by that name.
cgo go build -trimpath -tags nox11 -ldflags "-s -w -X main.version=$version -X gioui.org/app.ID=moseygui" -o "$out" .
cd "$root" >/dev/null

# The floor is a claim, so check it. A nixpkgs update can bring archives
# that call newer glibc symbols, and zig's -target does not stop that,
# because zig did not compile the archives.
newest=$("$binutils/bin/objdump" -T "$out" | grep -o 'GLIBC_[0-9.]*' | sed 's/GLIBC_//' | sort -uV | tail -1)
if [ "$(printf '%s\n%s\n' "$newest" "$glibc" | sort -V | tail -1)" != "$glibc" ]; then
  echo "$out needs glibc $newest, newer than the floor $glibc" >&2
  exit 1
fi
needed=$("$binutils/bin/readelf" -d "$out" | sed -n 's/.*(NEEDED).*\[\(.*\)\]/\1/p' | LC_ALL=C sort | tr '\n' ' ')
if [ "$needed" != "$allowed" ]; then
  echo "$out needs $needed; only $allowed is allowed" >&2
  exit 1
fi
echo "$out: $version, needs $needed(glibc $newest or later)"

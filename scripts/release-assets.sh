#!/usr/bin/env bash
# The files a release carries, named as docs/spec/bootstrap.md §4.6 fixes
# them, so the auto-upload slice (D7) can fetch "the mosey binary for
# os/arch at version V" without asking anything: one bare static binary per
# platform, mosey-<V>-<os>-<arch>, with .exe for windows (the client only,
# D10 as amended 2026-12-24); moseygui, the GUI, as
# moseygui-<V>-<os>-<arch> for each platform it is built for (with .exe
# for windows, a GUI-subsystem program, G1 as amended 2026-12-24), with its
# font's licence as JetBrainsMono-OFL.txt (G6 in
# docs/plans/gui-and-platforms.md) and its icons' as
# MaterialSymbols-LICENSE.txt (B11 in
# docs/plans/base-catalog-and-themes.md); and SHA256SUMS over the binaries.
#
# usage: scripts/release-assets.sh VERSION OUT [DIR ...]     (default DIR: dist)
#
# Each DIR is searched for <os>-<arch>/mosey (windows-<arch>/mosey.exe)
# and <os>-<arch>/moseygui (windows-<arch>/moseygui.exe), as
# scripts/build.sh and scripts/build-gui.sh lay dist/
# out, or as actions/download-artifact unpacks the build job's artifacts
# (one directory per artifact, each holding its dist/). Every platform must
# be found exactly once, and the one this machine can run must say it is
# VERSION, so a release can never carry a binary stamped with another
# version than its tag. The others cannot be run here, so each must at
# least contain VERSION's bytes, which -X main.version put there: a binary
# stamped by another run or commit has another minor or patch. (-trimpath
# leaves the ldflags out of the build info `go version -m` reads, so that
# cannot be asked instead.)
set -euo pipefail

if [ $# -lt 2 ]; then
    echo "usage: scripts/release-assets.sh VERSION OUT [DIR ...]" >&2
    exit 2
fi
version=$1
out=$2
shift 2
dirs=("$@")
[ ${#dirs[@]} -gt 0 ] || dirs=(dist)

if ! [[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    echo "release-assets: '$version' is not MAJOR.MINOR.PATCH" >&2
    exit 2
fi

# The platforms every release ships for (D10), in Go's GOOS-GOARCH names.
platforms=(android-arm64 darwin-amd64 darwin-arm64 linux-amd64 linux-arm64 windows-amd64 windows-arm64)
# The platforms moseygui is built for: linux by scripts/build-gui.sh,
# windows by scripts/build.sh.
gui_platforms=(linux-amd64 windows-amd64 windows-arm64)

# This machine's platform, mapped from uname as §4.6 maps a remote's.
host_os=$(uname -s)
host_arch=$(uname -m)
case $host_os in
Linux) host_os=linux ;;
Darwin) host_os=darwin ;;
esac
case $host_arch in
x86_64) host_arch=amd64 ;;
aarch64 | arm64) host_arch=arm64 ;;
esac
host="$host_os-$host_arch"

mkdir -p "$out"
checked=false
# asset_of is the asset name of the platform $1: .exe for windows, as
# bootstrap.AssetName gives it.
asset_of() {
    case $1 in
    windows-*) echo "mosey-$version-$1.exe" ;;
    *) echo "mosey-$version-$1" ;;
    esac
}

assets=()
for platform in "${platforms[@]}"; do
    exe=mosey
    case $platform in windows-*) exe=mosey.exe ;; esac
    found=()
    while IFS= read -r -d '' f; do found+=("$f"); done \
        < <(find "${dirs[@]}" -type f -path "*/$platform/$exe" -print0)
    if [ ${#found[@]} -ne 1 ]; then
        echo "release-assets: want exactly one $platform/$exe under ${dirs[*]}, found ${#found[@]}" >&2
        exit 1
    fi
    name=$(asset_of "$platform")
    assets+=("$name")
    asset="$out/$name"
    # 0755 because actions/upload-artifact does not keep the mode.
    install -m 0755 "${found[0]}" "$asset"
    if [ "$platform" = "$host" ]; then
        said=$("$asset" -version)
        if [ "$said" != "$version" ]; then
            echo "release-assets: $platform's binary says it is $said, not $version" >&2
            exit 1
        fi
        checked=true
    elif ! grep -qaF -- "$version" "$asset"; then
        echo "release-assets: $platform's binary does not contain $version, so it was not stamped with it" >&2
        exit 1
    fi
done
if ! $checked; then
    echo "release-assets: no binary for this machine ($host), so none was asked its version" >&2
    exit 1
fi

# pe_subsystem is the Subsystem field of the PE file $1: 2 is a GUI
# program, 3 a console program (the PE format: the PE header's offset is
# at 0x3c, and the field is 68 bytes into the optional header, which
# starts 24 bytes after the "PE\0\0" signature).
pe_subsystem() {
    local pe
    pe=$(od -An -t u4 -j 60 -N 4 "$1" | tr -d ' ')
    od -An -t u2 -j $((pe + 24 + 68)) -N 2 "$1" | tr -d ' '
}

# moseygui is never run here: it needs a display's libraries, and a
# window must never open in a release job. So it must contain VERSION's
# bytes, as a binary for another platform must. A windows one must be a
# GUI-subsystem program, so it shows no console.
gui_assets=()
for platform in "${gui_platforms[@]}"; do
    exe=moseygui name="moseygui-$version-$platform"
    case $platform in windows-*) exe=moseygui.exe name="$name.exe" ;; esac
    found=()
    while IFS= read -r -d '' f; do found+=("$f"); done \
        < <(find "${dirs[@]}" -type f -path "*/$platform/$exe" -print0)
    if [ ${#found[@]} -ne 1 ]; then
        echo "release-assets: want exactly one $platform/$exe under ${dirs[*]}, found ${#found[@]}" >&2
        exit 1
    fi
    gui_assets+=("$name")
    asset="$out/$name"
    install -m 0755 "${found[0]}" "$asset"
    if ! grep -qaF -- "$version" "$asset"; then
        echo "release-assets: $platform's moseygui does not contain $version, so it was not stamped with it" >&2
        exit 1
    fi
    case $platform in
    windows-*)
        if [ "$(pe_subsystem "$asset")" != 2 ]; then
            echo "release-assets: $platform's moseygui is not a GUI-subsystem program (-H windowsgui)" >&2
            exit 1
        fi
        ;;
    esac
done
# The licence of the font inside moseygui, which the OFL asks a release
# of the font to carry.
install -m 0644 "$(git rev-parse --show-toplevel)/cmd/moseygui/fonts/OFL.txt" "$out/JetBrainsMono-OFL.txt"
# The licence of the icons inside moseygui: Apache 2.0 asks that a
# release of them carry it.
install -m 0644 "$(git rev-parse --show-toplevel)/internal/gui/icons/LICENSE" "$out/MaterialSymbols-LICENSE.txt"

# sha256sum's own format, sorted by name (§4.6); shasum on a Mac writes
# the same. The binaries only: not the licences.
sum=(sha256sum)
command -v sha256sum >/dev/null || sum=(shasum -a 256)
(cd "$out" && "${sum[@]}" "${assets[@]}" "${gui_assets[@]}" | LC_ALL=C sort -k2 >SHA256SUMS)
ls -l "$out"

#!/usr/bin/env bash
# Prints nix/release.json for a release: its version, and for each Nix
# system the URL of its release asset and the asset's hash in the SRI form
# fetchurl takes. flake.nix's package is that file fetched, not a build
# from source, so a flake pinned at github:danielbodart/mosey/v<V> gives
# the very binary the release carries, saying it is V.
#
# usage: scripts/release-json.sh VERSION SHA256SUMS
#
# moseygui's asset, if SHA256SUMS lists one, goes under "gui", for the
# Nix systems it is built for.
#
# SHA256SUMS is the one scripts/release-assets.sh wrote (bootstrap.md §4.6):
# every platform must be in it exactly once, under its asset's name. CI's
# release job commits the output as the tag's own commit, a child of the
# released trunk commit (ci.yml's release job says why); CI's nix job
# writes one for the binaries its own run built, for the VM test.
set -euo pipefail
unset CDPATH

if [ $# -ne 2 ]; then
    echo "usage: scripts/release-json.sh VERSION SHA256SUMS" >&2
    exit 2
fi
version=$1
sums=$2

if ! [[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    echo "release-json: '$version' is not MAJOR.MINOR.PATCH" >&2
    exit 2
fi

# The asset's GOOS-GOARCH and the Nix system it serves, in the order
# they are written.
pairs=(linux-amd64:x86_64-linux linux-arm64:aarch64-linux darwin-amd64:x86_64-darwin darwin-arm64:aarch64-darwin)

# A hex SHA-256 as SRI, sha256-<base64 of the 32 bytes>, without nix (the
# release job has none): bash's printf writes each \xHH as its byte.
sri() {
    local hex=$1 esc='' i
    for ((i = 0; i < ${#hex}; i += 2)); do esc+="\\x${hex:i:2}"; done
    printf 'sha256-%s' "$(printf '%b' "$esc" | base64 | tr -d '\n')"
}

printf '{\n  "version": "%s",\n  "assets": {\n' "$version"
n=0
for pair in "${pairs[@]}"; do
    platform=${pair%%:*}
    system=${pair#*:}
    name="mosey-$version-$platform"
    mapfile -t hex < <(awk -v n="$name" '$2 == n || $2 == "*" n { print $1 }' "$sums")
    if [ ${#hex[@]} -ne 1 ] || ! [[ ${hex[0]} =~ ^[0-9a-f]{64}$ ]]; then
        echo "release-json: want one sha256 for $name in $sums, found ${#hex[@]}" >&2
        exit 1
    fi
    n=$((n + 1))
    sep=,
    [ $n -lt ${#pairs[@]} ] || sep=
    printf '    "%s": {\n      "url": "https://github.com/danielbodart/mosey/releases/download/v%s/%s",\n      "hash": "%s"\n    }%s\n' \
        "$system" "$version" "$name" "$(sri "${hex[0]}")" "$sep"
done
printf '  }'

# moseygui's asset (G3), for the systems it is built for, under "gui": a
# release from before moseygui has no such line, and then no "gui" key,
# so its release.json is as it always was. scripts/release-assets.sh makes
# sure a new release has it.
gui_pairs=(linux-amd64:x86_64-linux)
gui=""
for pair in "${gui_pairs[@]}"; do
    platform=${pair%%:*}
    system=${pair#*:}
    name="moseygui-$version-$platform"
    mapfile -t hex < <(awk -v n="$name" '$2 == n || $2 == "*" n { print $1 }' "$sums")
    [ ${#hex[@]} -gt 0 ] || continue
    if [ ${#hex[@]} -ne 1 ] || ! [[ ${hex[0]} =~ ^[0-9a-f]{64}$ ]]; then
        echo "release-json: want one sha256 for $name in $sums, found ${#hex[@]}" >&2
        exit 1
    fi
    [ -z "$gui" ] || gui+=$',\n'
    gui+=$(printf '    "%s": {\n      "url": "https://github.com/danielbodart/mosey/releases/download/v%s/%s",\n      "hash": "%s"\n    }' \
        "$system" "$version" "$name" "$(sri "${hex[0]}")")
done
if [ -n "$gui" ]; then
    printf ',\n  "gui": {\n%s\n  }' "$gui"
fi

# The android/arm64 asset (D10 as amended 2026-11-22), for a client in
# Termux, under "android": Android's loader runs only a position-
# independent file, so a phone needs this asset, not linux-arm64's.
# No Nix system builds for Android, so the flake makes no package of it;
# the key is for a script that puts the release on a phone (nix-config's
# dan-phone-ssh). A release from before it has no such line, and then no
# "android" key.
name="mosey-$version-android-arm64"
mapfile -t hex < <(awk -v n="$name" '$2 == n || $2 == "*" n { print $1 }' "$sums")
if [ ${#hex[@]} -gt 0 ]; then
    if [ ${#hex[@]} -ne 1 ] || ! [[ ${hex[0]} =~ ^[0-9a-f]{64}$ ]]; then
        echo "release-json: want one sha256 for $name in $sums, found ${#hex[@]}" >&2
        exit 1
    fi
    printf ',\n  "android": {\n    "aarch64": {\n      "url": "https://github.com/danielbodart/mosey/releases/download/v%s/%s",\n      "hash": "%s"\n    }\n  }' \
        "$version" "$name" "$(sri "${hex[0]}")"
fi
printf '\n}\n'

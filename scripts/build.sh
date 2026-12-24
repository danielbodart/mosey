#!/usr/bin/env bash
# The static mosey binary, client and server in one, for every platform a
# release ships for (D1, D10), into dist/<os>-<arch>/, with the version
# stamped in.
#
# usage: scripts/build.sh [os/arch ...]     (default: all seven)
#
# It is built for darwin too, though the server's roles are Linux-only for
# now (D22 parks macOS): building it keeps anything from ruling macOS out.
# And for android/arm64 (D10 as amended 2026-11-22), for a client in a
# terminal app such as Termux: Go's android port looks for CA certificates
# and time zones where Android keeps them, not in /etc. Not android/amd64,
# which Go links only with cgo, and D1 rules cgo out.
# And for windows/amd64 and windows/arm64 (D10 as amended 2026-12-24):
# the client only, as dist/windows-<arch>/mosey.exe. Windows reads the
# text after the last dot of a name as its type, so the file needs .exe
# to run. For windows it also builds moseygui, the GUI, as
# dist/windows-<arch>/moseygui.exe: it needs no cgo there, because Gio
# calls the Windows DLLs from Go, so it is static too. It is a
# GUI-subsystem program (-H windowsgui), so it never shows a console
# (G1 as amended 2026-12-24). cmd/moseygui is a module of its own (G2),
# so it is built in its directory.
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

version=$(scripts/version.sh)
targets=("$@")
[ ${#targets[@]} -gt 0 ] || targets=(linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 android/arm64 windows/amd64 windows/arm64)

for target in "${targets[@]}"; do
    os=${target%/*}
    arch=${target#*/}
    out="dist/$os-$arch"
    mkdir -p "$out"
    exe=mosey
    [ "$os" = windows ] && exe=mosey.exe
    # Linux releases run the handshake and rekeys under runtime/secret, so
    # the private keys crypto/hpke holds are erased once dropped (D20;
    # internal/handshake's secret_on.go). The experiment is linux-only, and
    # elsewhere, android included, the weaker "erased once the GC reuses the memory" applies.
    experiment=
    [ "$os" = linux ] && experiment=runtimesecret
    # -trimpath so the binary names no path on the machine that built it;
    # CGO_ENABLED=0 (mise.toml) so it links no libc.
    CGO_ENABLED=0 GOEXPERIMENT=$experiment GOOS=$os GOARCH=$arch go build -trimpath \
        -ldflags "-s -w -X main.version=$version" \
        -o "$out/$exe" ./cmd/mosey
    if [ "$os" = windows ]; then
        (cd cmd/moseygui && CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath \
            -ldflags "-s -w -H=windowsgui -X main.version=$version" \
            -o "../../$out/moseygui.exe" .)
    fi
    echo "$out: $version"
done

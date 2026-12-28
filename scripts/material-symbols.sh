#!/usr/bin/env bash
# Fetch the built-in icon set from Google's Material Symbols and write
# internal/gui/icons/material.go and internal/gui/icons/LICENSE (B11 in
# docs/plans/base-catalog-and-themes.md, DEPENDENCIES.md).
#
# usage: scripts/material-symbols.sh
#
# The files come from github.com/google/material-design-icons at the
# commit below, over HTTPS. They are untrusted data: they go into a new,
# empty directory, and scripts/material-symbols.py, which is outside it,
# reads them with python3 -I and refuses any file that is not exactly in
# the form of Google's SVG files. To move to a newer commit, change it
# here, run this script, and check the diff and DEPENDENCIES.md.
set -euo pipefail
unset CDPATH

commit=10ecc14790612ca8fd164e3f4ffe9c16fc50d5b7
base="https://raw.githubusercontent.com/google/material-design-icons/$commit"

root=$(git rev-parse --show-toplevel)
out="$root/internal/gui/icons"
dl=$(mktemp -d)
trap 'rm -rf "$dl"' EXIT

fetch() {
    curl -fsS --proto '=https' --tlsv1.2 --max-filesize 65536 -o "$2" "$base/$1"
}

python3 -I "$root/scripts/material-symbols.py" files | while read -r file; do
    fetch "$file" "$dl/${file##*/}"
done
fetch LICENSE "$dl/LICENSE"

python3 -I "$root/scripts/material-symbols.py" generate "$dl" "$commit" >"$out/material.go.new"
gofmt "$out/material.go.new" >"$out/material.go"
rm "$out/material.go.new"
# The licence must be Apache 2.0, as DEPENDENCIES.md records it.
if ! grep -q '^ *Apache License$' "$dl/LICENSE" || ! grep -q '^ *Version 2.0, January 2004$' "$dl/LICENSE"; then
    echo "material-symbols: the repository's LICENSE is not the Apache License 2.0" >&2
    exit 1
fi
cp "$dl/LICENSE" "$out/LICENSE"
echo "wrote $out/material.go and $out/LICENSE"

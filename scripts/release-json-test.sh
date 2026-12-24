#!/usr/bin/env bash
# Tests scripts/release-json.sh against v0.206.174's real SHA256SUMS: the
# file it writes is the one flake.nix reads, with each hash in the SRI form
# `nix hash convert --hash-algo sha256 --to sri` gives (worked out with it
# once, and written here, since check runs where there may be no nix), and
# a SHA256SUMS missing a platform, or a version that is not one, makes
# nothing. Run by mise run check (the scripts-test task).
set -euo pipefail
unset CDPATH

script=$(cd "$(dirname "$0")" && pwd)/release-json.sh
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

failures=0
fail() { echo "FAIL: $*" >&2; failures=$((failures + 1)); }

cat >"$work/SHA256SUMS" <<'EOF'
a80bfe9339ae8eb44df66c2356cddfcd3e439211c3bbbc09916105e5793c773a  mosey-0.206.174-darwin-amd64
76d6e94997d9635786534c41dc4cc336e9bb9e12b091ca01be78b69aa0351a46  mosey-0.206.174-darwin-arm64
886fef46302c5a9aca0c342380374cf69715dadbe12809c438ff75d86f8af831  mosey-0.206.174-linux-amd64
508107c910e81bca09d800cf0b93996c0978d469cabbeae68eb1572b330f9a27  mosey-0.206.174-linux-arm64
EOF

cat >"$work/want.json" <<'EOF'
{
  "version": "0.206.174",
  "assets": {
    "x86_64-linux": {
      "url": "https://github.com/danielbodart/mosey/releases/download/v0.206.174/mosey-0.206.174-linux-amd64",
      "hash": "sha256-iG/vRjAsWprKDDQjgDdM9pcV2tvhKAnEOP912G+K+DE="
    },
    "aarch64-linux": {
      "url": "https://github.com/danielbodart/mosey/releases/download/v0.206.174/mosey-0.206.174-linux-arm64",
      "hash": "sha256-UIEHyRDoG8oJ2ADPC5OZbAl41GnKu+rmjrFXKzMPmic="
    },
    "x86_64-darwin": {
      "url": "https://github.com/danielbodart/mosey/releases/download/v0.206.174/mosey-0.206.174-darwin-amd64",
      "hash": "sha256-qAv+kzmujrRN9mwjVs3fzT5DkhHDu7wJkWEF5Xk8dzo="
    },
    "aarch64-darwin": {
      "url": "https://github.com/danielbodart/mosey/releases/download/v0.206.174/mosey-0.206.174-darwin-arm64",
      "hash": "sha256-dtbpSZfZY1eGU0xB3EzDNum7nhKwkcoBvni2mqA1GkY="
    }
  }
}
EOF

if ! "$script" 0.206.174 "$work/SHA256SUMS" >"$work/got.json"; then
    fail "a release's SHA256SUMS: refused"
elif ! diff -u "$work/want.json" "$work/got.json"; then
    fail "a release's SHA256SUMS: not the release.json flake.nix wants"
fi

grep -v linux-arm64 "$work/SHA256SUMS" >"$work/short"
if "$script" 0.206.174 "$work/short" >/dev/null 2>&1; then
    fail "a SHA256SUMS without linux-arm64: accepted"
fi

if "$script" 0.206.175 "$work/SHA256SUMS" >/dev/null 2>&1; then
    fail "another version's SHA256SUMS: accepted"
fi

if "$script" v0.206.174 "$work/SHA256SUMS" >/dev/null 2>&1; then
    fail "a version with a v: accepted"
fi

# moseygui's line gives a "gui" key, with the SRI hash nix gives for it
# (nix hash convert, worked out once): a release from before moseygui
# has none, as the first case shows.
cp "$work/SHA256SUMS" "$work/gui"
echo '43255f671984c22a73fe6dd97664ec44b2ee7b68667c2e601cfc4fad99e6ccd5  moseygui-0.206.174-linux-amd64' >>"$work/gui"
if ! "$script" 0.206.174 "$work/gui" >"$work/got-gui.json"; then
    fail "a SHA256SUMS with moseygui: refused"
elif ! grep -qF '"gui": {' "$work/got-gui.json" ||
    ! grep -qF '"url": "https://github.com/danielbodart/mosey/releases/download/v0.206.174/moseygui-0.206.174-linux-amd64",' "$work/got-gui.json" ||
    ! grep -qF '"hash": "sha256-QyVfZxmEwipz/m3ZdmTsRLLue2hmfC5gHPxPrZnmzNU="' "$work/got-gui.json"; then
    fail "a SHA256SUMS with moseygui: no gui entry with its URL and hash"
fi
if ! diff <(head -n 19 "$work/want.json") <(head -n 19 "$work/got-gui.json") >/dev/null; then
    fail "a SHA256SUMS with moseygui: the assets changed"
fi

cp "$work/gui" "$work/gui2"
echo '43255f671984c22a73fe6dd97664ec44b2ee7b68667c2e601cfc4fad99e6ccd5  moseygui-0.206.174-linux-amd64' >>"$work/gui2"
if "$script" 0.206.174 "$work/gui2" >/dev/null 2>&1; then
    fail "a SHA256SUMS with moseygui twice: accepted"
fi

# The android/arm64 line gives an "android" key with the SRI hash of
# v0.541.362's real asset (e151b0b5…, as nix hash convert gives it), and
# leaves the assets as they were.
cp "$work/SHA256SUMS" "$work/android"
echo 'e151b0b5dbb5dd0bce454de7f77fbc2e93fc17742d78393e954a62d17548e5cb  mosey-0.206.174-android-arm64' >>"$work/android"
if ! "$script" 0.206.174 "$work/android" >"$work/got-android.json"; then
    fail "a SHA256SUMS with android-arm64: refused"
elif ! grep -qF '"android": {' "$work/got-android.json" ||
    ! grep -qF '"url": "https://github.com/danielbodart/mosey/releases/download/v0.206.174/mosey-0.206.174-android-arm64",' "$work/got-android.json" ||
    ! grep -qF '"hash": "sha256-4VGwtdu13QvORU3n93+8LpP8F3QteDk+lUpi0XVI5cs="' "$work/got-android.json"; then
    fail "a SHA256SUMS with android-arm64: no android entry with its URL and hash"
fi
if ! diff <(head -n 19 "$work/want.json") <(head -n 19 "$work/got-android.json") >/dev/null; then
    fail "a SHA256SUMS with android-arm64: the assets changed"
fi
cp "$work/android" "$work/android2"
echo 'e151b0b5dbb5dd0bce454de7f77fbc2e93fc17742d78393e954a62d17548e5cb  mosey-0.206.174-android-arm64' >>"$work/android2"
if "$script" 0.206.174 "$work/android2" >/dev/null 2>&1; then
    fail "a SHA256SUMS with android-arm64 twice: accepted"
fi

# The windows lines (D10 as amended 2026-12-24) serve no Nix system, so
# release.json is the same with them as without them.
cp "$work/SHA256SUMS" "$work/windows"
# The Windows moseygui (G1 as amended 2026-12-24) serves no Nix system
# either, so it adds no "gui" key.
{
    echo 'afa1950c2ca4bded7e47756db065b349497d66976b06ebf3bb4f207a2e3215d5  mosey-0.206.174-windows-amd64.exe'
    echo '96e97a7ee7a86e7523cd9e462a00626d5c5a46ff557ccc76a1caafabd683a580  mosey-0.206.174-windows-arm64.exe'
    echo '0f4c3a1e8b7d6c5b4a39281706f5e4d3c2b1a0918273645546372819a0b1c2d3  moseygui-0.206.174-windows-amd64.exe'
    echo '1e2d3c4b5a69788796a5b4c3d2e1f00f1e2d3c4b5a69788796a5b4c3d2e1f00f  moseygui-0.206.174-windows-arm64.exe'
} >>"$work/windows"
if ! "$script" 0.206.174 "$work/windows" >"$work/got-windows.json"; then
    fail "a SHA256SUMS with windows lines: refused"
elif ! diff -u "$work/want.json" "$work/got-windows.json"; then
    fail "a SHA256SUMS with windows lines: the release.json changed"
fi

if [ $failures -gt 0 ]; then
    exit 1
fi
echo "release-json: ok"

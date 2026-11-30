#!/usr/bin/env bash
# Runs a command inside a headless sway, with its own Wayland socket under
# a temporary runtime directory, so the spike's windows never open on the
# user's desktop. Vulkan is Mesa's software driver (lavapipe), so the
# harness needs no GPU. WAYLAND_DISPLAY and the harness's tools (wtype,
# grim) are set for the command.
#
# Usage: scripts/headless.sh COMMAND [ARG...]
set -euo pipefail
cd "$(dirname "$0")/.."
b() { nix-build --no-out-link static-libs.nix -A "$1" 2>/dev/null; }
sway=$(b sway) wtype=$(b wtype) grim=$(b grim) vl=$(b vulkan-loader) glvnd=$(b libglvnd)

rt=$(mktemp -d)
chmod 700 "$rt"
cfg="$rt/sway.cfg"
printf 'output HEADLESS-1 resolution 1280x800\ndefault_border none\n' >"$cfg"
cleanup() { kill "$swaypid" 2>/dev/null || true; wait "$swaypid" 2>/dev/null || true; rm -rf "$rt"; }
env -u WAYLAND_DISPLAY -u DISPLAY XDG_RUNTIME_DIR="$rt" \
  WLR_BACKENDS=headless WLR_RENDERER=pixman WLR_LIBINPUT_NO_DEVICES=1 \
  "$sway/bin/sway" -c "$cfg" >"$rt/sway.log" 2>&1 &
swaypid=$!
trap cleanup EXIT
for _ in $(seq 100); do
  sock=$(cd "$rt" && ls wayland-* 2>/dev/null | grep -v lock | head -1 || true)
  [ -n "$sock" ] && break
  sleep 0.05
done
[ -n "$sock" ] || { cat "$rt/sway.log" >&2; echo "sway did not start" >&2; exit 1; }

icd=/run/opengl-driver/share/vulkan/icd.d/lvp_icd.x86_64.json
# A home of its own: moseygui's sessions, logs and state must never mix
# with the user's own mosey sessions.
mkdir -p "$rt/home"
env -u SSH_AUTH_SOCK HOME="$rt/home" XDG_STATE_HOME="$rt/home/.local/state" \
  XDG_CONFIG_HOME="$rt/home/.config" XDG_DATA_HOME="$rt/home/.local/share" \
  XDG_CACHE_HOME="$rt/home/.cache" \
  XDG_RUNTIME_DIR="$rt" WAYLAND_DISPLAY="$sock" \
  VK_ICD_FILENAMES="$icd" LD_LIBRARY_PATH="$vl/lib:$glvnd/lib" __EGL_VENDOR_LIBRARY_DIRS=/run/opengl-driver/share/glvnd/egl_vendor.d \
  PATH="$wtype/bin:$grim/bin:$PATH" "$@"

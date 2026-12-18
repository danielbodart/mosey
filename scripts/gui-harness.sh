#!/usr/bin/env bash
# The headless harness (§3.8 of docs/plans/gui-and-platforms.md): runs a
# command inside a headless sway, so that a window never opens on the
# user's desktop. It checks the real window in CI and for agents.
#
# usage: scripts/gui-harness.sh COMMAND [ARG...]
#
# The command gets:
#   - WAYLAND_DISPLAY: the headless sway, one 1280x800 output.
#   - wtype, grim, swaymsg, and wl-copy and wl-paste (wl-clipboard, a
#     test tool only) on PATH. Also OpenSSH's sshd, ssh-keygen, ssh-agent
#     and ssh-add, for a throwaway sshd on 127.0.0.1.
#   - Its own HOME, XDG_RUNTIME_DIR and XDG state, config, data and cache
#     directories under one temporary directory, so that its mosey
#     sessions never mix with the user's own. SSH_AUTH_SOCK is unset.
#   - HARNESS_DIR: that temporary directory, for the command's own files.
#   - A keyboard on the seat for the whole run (see below).
#   - The windows of moseygui -list floating at fixed places (see below).
#   - A pointer on the seat for the whole run: HARNESS_POINTER is a pipe
#     that takes scripts/vpointer's commands, for example
#     echo "move 100 50" >"$HARNESS_POINTER".
#   - dragsrc (scripts/dragsrc) on PATH: a window that starts a file drag
#     when the pointer presses on it.
#   - uiowner (internal/testkit/uiowner) on PATH: a test owner on a
#     session socket (docs/spec/ui.md §16).
#   - fakegalley (internal/testkit/fakegalley) in HARNESS_DIR/tools: a
#     stand-in for galley that answers the UI grant (ui.md §3.4).
#   - Mesa's software drivers from Nix (llvmpipe for EGL, lavapipe for
#     Vulkan), so it needs no GPU and no graphics libraries on the host.
#
# To type, send all keys of one step in one wtype call, then wait until
# the screen shows the result (MOSEYGUI_SCREEN in cmd/moseygui/main.go).
# scripts/gui-smoke.sh is the example.
#
# At the end, the harness stops every mosey session in its directories
# (HARNESS_MOSEY is the mosey binary for that, by default
# dist/linux-amd64/mosey), then sway, then removes the directory. Its
# exit status is the command's.
set -euo pipefail

root=$(git -C "$(dirname "$0")" rev-parse --show-toplevel)
nixout() { nix-build --no-out-link "$root/nix/gui-build.nix" -A "$1" 2>/dev/null; }
sway=$(nixout sway-unwrapped) wtype=$(nixout wtype) grim=$(nixout grim)
wlclip=$(nixout wl-clipboard) openssh=$(nixout openssh)
mesa=$(nixout mesa) glvnd=$(nixout libglvnd) vulkan=$(nixout vulkan-loader)

dir=$(mktemp -d "${TMPDIR:-/tmp}/gui-harness.XXXXXX")
chmod 700 "$dir"
mkdir -p "$dir/run" "$dir/home" "$dir/tools"
chmod 700 "$dir/run"

# One environment for sway, the command and the clean-up, so that each
# sees the same sessions. env -i: nothing from the user's session (its
# Wayland and X displays, its agent, its runtime directory) leaks in.
harness_env=(
  env -i
  PATH="$dir/tools:$wtype/bin:$grim/bin:$wlclip/bin:$openssh/bin:$sway/bin:$PATH"
  TERM="${TERM:-xterm-256color}" LANG=C.UTF-8
  HOME="$dir/home" USER="${USER:-$(id -un)}"
  XDG_RUNTIME_DIR="$dir/run"
  XDG_STATE_HOME="$dir/home/.local/state" XDG_CONFIG_HOME="$dir/home/.config"
  XDG_DATA_HOME="$dir/home/.local/share" XDG_CACHE_HOME="$dir/home/.cache"
  HARNESS_DIR="$dir"
)

# moseygui loads libEGL.so.1 from the system (G3). These make it Nix's
# glvnd with Mesa's EGL vendor, the same on every host. In headless sway
# with the pixman renderer, EGL on dri2 fails (S8 §3) and Mesa falls back
# to its software path. VK_ICD_FILENAMES is lavapipe for a Vulkan build.
gfx_env=(
  LD_LIBRARY_PATH="$glvnd/lib:$vulkan/lib"
  __EGL_VENDOR_LIBRARY_FILENAMES="$mesa/share/glvnd/egl_vendor.d/50_mesa.json"
  LIBGL_DRIVERS_PATH="$mesa/lib/dri"
  VK_ICD_FILENAMES="$mesa/share/vulkan/icd.d/lvp_icd.x86_64.json"
)

# vpointer (scripts/vpointer) holds the seat's pointer, dragsrc
# (scripts/dragsrc) starts a drag, and uiowner (internal/testkit/uiowner)
# owns surfaces. They are Go with no cgo, built here for this run.
(cd "$root" && mise exec -- go build -o "$dir/vpointer" ./scripts/vpointer &&
  mise exec -- go build -o "$dir/tools/dragsrc" ./scripts/dragsrc &&
  mise exec -- go build -o "$dir/tools/uiowner" ./internal/testkit/uiowner &&
  mise exec -- go build -o "$dir/tools/fakegalley" ./internal/testkit/fakegalley)

swaypid="" holdpid="" pointerpid=""
# shellcheck disable=SC2329 # the EXIT trap calls it
cleanup() {
  # Stop each mosey session the command started. The sessions live under
  # the harness's own directories, so this never reaches the user's.
  local mosey=${HARNESS_MOSEY:-$root/dist/linux-amd64/mosey}
  if [ -x "$mosey" ]; then
    "${harness_env[@]}" "$mosey" -list 2>/dev/null | awk 'NR > 1 { print $1 }' |
      while read -r name; do
        "${harness_env[@]}" "$mosey" -kill "$name" >/dev/null 2>&1 || true
      done
  fi
  if [ -n "$pointerpid" ]; then
    kill "$pointerpid" 2>/dev/null || true
    wait "$pointerpid" 2>/dev/null || true
  fi
  if [ -n "$holdpid" ]; then
    kill "$holdpid" 2>/dev/null || true
    wait "$holdpid" 2>/dev/null || true
  fi
  if [ -n "$swaypid" ]; then
    kill "$swaypid" 2>/dev/null || true
    wait "$swaypid" 2>/dev/null || true
  fi
  rm -rf "$dir"
}
trap cleanup EXIT

# The windows of moseygui -list and of the copy question (app_ids
# mosey.machines, mosey.sessions and mosey.consent, docs/spec/ui.md
# §7.1, §7.4, §11). A user places them with
# window manager rules on their app_ids, and the harness does too: each
# floats at a fixed place, so a window that opens or closes does not
# move it under a click (scripts/gui-smoke.sh).
printf '%s\n' 'output HEADLESS-1 resolution 1280x800' 'default_border none' \
  'xwayland disable' \
  'for_window [app_id="^mosey\.machines$"] floating enable, move position 0 0' \
  'for_window [app_id="^mosey\.sessions$"] floating enable, move position 400 0' \
  'for_window [app_id="^mosey\.consent$"] floating enable, move position 800 0' >"$dir/sway.cfg"
"${harness_env[@]}" WLR_BACKENDS=headless WLR_RENDERER=pixman \
  WLR_LIBINPUT_NO_DEVICES=1 sway -c "$dir/sway.cfg" >"$dir/sway.log" 2>&1 &
swaypid=$!

# Wait until sway answers on its IPC socket: then its Wayland socket is
# up too. This is sway with no wrapper (no dbus-run-session), so
# $swaypid is sway itself, and the socket has its pid in its name.
ipc="$dir/run/sway-ipc.$(id -u).$swaypid.sock"
until [ -S "$ipc" ] && "${harness_env[@]}" SWAYSOCK="$ipc" swaymsg -t get_version >/dev/null 2>&1; do
  if ! kill -0 "$swaypid" 2>/dev/null; then
    cat "$dir/sway.log" >&2
    echo "gui-harness: sway did not start" >&2
    exit 1
  fi
  sleep 0.05
done
display=$(cd "$dir/run" && find . -maxdepth 1 -type s -name 'wayland-*' -printf '%f\n' | head -1)

# The lost keys (GO6, S8 §5.1): headless sway has no keyboard of its own.
# Each wtype call makes a virtual keyboard and removes it at its end, so
# the seat gains and loses its keyboard on each call. A client makes its
# wl_keyboard only when the seat says it has one, and a key that the
# compositor sends before that goes nowhere: the first keys of each call
# were lost, and sway also moved the focus each time. A virtual keyboard
# that lives for the whole run keeps the seat's keyboard fixed, so a
# window has its wl_keyboard from its start. The -s is only a long sleep
# that keeps wtype alive; the harness kills it at the end.
"${harness_env[@]}" WAYLAND_DISPLAY="$display" wtype -s 3600000 &
holdpid=$!
until "${harness_env[@]}" SWAYSOCK="$ipc" swaymsg -t get_seats | grep -Eq '"capabilities": ?[1-9]'; do
  if ! kill -0 "$holdpid" 2>/dev/null; then
    echo "gui-harness: the seat's keyboard did not start" >&2
    exit 1
  fi
  sleep 0.05
done

# The same for the pointer: a virtual pointer that lives for the whole
# run, so that the window has its wl_pointer from its start. vpointer
# reads its commands from the pipe. This shell holds the pipe open for
# reading and writing, so that a writer that ends does not end vpointer's
# input, and a writer never waits for a reader.
mkfifo "$dir/pointer"
exec 3<>"$dir/pointer"
"${harness_env[@]}" WAYLAND_DISPLAY="$display" "$dir/vpointer" <&3 &
pointerpid=$!
until "${harness_env[@]}" SWAYSOCK="$ipc" swaymsg -t get_seats | grep -Eq '"capabilities": ?3'; do
  if ! kill -0 "$pointerpid" 2>/dev/null; then
    echo "gui-harness: the seat's pointer did not start" >&2
    exit 1
  fi
  sleep 0.05
done

status=0
"${harness_env[@]}" "${gfx_env[@]}" SWAYSOCK="$ipc" WAYLAND_DISPLAY="$display" \
  HARNESS_POINTER="$dir/pointer" "$@" 3>&- || status=$?
exit "$status"

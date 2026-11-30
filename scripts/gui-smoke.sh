#!/usr/bin/env bash
# The smoke test of moseygui's real window (§3.8 of
# docs/plans/gui-and-platforms.md), in the headless harness. It opens a
# new local session with /bin/sh, types into the window, and checks what
# the screen shows: a command and its output, and Ctrl+C, a key that the
# window's own key encoder makes (internal/gui/keys). It saves a
# screenshot as OUT/moseygui.png.
#
# usage: scripts/gui-smoke.sh [BIN [OUT]]
#   BIN: the directory with moseygui and the static mosey (G4: moseygui
#        runs the mosey next to it). Default: dist/linux-amd64.
#   OUT: where the screenshot goes. Default: dist/gui-smoke.
#
# Each step waits until the screen shows what it waits for, never for a
# fixed time (GO6). The limit on each wait only ends a failed run.
set -euo pipefail

root=$(git -C "$(dirname "$0")" rev-parse --show-toplevel)
bin=$(realpath "${1:-$root/dist/linux-amd64}")
out=${2:-$root/dist/gui-smoke}
mkdir -p "$out"
out=$(realpath "$out")

# Outside the harness, start it and run this script again inside it.
if [ -z "${HARNESS_DIR:-}" ]; then
  HARNESS_MOSEY="$bin/mosey" exec "$root/scripts/gui-harness.sh" "$0" "$bin" "$out"
fi

screen="$HARNESS_DIR/screen"
log="$out/moseygui.log"

fail() {
  echo "gui-smoke: $*" >&2
  echo "--- screen:" >&2
  cat "$screen" >&2 2>/dev/null || true
  echo "--- moseygui log:" >&2
  cat "$log" >&2 || true
  grim "$out/moseygui.png" 2>/dev/null || true
  exit 1
}

# waitfor DESCRIPTION COMMAND...: run COMMAND until it succeeds.
waitfor() {
  local what=$1 deadline=$((SECONDS + 60))
  shift
  until "$@"; do
    kill -0 "$gui" 2>/dev/null || fail "moseygui ended while it waited for $what"
    [ "$SECONDS" -lt "$deadline" ] || fail "no $what after 60 s"
    sleep 0.05
  done
}

# A prompt is the screen's last line that is not blank, when it ends in
# $ or #: dash, bash and the others all end their default prompt so.
prompt() { [ -f "$screen" ] && grep -v '^$' "$screen" | tail -1 | grep -q '[$#]$'; }
# line TEXT: a line of the screen is TEXT and nothing else.
line() { [ -f "$screen" ] && grep -qxF "$1" "$screen"; }
# shown TEXT: a line of the screen has TEXT in it.
shown() { [ -f "$screen" ] && grep -qF "$1" "$screen"; }

# -predict never: the screen then shows only what the shell wrote, not
# the prediction of it, so each wait sees the shell's own state.
MOSEYGUI_KEYLOG=1 MOSEYGUI_SCREEN="$screen" SHELL=/bin/sh \
  "$bin/moseygui" -predict never -new 2>"$log" &
gui=$!

# ready: moseygui's key log says that a frame has run with the keyboard
# focus on the window and on its input handler. Before that, sway may
# not have focused the window yet, and Gio drops the keys that come in
# the same batch as the focus (GO6, S8 §5.1).
ready() { grep 'keylog: keys ready=' "$log" | tail -1 | grep -q 'ready=true'; }

waitfor "prompt" prompt
waitfor "keyboard focus" ready

# A command and its output, with every key in one wtype call.
n=$RANDOM
wtype "echo hello-$n" -k Return
waitfor "output hello-$n" line "hello-$n"
waitfor "prompt after hello-$n" prompt

# Ctrl+C. The window gets it as a key event, not as text, and moseygui's
# own encoder makes its byte, 0x03. Type a line, wait until the shell
# echoes it, then Ctrl+C: the shell drops the line and shows a new
# prompt. Only then type the next command, because a key typed in the
# same call could reach the shell before it handles the signal.
wtype "echo dropped-$n"
waitfor "echo of dropped-$n" shown "echo dropped-$n"
wtype -M ctrl c -m ctrl
waitfor "prompt after Ctrl+C" sh -c "grep -v '^\$' '$screen' | tail -1 | grep -v 'dropped-$n' | grep -q '[\$#]\$'"
wtype "echo after-$n" -k Return
waitfor "output after-$n" line "after-$n"
if line "dropped-$n"; then
  fail "the shell ran the line that Ctrl+C dropped"
fi

grim "$out/moseygui.png"

# End the session and wait until moseygui ends with it, so that no test
# session stays. (The harness also stops any that does.)
wtype "exit" -k Return
status=0
wait "$gui" || status=$?
[ "$status" -eq 0 ] || fail "moseygui ended with status $status"

# The window must keep the keyboard focus from its first key to its end:
# a focus that moves between wtype calls loses keys (GO6).
if awk '/keylog: key\.Event/ { typed = 1 } typed && /window focused=false/ { lost = 1 } END { exit !lost }' "$log"; then
  fail "the window lost the keyboard focus while keys came"
fi
echo "gui-smoke: ok (hello-$n, Ctrl+C); screenshot in $out/moseygui.png"

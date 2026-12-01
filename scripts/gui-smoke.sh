#!/usr/bin/env bash
# The smoke test of moseygui's real window (§3.8 of
# docs/plans/gui-and-platforms.md), in the headless harness. It opens a
# new local session with /bin/sh, types into the window, and checks what
# the screen shows: a command and its output, and Ctrl+C, a key that the
# window's own key encoder makes (internal/gui/keys). A second session
# checks the kitty keyboard protocol's bytes (§3.5). It saves the
# screenshots as OUT/moseygui.png and OUT/moseygui-kitty.png.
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


# start [VAR=VALUE...]: start moseygui on a new session, with the
# variables in its environment, and wait until it takes keys. Its log is
# $log.
#
# -predict never: the screen then shows only what the shell wrote, not
# the prediction of it, so each wait sees the shell's own state.
# moseygui starts as a background job, so with SIGINT ignored. The
# server gives the shell every signal at its default (GO8), so Ctrl+C
# still stops a command.
start() {
  rm -f "$screen"
  env "$@" MOSEYGUI_KEYLOG=1 MOSEYGUI_SCREEN="$screen" SHELL=/bin/sh \
    "$bin/moseygui" -predict never -new 2>"$log" &
  gui=$!
  waitfor "prompt" prompt
  waitfor "keyboard focus" ready
}

# ready: moseygui's key log says that a frame has run with the keyboard
# focus on the window and on its input handler. Before that, sway may
# not have focused the window yet, and the keys typed then go nowhere.
# (Gio also dropped keys that came with the first focus; the Gio fork
# fixes that, GO7.)
ready() { grep 'keylog: keys ready=' "$log" | tail -1 | grep -q 'ready=true'; }

# finish: end the session and wait until moseygui ends with it, so that
# no test session stays. (The harness also stops any that does.) The
# window must keep the keyboard focus from its first key to its end: a
# focus that moves between wtype calls loses keys (GO6).
finish() {
  wtype "exit" -k Return
  local status=0
  wait "$gui" || status=$?
  [ "$status" -eq 0 ] || fail "moseygui ended with status $status"
  if awk '/keylog: key\.Event/ { typed = 1 } typed && /window focused=false/ { lost = 1 } END { exit !lost }' "$log"; then
    fail "the window lost the keyboard focus while keys came"
  fi
}

n=$RANDOM
log="$out/moseygui.log"
start

# A command and its output, with every key in one wtype call.
wtype "echo hello-$n" -k Return
waitfor "output hello-$n" line "hello-$n"
waitfor "prompt after hello-$n" prompt

# Ctrl+C. The window gets it as a key event, not as text, and moseygui's
# own encoder makes its byte, 0x03. It stops a cat that waits on the
# terminal. The echo shows when the shell has taken the line, and from
# then on the terminal is in its normal mode, so 0x03 is a signal, not a
# byte for cat. Only after the next prompt type the next command: if the
# Ctrl+C did not reach the terminal, cat would get that line and copy it,
# and the line "after-N" would never show alone.
wtype "echo started-$n; cat" -k Return
waitfor "output started-$n" line "started-$n"
wtype -M ctrl c -m ctrl
waitfor "prompt after Ctrl+C" sh -c "grep -v '^\$' '$screen' | tail -1 | grep -v 'started-$n' | grep -q '[\$#]\$'"
wtype "echo after-$n" -k Return
waitfor "output after-$n" line "after-$n"

grim "$out/moseygui.png"
finish

# The kitty keyboard protocol (§3.5), in a second session. The server
# does not pass a program's kitty flags yet, so MOSEYGUI_KITTY sets them
# in the window: 3 is Disambiguate and ReportEvents. Text keys and plain
# Enter stay as they are, so the shell still takes typed commands.
#
# The command puts the terminal in raw mode, says so, and keeps the next
# 25 bytes that the window sends. The keys are Shift+Enter and Ctrl+Enter
# (kitty's CSI 13;2u and CSI 13;5u, which xterm's encoding cannot tell
# from Enter), then Up: its press is CSI A, and its release CSI 1;1:3A.
# Enter's release sends nothing without ReportAllKeys. The shell then
# shows the bytes in hex.
log="$out/moseygui-kitty.log"
start MOSEYGUI_KITTY=3
wtype "stty raw -echo; printf 'kitty-$n\\r\\n'; head -c 25 >$HARNESS_DIR/keys; stty sane; echo got-\$(od -An -tx1 $HARNESS_DIR/keys | tr -d ' \\n')" -k Return
waitfor "output kitty-$n" line "kitty-$n"
wtype -M shift -k Return -m shift -M ctrl -k Return -m ctrl -k Up
want=got-1b5b31333b3275
want+=1b5b31333b3575
want+=1b5b41
want+=1b5b313b313a3341
waitfor "the kitty bytes $want" line "$want"
grim "$out/moseygui-kitty.png"
finish

echo "gui-smoke: ok (hello-$n, Ctrl+C, kitty keys); screenshots in $out"

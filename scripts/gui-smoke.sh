#!/usr/bin/env bash
# The smoke test of moseygui's real window (§3.8 of
# docs/plans/gui-and-platforms.md), in the headless harness. It opens a
# new local session with /bin/sh, types into the window, and checks what
# the screen shows: a command and its output, and Ctrl+C, a key that the
# window's own key encoder makes (internal/gui/keys). A second session
# checks the kitty keyboard protocol's bytes (§3.5), and a third the
# mouse reports (§3.4). It saves the screenshots as OUT/moseygui.png,
# OUT/moseygui-kitty.png and OUT/moseygui-mouse.png.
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
# shiftpid is the wtype that holds Shift in the mouse check. It sleeps
# and does not see sway end, so a failed run stops it here.
shiftpid=""

fail() {
  [ -z "$shiftpid" ] || kill "$shiftpid" 2>/dev/null || true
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

# The mouse (§3.4), in a third session. The command asks for mode 1002
# (presses, releases and drags) in SGR encoding (1006), puts the terminal
# in raw mode, says so, and keeps the bytes that the window sends. The
# pointer comes from vpointer (HARNESS_POINTER), the keys from wtype.
#
# The steps, and what the program gets:
#   - Shift+click at A: nothing. Shift always selects text.
#   - A press at B, a drag to C and a release at C: CSI < 0 ; B M,
#     CSI < 32 ; C M and CSI < 0 ; C m.
#   - The wheel down, then up, at C: CSI < 65 ; C M and CSI < 64 ; C M.
# Then the command turns the mouse off, as a program does when it ends.
# A second command keeps one byte: a click and the wheel now stay in the
# window, so that byte is the key x that comes after them.
log="$out/moseygui-mouse.log"
start
pointer() { echo "$*" >"$HARNESS_POINTER"; }
# pointed TEXT N: the key log has at least N pointer events with TEXT.
pointed() { [ "$(grep -cF "keylog: pointer $1" "$log")" -ge "$2" ]; }
# The cell's size from the key log, to find the cell under a pixel.
size=$(sed -n 's/.*keylog: cell \([0-9.]*\)x\([0-9]*\)$/\1 \2/p' "$log" | head -1)
[ -n "$size" ] || fail "no cell size in the key log"
# cell X Y: the 1-based column and row of pixel (X, Y), as SGR writes
# them.
cell() { awk -v x="$1" -v y="$2" -v s="$size" 'BEGIN { split(s, c, " "); printf "%d;%d", int(x / c[1]) + 1, int(y / c[2]) + 1 }'; }
b=$(cell 100 60) c=$(cell 200 60)
want=$(printf '\033[<0;%sM\033[<32;%sM\033[<0;%sm\033[<65;%sM\033[<64;%sM' "$b" "$c" "$c" "$c" "$c")
wtype "printf '\\033[?1002h\\033[?1006h'; stty raw -echo; printf 'mouse-$n\\r\\n'; head -c ${#want} >$HARNESS_DIR/keys; stty sane; printf '\\033[?1002l\\033[?1006l'; echo got-\$(od -An -tx1 $HARNESS_DIR/keys | tr -d ' \\n')" -k Return
waitfor "output mouse-$n" line "mouse-$n"

# Hold Shift with a wtype of its own. wtype -M sets the modifier with no
# key event, so the window logs no key for it. A pointer event carries
# the modifiers, so move the pointer until a move has Shift.
wtype -M shift -s 600000 &
shiftpid=$!
# mods TEXT: move the pointer by a pixel, and the window's last pointer
# event has the modifiers TEXT. waitfor polls it.
x=40
mods() {
  x=$((81 - x))
  pointer move "$x" 60
  grep -F 'keylog: pointer ' "$log" | tail -1 | grep -qF "mods=$1 "
}
waitfor "Shift down" mods Shift
pointer press left
pointer release left
# vpointer's events and wtype's keys come on two connections, so wait
# until the window has the release before Shift comes up.
waitfor "the Shift+click" pointed 'Release mods=Shift ' 1
# The kill leaves Shift down on that keyboard. A second wtype sets and
# clears it.
kill "$shiftpid"
wait "$shiftpid" 2>/dev/null || true
shiftpid=""
wtype -M shift -m shift
waitfor "Shift up" mods ""

pointer move 100 60
pointer press left
pointer move 200 60
pointer release left
pointer wheel 1
pointer wheel -1
want=got-$(printf '%s' "$want" | od -An -tx1 | tr -d ' \n')
waitfor "the mouse bytes $want" line "$want"
grim "$out/moseygui-mouse.png"

wtype "stty raw -echo; printf 'off-$n\\r\\n'; head -c 1 >$HARNESS_DIR/keys; stty sane; echo off-\$(od -An -tx1 $HARNESS_DIR/keys | tr -d ' \\n')" -k Return
waitfor "output off-$n" line "off-$n"
pointer press left
pointer release left
pointer wheel 1
# As above: the window must have the wheel before the key comes. It is
# the third wheel event of this session.
waitfor "the wheel with the mouse off" pointed 'Scroll ' 3
wtype x
waitfor "only the key x after the mouse went off" line "off-78"
finish

echo "gui-smoke: ok (hello-$n, Ctrl+C, kitty keys, mouse); screenshots in $out"

#!/usr/bin/env bash
# The smoke test of moseygui's real window (§3.8 of
# docs/plans/gui-and-platforms.md), in the headless harness. It opens a
# new local session with /bin/sh, types into the window, and checks what
# the screen shows: a command and its output, and Ctrl+C, a key that the
# window's own key encoder makes (internal/gui/keys). A second session
# checks the kitty keyboard protocol's bytes (terminal.md §5), a third the mouse
# reports (terminal.md §4), a fourth the selection and the primary selection
# (terminal.md §3), a fifth the scrollback, its search and the wheel on the
# alternate screen (terminal.md §2), a sixth Ctrl+Shift+V, the clipboard and
# bracketed paste (terminal.md §3), a seventh the links and the right-click menu
# (G15, terminal.md §6, §3), then a file drop (terminal.md §9), what a
# program asks of the terminal (focus reports, OSC 52, the bell, text
# styles, terminal.md §10), the title bar (terminal.md §1), the states that
# sway sets (G14), Ctrl+Shift+N (terminal.md §7.1), and last the window's
# stack through a jump host, with Ctrl+Shift+N through it (jump.md §14.3,
# §14.4, §7.6), and a test owner's surface in combined and in separate mode
# (docs/spec/ui.md §11, §12, §16) with a FileChooser that the script
# fills as its owner, and the hosts list of moseygui -list
# (ui.md §7.1), the copy question (§7.4), and the passphrase question
# (§7.5), with the align of these own surfaces (B32), and MoseyForwardUI
# refuse and allow (§3.4). It saves the screenshots as OUT/moseygui.png,
# OUT/moseygui-kitty.png, OUT/moseygui-mouse.png, OUT/moseygui-select.png,
# OUT/moseygui-scroll.png, OUT/moseygui-less.png, OUT/moseygui-paste.png,
# OUT/moseygui-links.png, OUT/moseygui-drop.png, OUT/moseygui-styles.png,
# OUT/moseygui-bar.png, OUT/moseygui-handup.png, OUT/moseygui-jump.png,
# OUT/moseygui-surfaces.png, OUT/moseygui-surfaces-focus.png,
# OUT/moseygui-separate-focus.png, OUT/moseygui-hosts.png,
# OUT/moseygui-sessions.png, OUT/moseygui-sessions-new.png,
# OUT/moseygui-sessions-attach.png, OUT/moseygui-consent.png,
# OUT/moseygui-consent-yes.png, OUT/moseygui-consent-list.png,
# OUT/moseygui-passphrase.png, OUT/moseygui-ui-allow.png,
# OUT/moseygui-separate.png, OUT/moseygui-files-shared.png,
# OUT/moseygui-files-open.png,
# OUT/moseygui-files-save.png, OUT/moseygui-placeholder.png, and for the cursor's shapes
# OUT/moseygui-cursor-underline.png, OUT/moseygui-cursor-bar.png and
# OUT/moseygui-cursor-block.png.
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
# and does not see sway end, so a failed run stops it here. copypid is
# the wl-copy that holds the clipboard in the paste check, and dragpid
# the drag source in the file drop check.
shiftpid="" copypid="" dragpid="" drop=""
# sshdpid and agentpid are the throwaway sshd and agent of the jump
# check.
sshdpid="" agentpid=""

# stopssh: stop the throwaway sshd and agent.
stopssh() {
  [ -z "$sshdpid" ] || kill "$sshdpid" 2>/dev/null || true
  [ -z "$agentpid" ] || kill "$agentpid" 2>/dev/null || true
  sshdpid="" agentpid=""
}

fail() {
  # The logs and the screenshot first. A stop below can move the focus,
  # and moseygui logs that too: after it, the log no longer shows the
  # state at the fail.
  echo "gui-smoke: $*" >&2
  echo "--- screen:" >&2
  cat "$screen" >&2 2>/dev/null || true
  echo "--- moseygui's driver log:" >&2
  cat "$log" >&2 || true
  echo "--- moseygui's stderr:" >&2
  cat "$log.stderr" >&2 || true
  grim "$out/moseygui.png" 2>/dev/null || true
  stopssh
  [ -z "$shiftpid" ] || kill "$shiftpid" 2>/dev/null || true
  [ -z "$copypid" ] || kill "$copypid" 2>/dev/null || true
  [ -z "$dragpid" ] || kill "$dragpid" 2>/dev/null || true
  [ -z "$drop" ] || rm -rf "$drop"
  exit 1
}

# The driver (docs/spec/driver.md): each moseygui runs with
# MOSEYGUI_DRIVER=1, and the checks read it through its socket. record
# starts a reader of the moseygui $gui: it writes the driver's event log,
# the key log, to $log, and the newest screen to $screen. The log holds
# every line from the moseygui's start, also when the reader connects
# late. moseygui's own stderr is $log.stderr. follow PID adds the log and
# the screen of another moseygui, such as a new window, to the same
# files. waitgui waits until moseygui $gui ends and its reader has the
# whole log.
recpid=""
record() {
  : >"$log"
  "$bin/moseygui" -driver -pid "$gui" events -screen "$screen" >>"$log" 2>&1 &
  recpid=$!
}
follow() { "$bin/moseygui" -driver -pid "$1" events -screen "$screen" >>"$log" 2>&1 & }
waitgui() {
  local status=0
  wait "$gui" || status=$?
  [ -z "$recpid" ] || wait "$recpid" || true
  return "$status"
}
# drv COMMAND...: a driver command to moseygui $gui (moseygui -driver).
drv() { "$bin/moseygui" -driver -pid "$gui" "$@"; }
# ownalign ID NAME: fail unless each Row of mosey's own surface ID in
# $gui centres its children across and each Column and List puts them at
# its start. The default of align is stretch (B32), so mosey's own
# surfaces set these values, which keep the look of before B32. The tree
# is OUT/moseygui-align-NAME.json; the screenshot of each surface shows
# the look.
ownalign() {
  drv tree -window "$1" >"$out/moseygui-align-$2.json" || fail "the driver gave no tree of the $2 surface"
  local seen
  seen=$(jq -r '[.. | objects | select(.kind? == "Row" or .kind? == "Column" or .kind? == "List") | "\(.kind)=\(.align)"] | unique | join(" ")' "$out/moseygui-align-$2.json")
  case " $seen " in *" Row=center "* | *" Column=start "* | *" List=start "*) ;; *) fail "the $2 surface has no Row, Column or List: $seen" ;; esac
  for a in $seen; do
    case $a in Row=center | Column=start | List=start) ;; *) fail "the $2 surface aligns $a, not as before B32: $seen" ;; esac
  done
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
# clipboard TEXT and primary TEXT: the clipboard, or the primary
# selection, holds TEXT and nothing else. wl-paste (wl-clipboard) is a
# test tool of the harness only.
clipboard() { [ "$(wl-paste -n 2>/dev/null)" = "$1" ]; }
primary() { [ "$(wl-paste -p -n 2>/dev/null)" = "$1" ]; }

# barh: the title bar's height in pixels, from the key log. moseygui
# draws its own bar above the cells (cmd/moseygui/bar.go).
barh() { sed -n 's/.*bar height=\([0-9]*\)$/\1/p' "$log" | tail -1; }
# side: the margin left and right of the cells in pixels, from the key
# log (cmd/moseygui/window.go).
side() { sed -n 's/.*side margin=\([0-9]*\)$/\1/p' "$log" | tail -1; }
# pointer COMMAND: a command for vpointer. The checks give each position
# from the top left of the cells, so a move goes right by the side
# margin and down by the bar's height. rawpointer gives the position on
# the output as it is.
pointer() {
  # shellcheck disable=SC2048,SC2086 # "move X Y" can come as one word
  set -- $*
  if [ "$1" = move ]; then
    set -- move $(($2 + $(side))) $(($3 + $(barh)))
  fi
  rawpointer "$@"
}
rawpointer() { echo "$*" >"$HARNESS_POINTER"; }


# start [VAR=VALUE...]: start moseygui on a new session, with the
# variables in its environment, and wait until it takes keys. Its log is
# $log.
#
# -predict never: the screen then shows only what the shell wrote, not
# the prediction of it, so each wait sees the shell's own state.
# moseygui starts as a background job, so with SIGINT ignored. The
# server gives the shell every signal at its default (GO8), so Ctrl+C
# still stops a command.
# start runs moseygui in a new session, named guisession when that is
# set (the sessions list's check finds the window's own row by it).
start() {
  rm -f "$screen"
  local sess=(-new)
  [ -n "${guisession:-}" ] && sess=(-s "$guisession")
  env "$@" MOSEYGUI_DRIVER=1 SHELL=/bin/sh \
    "$bin/moseygui" -predict never "${sess[@]}" 2>"$log.stderr" &
  gui=$!
record
  waitfor "prompt" prompt
  waitfor "keyboard focus" ready
  # The driver's wait blocks until the line comes: no poll.
  drv wait 'bar height=' >/dev/null || fail "no title bar"
}

# ready: moseygui's key log says that a frame has run with the keyboard
# focus on the window and on its input handler. Before that, sway may
# not have focused the window yet, and the keys typed then go nowhere.
# (Gio also dropped keys that came with the first focus; the Gio fork
# fixes that, GO7.)
ready() { grep 'keys ready=' "$log" | tail -1 | grep -q 'ready=true'; }

# nochars: the key log $log names no character key and holds no typed
# text: a key may be a character of a password (ui.md §5.6), also in the
# terminal while a program has echo off.
nochars() {
  if grep -E 'key\.Event \{Name:[!-~] |key\.EditEvent .' "$log"; then fail "the key log names a typed character"; fi
}

# finish: end the session and wait until moseygui ends with it, so that
# no test session stays. (The harness also stops any that does.) The
# window must keep the keyboard focus from its first key to its end: a
# focus that moves between wtype calls loses keys (GO6).
finish() {
  wtype "exit" -k Return
  local status=0
  waitgui || status=$?
  [ "$status" -eq 0 ] || fail "moseygui ended with status $status"
  nochars
  if awk '/key\.Event/ { typed = 1 } typed && /window focused=false/ { lost = 1 } END { exit !lost }' "$log"; then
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

# The harness starts moseygui with no COLORTERM (env -i), as a desktop
# launcher does. The server still gives the shell COLORTERM=truecolor,
# because its emulator keeps full RGB and moseygui draws it as it is
# (server.md §2.5; theme.Cell's test checks the drawn colour).
wtype "echo colorterm-\$COLORTERM" -k Return
waitfor "the shell's COLORTERM=truecolor" line "colorterm-truecolor"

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

# Font zoom (terminal.md §8.1). The window keeps its size, so two steps in
# (Ctrl+=) leave fewer columns, and the shell's own `stty size` says so: the
# new size reached the session. Ctrl+0 then gives back the first size. The
# shell prints each size on a line of its own, "size-N-ROWSxCOLS".
size() { sed -n "s/^size-$1-\([0-9]*x[0-9]*\)\$/\1/p" "$screen" | tail -1; }
sized() { [ -n "$(size "$1")" ]; }
wtype "echo size-1-\$(stty size | tr ' ' x)" -k Return
waitfor "the size before the zoom" sized 1
first=$(size 1)
wtype -M ctrl -k equal -k equal -m ctrl
waitfor "the zoom of 1.2" grep -q 'zoom scale=1.2$' "$log"
wtype "echo size-2-\$(stty size | tr ' ' x)" -k Return
waitfor "the size after the zoom" sized 2
[ "$(size 2 | cut -dx -f2)" -lt "${first#*x}" ] ||
  fail "the zoom left $(size 2), not fewer columns than $first"
grim "$out/moseygui-zoom.png"
wtype -M ctrl 0 -m ctrl
waitfor "the zoom back to 1" grep -q 'zoom scale=1$' "$log"
wtype "echo size-3-\$(stty size | tr ' ' x)" -k Return
waitfor "the size after Ctrl+0" sized 3
[ "$(size 3)" = "$first" ] || fail "Ctrl+0 gave $(size 3), not $first"

# The driver (docs/spec/driver.md). It types and presses keys through
# the window's own key handler, and its screen and tree say what the
# window shows. Its screenshot is drawn in the process, from the frame's
# own ops. The tree is OUT/moseygui-tree.json.
drv type "echo driver-$n" || fail "the driver did not type"
drv key Enter || fail "the driver did not press Enter"
waitfor "the driver's command's output" line "driver-$n"
# The rows go to a variable first: grep -q stops at its first match, and
# under pipefail a pipe into it failed when the driver wrote after it.
shown=$(drv screen) || fail "the driver gave no screen"
grep -qxF "driver-$n" <<<"$shown" || fail "the driver's screen does not show driver-$n: $shown"
drv tree >"$out/moseygui-tree.json" || fail "the driver gave no tree"
[ "$(jq -r '.windows[0].name' "$out/moseygui-tree.json")" = main ] &&
  [ "$(jq -r '.windows[0].terminal.cols' "$out/moseygui-tree.json")" -gt 0 ] &&
  [ "$(jq -r '.windows[0].bar.height' "$out/moseygui-tree.json")" -eq "$(barh)" ] ||
  fail "the driver's tree is not the window's: $(cat "$out/moseygui-tree.json")"
drv screenshot "$out/moseygui-driver.png" || fail "the driver gave no screenshot"
[ "$(head -c 8 "$out/moseygui-driver.png" | od -An -tx1 | tr -d ' \n')" = 89504e470d0a1a0a ] ||
  fail "the driver's screenshot is not a PNG"

grim "$out/moseygui.png"
finish

# The kitty keyboard protocol (terminal.md §5), in a second session. The command
# pushes the kitty flags 3 (Disambiguate and ReportEvents) as a program
# does. The server's emulator sends them to the window in Modes (G17), so
# this checks the whole path, not the window alone. Text keys and plain
# Enter stay as they are, so the shell still takes typed commands.
#
# The command puts the terminal in raw mode, says so, and keeps the next
# 63 bytes that the window sends. The keys are Shift+Enter and Ctrl+Enter
# (kitty's CSI 13;2u and CSI 13;5u, which xterm's encoding cannot tell
# from Enter), then Up: its press is CSI A, and its release CSI 1;1:3A.
# Enter's release sends nothing without ReportAllKeys. Then Ctrl+a with
# Caps Lock on: CSI 97;69u and its release CSI 97;69:3u, with the lock's
# bit 64. The Gio fork gives Caps Lock (G14 (6)), and wtype sends it as a
# locked modifier. Then the keypad's 1: kitty's own code, CSI 57400u, and
# its release CSI 57400;1:3u. The fork marks keypad keys (G14 (7)). The
# shell then shows the bytes in hex.
log="$out/moseygui-kitty.log"
start
wtype "printf '\\033[>3u'; stty raw -echo; printf 'kitty-$n\\r\\n'; head -c 63 >$HARNESS_DIR/keys; stty sane; printf '\\033[<u'; echo got-\$(od -An -tx1 $HARNESS_DIR/keys | tr -d ' \\n')" -k Return
waitfor "output kitty-$n" line "kitty-$n"
wtype -M shift -k Return -m shift -M ctrl -k Return -m ctrl -k Up \
  -M capslock -M ctrl -k a -m ctrl -m capslock -k KP_1
want=got-1b5b31333b3275
want+=1b5b31333b3575
want+=1b5b41
want+=1b5b313b313a3341
want+=1b5b39373b363975
want+=1b5b39373b36393a3375
want+=1b5b353734303075
want+=1b5b35373430303b313a3375
waitfor "the kitty bytes $want" line "$want"
grim "$out/moseygui-kitty.png"
finish

# The mouse (terminal.md §4), in a third session. The command asks for mode 1002
# (presses, releases and drags) in SGR encoding (1006), puts the terminal
# in raw mode, says so, and keeps the bytes that the window sends. The
# pointer comes from vpointer (HARNESS_POINTER), the keys from wtype.
#
# The steps, and what the program gets:
#   - A Shift+drag on the line mouse-N: nothing. Shift always selects
#     text, and the window puts that text in the primary selection.
#   - A press at B, a drag to C and a release at C: CSI < 0 ; B M,
#     CSI < 32 ; C M and CSI < 0 ; C m.
#   - The wheel down, then up, at C: CSI < 65 ; C M and CSI < 64 ; C M.
#     Then the same with GNOME's notch, an axis value of 10 and not
#     sway's 15: one notch is still one button (terminal.md §2).
# Then the command turns the mouse off, as a program does when it ends.
# A second command keeps one byte: a click and the wheel now stay in the
# window, so that byte is the key x that comes after them.
log="$out/moseygui-mouse.log"
start
# pointed TEXT N: the key log has at least N pointer events with TEXT.
pointed() { [ "$(grep -cF "pointer $1" "$log")" -ge "$2" ]; }
# The cell's size from the key log, to find the cell under a pixel.
size=$(sed -n 's/.*cell \([0-9.]*\)x\([0-9]*\)$/\1 \2/p' "$log" | head -1)
[ -n "$size" ] || fail "no cell size in the key log"
# cell X Y: the 1-based column and row of pixel (X, Y), as SGR writes
# them.
cell() { awk -v x="$1" -v y="$2" -v s="$size" 'BEGIN { split(s, c, " "); printf "%d;%d", int(x / c[1]) + 1, int(y / c[2]) + 1 }'; }
b=$(cell 100 60) c=$(cell 200 60)
want=$(printf '\033[<0;%sM\033[<32;%sM\033[<0;%sm\033[<65;%sM\033[<64;%sM\033[<65;%sM\033[<64;%sM' "$b" "$c" "$c" "$c" "$c" "$c" "$c")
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
  grep -F 'pointer ' "$log" | tail -1 | grep -qF "mods=$1 "
}
waitfor "Shift down" mods Shift
# The drag is on the row of the line mouse-N, so it selects text.
top=$(grep -nxF "mouse-$n" "$screen" | head -1 | cut -d: -f1)
top=$(awk -v r="$top" -v s="$size" 'BEGIN { split(s, c, " "); printf "%d", (r - 0.5) * c[2] }')
pointer move 2 "$top"
pointer press left
pointer move 40 "$top"
pointer release left
# vpointer's events and wtype's keys come on two connections, so wait
# until the window has the release before Shift comes up.
waitfor "the Shift+drag" pointed 'Release mods=Shift ' 1
waitfor "the Shift+drag's primary selection" grep -q 'primary bytes=[1-9]' "$log"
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
pointer wheel 1 10
pointer wheel -1 10
want=$(printf '%s' "$want" | od -An -tx1 | tr -d ' \n')
# The line got-HEX is wider than the window, so read the bytes from the
# file, then wait for the prompt: the terminal must be out of raw mode
# before the next keys.
kept() { [ "$(od -An -tx1 "$HARNESS_DIR/keys" 2>/dev/null | tr -d ' \n')" = "$1" ]; }
waitfor "the mouse bytes $want" kept "$want"
waitfor "the prompt after the mouse bytes" prompt
grim "$out/moseygui-mouse.png"

wtype "stty raw -echo; printf 'off-$n\\r\\n'; head -c 1 >$HARNESS_DIR/keys; stty sane; echo off-\$(od -An -tx1 $HARNESS_DIR/keys | tr -d ' \\n')" -k Return
waitfor "output off-$n" line "off-$n"
pointer press left
pointer release left
pointer wheel 1
# As above: the window must have the wheel before the key comes. It is
# the fifth wheel event of this session.
waitfor "the wheel with the mouse off" pointed 'Scroll ' 5
wtype x
waitfor "only the key x after the mouse went off" line "off-78"
finish

# The selection (terminal.md §3), in a fourth session. A double-click selects a
# word, a triple-click a line, and a drag the cells it covers. Each new
# selection goes to the primary selection. A middle-click pastes it
# after a typed "echo NAME-", so the output line NAME-TEXT shows that
# the selection held TEXT. wl-paste reads the primary selection too.
# A selection must not change the clipboard (terminal.md §3): it stays empty
# until Ctrl+Shift+C copies, and then it holds exactly the selected text.
log="$out/moseygui-select.log"
start
size=$(sed -n 's/.*cell \([0-9.]*\)x\([0-9]*\)$/\1 \2/p' "$log" | head -1)
[ -n "$size" ] || fail "no cell size in the key log"
# at COL ROW: move the pointer to the middle of that 0-based cell.
at() {
  local xy
  xy=$(awk -v x="$1" -v y="$2" -v s="$size" 'BEGIN { split(s, c, " "); printf "%d %d", (x + 0.5) * c[1], (y + 0.5) * c[2] }')
  pointer move "$xy"
}
# click N: N clicks at the pointer, fast enough for one click series.
click() {
  local i
  for ((i = 0; i < $1; i++)); do
    pointer press left
    pointer release left
  done
}
# row TEXT: the 0-based row of the screen line that is TEXT.
row() { grep -nxF "$1" "$screen" | head -1 | cut -d: -f1 | awk '{ print $1 - 1 }'; }
# counted RE N: the key log has at least N lines that match RE.
counted() { [ "$(grep -c "$1" "$log")" -ge "$2" ]; }
# typed TEXT: the last line that is not blank ends in TEXT.
typed() { grep -v '^$' "$screen" | tail -1 | grep -q -- "$1\$"; }
# pastes NAME TEXT N: type "echo NAME-", middle-click, and press Enter.
# The output line is then NAME-TEXT. N is the count of pastes so far:
# Enter goes only after the window has sent the paste.
pastes() {
  wtype "echo $1-"
  waitfor "the typed echo $1-" typed "echo $1-"
  pointer press middle
  pointer release middle
  waitfor "paste $3" counted 'paste bytes=' "$3"
  wtype -k Return
  waitfor "output $1-$2" line "$1-$2"
  waitfor "prompt after $1-$2" prompt
}
word="pick-$n-one" text="pick-$n-one two-$n"
wtype "echo $text" -k Return
waitfor "output $text" line "$text"
waitfor "prompt after $text" prompt
y=$(row "$text")
[ -n "$y" ] || fail "no row with $text"

# The word: a double-click on its third cell. The dashes are word
# characters (selection.DefaultWordChars).
at 2 "$y"
click 2
waitfor "the double-click's primary selection" counted "primary bytes=${#word}$" 1
waitfor "$word in the primary selection" primary "$word"
pastes word "$word" 1

# The line: a triple-click on its first cell.
at 0 "$y"
click 3
waitfor "the triple-click's primary selection" counted "primary bytes=${#text}$" 1
pastes line "$text" 2

# The cells: a drag over the first four.
at 0 "$y"
pointer press left
at 3 "$y"
pointer release left
waitfor "the drag's primary selection" counted 'primary bytes=4$' 1
waitfor "pick in the primary selection" primary pick
pastes drag pick 3
grim "$out/moseygui-select.png"
! wl-paste -n >/dev/null 2>&1 || fail "a selection changed the clipboard to $(wl-paste -n)"

# Ctrl+Shift+C copies the four cells. The program does not get the key.
wtype -M ctrl -M shift c -m shift -m ctrl
waitfor "the copy of the selection" counted 'copy bytes=4$' 1
waitfor "pick in the clipboard" clipboard pick

# A line longer than the window wraps. A triple-click on its first row
# selects the whole line, with no line feed at the wraps (terminal.md §3)
# [D: Dan, 2026-12-29]. printf writes it, so the typed command does not
# start a row with it.
long="wrap-$n-$(printf '%0300d' 0)"
wtype "printf 'wrap-$n-%0300d\\n' 0" -k Return
waitfor "the long line's first row" grep -q "^wrap-$n-0" "$screen"
waitfor "prompt after the long line" prompt
y=$(grep -n "^wrap-$n-0" "$screen" | head -1 | cut -d: -f1 | awk '{ print $1 - 1 }')
at 0 "$y"
click 3
waitfor "the wrapped line's primary selection" counted "primary bytes=${#long}$" 1
# moseygui logs the line before the frame sends the selection to sway,
# so wl-paste can still get the one before it, as for pick above.
waitfor "the whole wrapped line in the primary selection" primary "$long"
finish

# The scrollback (terminal.md §2), in a fifth session. A loop prints row-1 to
# row-300, with needle-50, needle-150 and needle-250 after the rows of
# those numbers, so most of it goes into the window's own history. The
# key log says where the view is ("view offset=N top=TEXT") and what the
# search found ("find text=... row=TEXT at=N/M wrapped=BOOL"). The typed
# loop writes nee''dle, so that its own line holds no match.
#   - Shift+Page Up and Page Down, the wheel and the touchpad scroll,
#     as in GNOME Console. A swipe ends in a glide.
#   - A double-click on the view's top row, a history row, selects its
#     word, and a middle-click pastes it.
#   - Ctrl+Shift+F and "needle-" find the newest match, 1 of 3. Enter
#     goes to older matches, and at the oldest wraps round to the newest.
#     Shift+Enter goes to newer ones, and at the newest wraps round to
#     the oldest. Esc closes the search.
#   - A key for the program puts the view back at the bottom.
log="$out/moseygui-scroll.log"
start
size=$(sed -n 's/.*cell \([0-9.]*\)x\([0-9]*\)$/\1 \2/p' "$log" | head -1)
[ -n "$size" ] || fail "no cell size in the key log"
# viewed RE: the key log's last view line matches RE.
viewed() { grep 'view ' "$log" | tail -1 | grep -q -- "$1"; }
# found TEXT ROW: the key log's last search line says that the search for
# TEXT shows a match on the row ROW.
found() { grep 'find ' "$log" | tail -1 | grep -qF "find text=\"$1\" found=true match=true row=\"$2\" "; }
# foundat ROW N WRAPPED: the key log's last search line shows the match on
# ROW, as number N of 3, and says whether the step wrapped round.
foundat() { grep 'find ' "$log" | tail -1 | grep -qF "row=\"$1\" at=$2/3 wrapped=$3"; }
wtype "i=1; while [ \$i -le 300 ]; do echo row-\$i; [ \$((i % 100)) = 50 ] && echo nee''dle-\$i; i=\$((i + 1)); done" -k Return
waitfor "output row-300" line "row-300"
waitfor "prompt after row-300" prompt
rows=$(wc -l <"$screen")

wtype -M shift -k Prior -m shift
waitfor "a page up" viewed "offset=$rows "
wtype -M shift -k Next -m shift
waitfor "a page down" viewed 'offset=0 '
# One notch of the wheel moves the page's height to the power of 2/3,
# in pixels, as GNOME Console's (terminal.md §2). The view may rest between rows:
# notch is the view's place after one notch up, as the key log writes
# it.
notch=$(awk -v r="$rows" -v s="$size" 'BEGIN {
  split(s, c, " "); h = c[2]; p = (r * h) ^ (2 / 3); o = int(p / h)
  sub_ = int(p - o * h + 0.5); if (sub_ > h - 1) sub_ = h - 1
  printf "offset=%d sub=%d ", o, sub_ }')
pointer move 100 100
pointer wheel -1
waitfor "the wheel up ($notch)" viewed "$notch"
pointer wheel 1
waitfor "the wheel down" viewed 'offset=0 sub=0 '
# GNOME's notch, an axis value of 10 and not sway's 15, moves as far.
pointer wheel -1 10
waitfor "GNOME's notch up ($notch)" viewed "$notch"
pointer wheel 1 10
waitfor "GNOME's notch down" viewed 'offset=0 sub=0 '

# A swipe on the touchpad, 200 up over 100 ms (terminal.md §2). The view follows
# the fingers at 2.5 times their distance, 500 pixels. When they leave,
# it glides on at their speed, 2.5 × 2000 = 5000 pixels a second, and
# slows by GTK's friction of 4 a second: a further 5000/4 = 1250 pixels,
# so it rests 1750 pixels up. The key log says where it ended, and in
# how many frames: a glide that jumped in one frame would not be one.
# glided N: the key log has N glide ends.
glided() { [ "$(grep -c 'glide end ' "$log")" -ge "$1" ]; }
# rested: the view's place in pixels at the last glide's end, and the
# frames it took.
rested() {
  grep 'glide end ' "$log" | tail -1 | awk -v s="$size" '{
    split(s, c, " "); for (i = 1; i <= NF; i++) { split($i, kv, "="); v[kv[1]] = kv[2] }
    printf "%d %d", v["offset"] * c[2] + v["sub"], v["frames"] }'
}
pointer swipe -200 100
waitfor "the swipe's glide" glided 1
grep 'glide start ' "$log" | tail -1 | grep -q 'speed=5000.000$' ||
  fail "the glide did not start at 5000 pixels a second: $(grep 'glide start ' "$log" | tail -1)"
read -r px frames <<<"$(rested)"
[ "$px" -eq 1750 ] || fail "the glide rested $px pixels up, want 1750"
[ "$frames" -gt 1 ] || fail "the glide took $frames frames"
echo "gui-smoke: the glide took $frames frames; $(grep 'glide end ' "$log" | tail -1 | sed 's/.*frames=[0-9]* //')"
# A fast swipe down glides back, and stops at the screen.
pointer swipe 2000 100
waitfor "the glide back down" glided 2
viewed 'offset=0 sub=0 ' || fail "the glide down did not stop at the screen"

# Two pages up, the top row is far back in the history.
wtype -M shift -k Prior -k Prior -m shift
waitfor "two pages up" viewed "offset=$((2 * rows)) "
top=$(grep 'view ' "$log" | tail -1 | sed -n 's/.* top="\([a-z]*-[0-9]*\)"$/\1/p')
[ -n "$top" ] || fail "the top row of the view is not one of the loop's rows"
at 2 0
click 2
waitfor "the history row's primary selection" counted "primary bytes=${#top}$" 1
pastes history "$top" 1

wtype -M ctrl -M shift f -m shift -m ctrl
waitfor "the search open" counted 'find open$' 1
wtype "needle-"
waitfor "the newest match" found needle- needle-250
waitfor "the newest match as 1 of 3" foundat needle-250 1 false
wtype -k Return
waitfor "an older match" foundat needle-150 2 false
wtype -k Return
waitfor "the oldest match" foundat needle-50 3 false
waitfor "the view on needle-50" viewed 'offset=[1-9]'
wtype -k Return
waitfor "the wrap from the oldest to the newest" foundat needle-250 1 true
wtype -M shift -k Return -m shift
waitfor "the wrap from the newest to the oldest" foundat needle-50 3 true
wtype -M shift -k Return -m shift
waitfor "a newer match" foundat needle-150 2 false
grim "$out/moseygui-scroll.png"
wtype -k Escape
waitfor "the search closed" counted 'find closed$' 1
viewed 'offset=0 ' && fail "the view went to the bottom before a key came"
# A space for the shell: it puts the view back at the bottom. The next
# command then follows the space.
wtype " "
waitfor "the view back at the bottom" viewed 'offset=0 '

# The wheel on the alternate screen (terminal.md §2). less shows a file of
# numbered lines on the alternate screen, with no mouse reports, and
# sets DECCKM. One wheel notch down is three Down keys (SS3 B), so the
# top line goes from line-1 to line-4. A notch up brings it back. The
# alternate screen has no history, so the view stays at the bottom.
seq -f 'line-%g' 1 500 >"$HARNESS_DIR/lines"
# top TEXT: the screen's first line is TEXT.
top() { [ -f "$screen" ] && [ "$(head -1 "$screen")" = "$1" ]; }
wtype "less $HARNESS_DIR/lines" -k Return
waitfor "less on line-1" top line-1
pointer move 100 100
pointer wheel 1
waitfor "the wheel's keys" counted 'wheel keys steps=1$' 1
waitfor "less three lines down" top line-4
pointer wheel -1
waitfor "less three lines up" top line-1
viewed 'offset=0 ' || fail "the wheel on the alternate screen moved the view"
grim "$out/moseygui-less.png"
wtype q
waitfor "prompt after less" prompt
# Mode 1007 reset (Dan, 2026-12-27): a notch on the alternate screen
# sends no key. The key log says so for the notch, the count of wheel
# keys stays, and less stays on line-1. printf sets 1007 again after.
keys=$(grep -c 'wheel keys steps=' "$log")
wtype "printf '\\033[?1007l'; less $HARNESS_DIR/lines; printf '\\033[?1007h'" -k Return
waitfor "less on line-1 with 1007 reset" top line-1
pointer wheel 1
waitfor "a notch that does nothing" counted 'wheel on the alternate screen: nothing$' 1
[ "$(grep -c 'wheel keys steps=' "$log")" = "$keys" ] || fail "the wheel sent keys with 1007 reset"
top line-1 || fail "less moved with 1007 reset"
wtype q
waitfor "prompt after less with 1007 reset" prompt
finish

# The paste (terminal.md §3), in a sixth session. A double-click selects a word,
# and Ctrl+Shift+C copies it to the clipboard. Ctrl+Shift+V pastes it
# after a typed "echo pasted-", so the output line pasted-WORD shows that
# the paste held WORD, and that no key of the shortcut went to the
# shell. Then a command asks for bracketed paste (mode 2004) and keeps
# the bytes of the next paste: the word between ESC[200~ and ESC[201~.
#   - wl-paste reads the clipboard after the copy. A second selection
#     then fills the primary selection, and the clipboard keeps the word.
#   - Another program (wl-copy) puts text in the clipboard, and
#     Ctrl+Shift+V pastes that text.
log="$out/moseygui-paste.log"
start
size=$(sed -n 's/.*cell \([0-9.]*\)x\([0-9]*\)$/\1 \2/p' "$log" | head -1)
[ -n "$size" ] || fail "no cell size in the key log"
word="clip-$n"
wtype "echo $word" -k Return
waitfor "output $word" line "$word"
waitfor "prompt after $word" prompt
y=$(row "$word")
[ -n "$y" ] || fail "no row with $word"
at 2 "$y"
click 2
waitfor "the double-click's primary selection" counted "primary bytes=${#word}$" 1
wtype -M ctrl -M shift c -m shift -m ctrl
waitfor "the copy of $word" counted "copy bytes=${#word}$" 1
waitfor "$word in the clipboard" clipboard "$word"

wtype "echo pasted-"
waitfor "the typed echo pasted-" typed "echo pasted-"
wtype -M ctrl -M shift v -m shift -m ctrl
waitfor "the clipboard paste" counted 'paste bytes=' 1
wtype -k Return
waitfor "output pasted-$word" line "pasted-$word"
waitfor "prompt after pasted-$word" prompt
# A double-click on the output line selects it. It goes to the primary
# selection, and the clipboard keeps the word: a middle-click paste must
# not disturb the clipboard (Dan, terminal.md §3).
y=$(row "pasted-$word")
[ -n "$y" ] || fail "no row with pasted-$word"
at 2 "$y"
click 2
waitfor "pasted-$word in the primary selection" primary "pasted-$word"
clipboard "$word" || fail "a selection changed the clipboard to $(wl-paste -n)"

want=$(printf '\033[200~%s\033[201~' "$word")
wtype "printf '\\033[?2004h'; stty raw -echo; printf 'bracketed-$n\\r\\n'; head -c ${#want} >$HARNESS_DIR/keys; stty sane; printf '\\033[?2004l'; echo got-\$(od -An -tx1 $HARNESS_DIR/keys | tr -d ' \\n')" -k Return
# The shell sets mode 2004 before it writes bracketed-N, and the window
# takes each screen before it writes the screen file. Thus when the line
# shows, the window knows the mode.
waitfor "output bracketed-$n" line "bracketed-$n"
wtype -M ctrl -M shift v -m shift -m ctrl
want=got-$(printf '%s' "$want" | od -An -tx1 | tr -d ' \n')
waitfor "the bracketed paste $want" line "$want"
grim "$out/moseygui-paste.png"

# Text from another program. wl-copy stays in the foreground, so that
# this script can stop it.
other="other-$n"
wl-copy --foreground "$other" &
copypid=$!
waitfor "$other in the clipboard" clipboard "$other"
wtype "echo from-"
waitfor "the typed echo from-" typed "echo from-"
wtype -M ctrl -M shift v -m shift -m ctrl
waitfor "the paste of $other" typed "echo from-$other"
wtype -k Return
waitfor "output from-$other" line "from-$other"
kill "$copypid" 2>/dev/null || true
wait "$copypid" 2>/dev/null || true
copypid=""
finish


# The links (G15, terminal.md §6) and the right-click menu (terminal.md §3),
# in a seventh session. A stand-in xdg-open on PATH writes the count of its
# arguments and the arguments to a file, so the harness sees what the window
# opens, and that the URL is one argument. A script prints three lines:
#   - plain text with a URL in it, "see https://plain.example/a-N).";
#   - an OSC 8 link to https://osc8.example/b-N on the text osc8-text-N;
#   - an OSC 8 link to a mailto: URL on the text mail-text-N. The screen
#     keeps it, but G15 opens only http and https.
# The key log says which link the pointer is on ("link hover url=...")
# and where the menu shows ("menu open items=... at X,Y size WxH pad P
# row R").
#   - The pointer on each line shows its link, and no link on the third.
#   - A Ctrl+click on the plain URL opens it without the ")." after it.
#     A Ctrl+click on the mailto: link opens nothing. A Ctrl+click on the
#     OSC 8 text opens its link.
#   - A right-click on the OSC 8 link shows Copy, Paste and Open link,
#     and Open link opens it. A right-click off a link shows Copy and
#     Paste only, and Escape closes the menu.
#   - The menu's Copy copies a selection, and its Paste pastes it.
log="$out/moseygui-links.log"
opened="$HARNESS_DIR/opened"
mkdir -p "$HARNESS_DIR/bin"
printf '#!/bin/sh\nprintf "%%s %%s\\n" "$#" "$*" >>%s\n' "$opened" >"$HARNESS_DIR/bin/xdg-open"
chmod +x "$HARNESS_DIR/bin/xdg-open"
printf '%s\n' \
  "printf 'see https://plain.example/a-$n).\\n'" \
  "printf '\\033]8;;https://osc8.example/b-$n\\033\\\\osc8-text-$n\\033]8;;\\033\\\\\\n'" \
  "printf '\\033]8;;mailto:m-$n@b.example\\033\\\\mail-text-$n\\033]8;;\\033\\\\\\n'" \
  >"$HARNESS_DIR/links.sh"
start PATH="$HARNESS_DIR/bin:$PATH"
size=$(sed -n 's/.*cell \([0-9.]*\)x\([0-9]*\)$/\1 \2/p' "$log" | head -1)
[ -n "$size" ] || fail "no cell size in the key log"
wtype "sh $HARNESS_DIR/links.sh" -k Return
waitfor "output mail-text-$n" line "mail-text-$n"
waitfor "prompt after mail-text-$n" prompt
plain=$(row "see https://plain.example/a-$n).") osc8=$(row "osc8-text-$n") mail=$(row "mail-text-$n")
[ -n "$plain" ] && [ -n "$osc8" ] && [ -n "$mail" ] || fail "the three link lines are not on the screen"
# hovered URL: the key log's last link line is URL.
hovered() { grep 'link hover ' "$log" | tail -1 | sed 's/.*link hover //' | grep -qxF "url=\"$1\""; }
# opens N: the stand-in xdg-open has run N times.
opens() { [ -f "$opened" ] && [ "$(wc -l <"$opened")" -ge "$1" ]; }

at 8 "$plain"
waitfor "the plain URL under the pointer" hovered "https://plain.example/a-$n"
at 2 "$osc8"
waitfor "the OSC 8 link under the pointer" hovered "https://osc8.example/b-$n"
at 2 "$mail"
waitfor "no link on the mailto: text" hovered ""

# Hold Ctrl as the mouse check holds Shift.
wtype -M ctrl -s 600000 &
shiftpid=$!
x=40
waitfor "Ctrl down" mods Ctrl
at 8 "$plain"
click 1
waitfor "the plain URL opened" opens 1
at 2 "$mail"
click 1
at 2 "$osc8"
click 1
waitfor "the OSC 8 link opened" opens 2
kill "$shiftpid"
wait "$shiftpid" 2>/dev/null || true
shiftpid=""
wtype -M ctrl -m ctrl
waitfor "Ctrl up" mods ""
want=$(printf '1 https://plain.example/a-%s\n1 https://osc8.example/b-%s' "$n" "$n")
[ "$(cat "$opened")" = "$want" ] || fail "the opener got $(cat "$opened"), not $want"

# menuat ROW: move the pointer to the middle of row ROW of the menu that
# opened last. The rows start below a margin of P pixels, and each is R
# pixels high (internal/gui/menu).
menuat() {
  local m
  m=$(grep 'menu open ' "$log" | tail -1 | sed -n 's/.* at \([0-9.]*\),\([0-9.]*\) size \([0-9.]*\)x[0-9.]* pad \([0-9.]*\) row \([0-9.]*\)$/\1 \2 \3 \4 \5/p')
  [ -n "$m" ] || fail "no menu position in the key log"
  # shellcheck disable=SC2046 # two numbers, x and y
  pointer move $(awk -v r="$1" -v m="$m" 'BEGIN { split(m, a, " "); printf "%d %d", a[1] + a[3] / 2, a[2] + a[4] + (r + 0.5) * a[5] }')
}
# rightclick: a right-click at the pointer.
rightclick() {
  pointer press right
  pointer release right
}
at 2 "$osc8"
rightclick
waitfor "the menu on the link" counted 'menu open items=Copy,Paste,Open link ' 1
menuat 2
click 1
waitfor "the menu's Open link" counted 'menu Open link$' 1
waitfor "the OSC 8 link opened from the menu" opens 3
tail -1 "$opened" | grep -qxF "1 https://osc8.example/b-$n" || fail "the menu opened $(tail -1 "$opened")"

at 60 "$plain"
rightclick
waitfor "the menu off a link" counted 'menu open items=Copy,Paste ' 1
grim "$out/moseygui-links.png"
wtype -k Escape
waitfor "the menu closed by Escape" counted 'menu closed$' 2

# Copy and Paste from the menu: select the word osc8-text-N, copy it, and
# paste it after a typed "echo menu-".
word="osc8-text-$n"
at 2 "$osc8"
click 2
waitfor "the word's primary selection" counted "primary bytes=${#word}$" 1
rightclick
waitfor "the menu for Copy" counted 'menu open ' 3
menuat 0
click 1
waitfor "the menu's Copy" counted "copy bytes=${#word}$" 1
wtype "echo menu-"
waitfor "the typed echo menu-" typed "echo menu-"
at 60 "$plain"
rightclick
waitfor "the menu for Paste" counted 'menu open ' 4
menuat 1
click 1
waitfor "the menu's paste" counted 'paste bytes=' 1
wtype -k Return
waitfor "output menu-$word" line "menu-$word"
finish

# The file drop (terminal.md §9), in its own session. dragsrc (scripts/dragsrc)
# is a small window that offers two paths as a file manager does, as
# text/uri-list and text/plain. One path has a space and a single quote.
# A press on it starts the drag, and vpointer moves the pointer onto
# moseygui and releases it there. dragsrc's own log says each step.
#   - The window pastes each path quoted for the shell, after a typed
#     "echo drop-N ", and nothing runs: the command line shows the
#     quoted paths, and the shell gives no output and no new prompt.
#   - Enter then runs the line, and the shell prints the paths as they
#     are, so the quotes were right.
# dragsrc floats, so moseygui keeps the output's whole width. A click on
# dragsrc takes the keyboard focus, so the harness gives it back to
# moseygui before a key.
log="$out/moseygui-drop.log"
# The files sit in a short directory under /tmp, not in $HARNESS_DIR:
# CI's TMPDIR is about 30 characters longer, and the command line with
# both paths then wraps onto a second row, where line() cannot see it.
drop=$(mktemp -d /tmp/gd.XXXXXX)
odd="$drop/it's a file-$n.txt" plain="$drop/plain-$n"
touch "$odd" "$plain"
swaymsg 'for_window [app_id="mosey-dragsrc"] floating enable' >/dev/null
start
dragged="$HARNESS_DIR/dragsrc.log"
dragsrc "$odd" "$plain" >"$dragged" 2>&1 &
dragpid=$!
# dragsays TEXT: dragsrc's log has the line TEXT.
dragsays() { grep -qxF "$1" "$dragged"; }
# rectof PID: the x, y, width and height on the output of the window of
# PID, from sway.
rectof() { swaymsg -t get_tree | jq -r --argjson pid "$1" '.. | objects | select(.pid? == $pid and (.app_id // "" | startswith("mosey.") | not)) | "\(.rect.x) \(.rect.y) \(.rect.width) \(.rect.height)"'; }
waitfor "dragsrc's window" dragsays ready
# focused: sway gives moseygui the keyboard focus again, and its key log
# says that keys reach it. sway's tree is the authority: the key log's
# last line may be from before dragsrc took the focus.
focused() {
  swaymsg "[pid=$gui app_id=^moseygui$] focus" >/dev/null 2>&1 &&
    [ "$(swaymsg -t get_tree | jq '.. | objects | select(.focused? == true) | .pid')" = "$gui" ] &&
    ready
}
waitfor "the focus back on moseygui" focused
# A short prompt, so that the command line with both paths fits on one
# row of the screen.
wtype "PS1='\$ '" -k Return
waitfor "the short prompt" line '$'
wtype "echo drop-$n "
waitfor "the typed echo drop-$n" typed "echo drop-$n"
read -r x y wd ht < <(rectof "$dragpid")
[ -n "$ht" ] || fail "no window of dragsrc in sway's tree"
rawpointer move $((x + wd / 2)) $((y + ht / 2))
waitfor "the pointer on dragsrc" dragsays enter
rawpointer press left
waitfor "the drag's start" dragsays "drag started"
# Onto moseygui, left of dragsrc's window: moseygui accepts the list.
rawpointer move $((x / 2)) $((y + ht / 2))
waitfor "moseygui's accept" dragsays "target text/uri-list"
rawpointer release left
status=0
wait "$dragpid" || status=$?
dragpid=""
[ "$status" -eq 0 ] || fail "dragsrc ended with status $status: $(cat "$dragged")"
dragsays "sent text/uri-list $(printf 'file://%s\r\n' "${drop// /%20}/it%27s%20a%20file-$n.txt" "$plain" | wc -c)" ||
  fail "moseygui did not read the uri-list: $(cat "$dragged")"
waitfor "the drop's paths" counted 'drop paths=2$' 1
want="echo drop-$n '$drop/it'\\''s a file-$n.txt' '$plain'"
# pasted: the last line that is not blank is the command with the
# quoted paths, so the paste ran nothing.
pasted() { [[ "$(grep -v '^$' "$screen" | tail -1)" == *"$want" ]]; }
waitfor "the quoted paths" pasted
grim "$out/moseygui-drop.png"
waitfor "the focus back on moseygui" focused
wtype -k Return
waitfor "output drop-$n" line "drop-$n $odd $plain"
waitfor "prompt after drop-$n" prompt
# One prompt after the output: the paste had no line end of its own.
[ "$(sed -n "/^drop-$n /,\$p" "$screen" | grep -cv '^$')" -eq 2 ] ||
  fail "more than one line after the output of the drop"
rm -rf "$drop"
drop=""
wtype "exit" -k Return
status=0
waitgui || status=$?
[ "$status" -eq 0 ] || fail "moseygui ended with status $status"

# What a program asks of the terminal (terminal.md §10), in its own session: the
# emulator advertises it, so moseygui handles it [D: Dan, 2026-12-13].
#   - Focus reports: with mode 1004 set, the window sends CSI O when it
#     loses the focus and CSI I when it gets it back. sway takes the
#     focus away by a switch to an empty workspace. cat -v reads the
#     bytes, and the line shows them as ^[[O^[[I.
#   - A clipboard write (OSC 52): the window puts the text in the system
#     clipboard, and wl-paste reads it there.
#   - A bell flashes the title bar: the key log says so. Only
#     internal/gui/bell's tests check the flash's time and its limit.
#   - Underline styles, an underline colour and a strikethrough, saved
#     as OUT/moseygui-styles.png for the eye. internal/gui/decor's tests
#     check their geometry.
# The session ends as the drop's does: finish() fails on a lost focus.
log="$out/moseygui-asks.log"
start
home=$(swaymsg -t get_workspaces | jq -r '.[] | select(.focused) | .name')
wtype "printf '\\033[?1004h'; echo focus-on-$n; cat -v" -k Return
waitfor "mode 1004 set" line "focus-on-$n"
swaymsg "workspace away-$n" >/dev/null
waitfor "the focus-out report" counted 'focus report in=false' 1
swaymsg "workspace $home" >/dev/null
waitfor "the focus-in report" counted 'focus report in=true' 1
waitfor "the keys back on moseygui" ready
wtype -k Return
waitfor "CSI O and CSI I read by cat" line '^[[O^[[I'
wtype -M ctrl c -m ctrl
waitfor "prompt after cat" prompt
wtype "printf '\\033[?1004l'; echo focus-off-$n" -k Return
waitfor "mode 1004 reset" line "focus-off-$n"
b64=$(printf 'clip-%s' "$n" | base64)
wtype "printf '\\033]52;c;$b64\\033\\\\'; echo clip-sent-$n" -k Return
waitfor "the program's clipboard write" counted 'program clipboard bytes=' 1
waitfor "clip-$n in the clipboard" clipboard "clip-$n"
wtype "printf '\\a'; echo bell-$n" -k Return
waitfor "output bell-$n" line "bell-$n"
waitfor "the bell's flash" counted 'bell flash$' 1
wtype "printf '\\033[4mone\\033[0m \\033[4:2mtwo\\033[0m \\033[4:3;58;2;255;0;0mcurl\\033[0m \\033[9mstrike\\033[0m-$n\\n'" -k Return
waitfor "the styled line" line "one two curl strike-$n"
waitfor "the prompt after the styled line" prompt
grim "$out/moseygui-styles.png"
wtype "exit" -k Return
status=0
waitgui || status=$?
[ "$status" -eq 0 ] || fail "moseygui ended with status $status"

# The title bar (terminal.md §1), in an eighth session. moseygui draws it itself
# (client-side decorations, G14). The key log says what the bar shows
# ("bar title=... subtitle=... kind=... colour=RRGGBB"), and grim reads
# the colour of one pixel of the bar. A script sets the facts as a
# program does. Each script sets the title with OSC 0 and the directory
# with OSC 7, in the script's HOME, so the lines are bar-title-N and
# ~/bar-N. The URI's host is not a name of this machine, so only the home
# that the server measures from the script's environment gives the "~"
# (docs/spec/screen.md §4.9), not the window's own home. The second line
# starts with this machine's name, which the server measures (§4.10),
# and then "›" and the host that the script names. The script then waits
# for a line, because the shell's prompt may set the title again. The
# harness types Enter when it has checked the bar.
#   - The first script sets a container name with OSC 666 and writes its
#     own host, box-N, in OSC 7, as a chase container does: the second
#     line is HOST › box-N · ~/bar-N, and the bar is blue.
#   - The second clears the container and sets a nested client's remote
#     mark: the bar is purple, and the host is the nested client's,
#     far-N.
#   - The third sets the container again and a directory too long for
#     the bar: the second line keeps the hosts and the path's last part,
#     and "…" takes the place of the path's start.
#   - The fourth clears the container and writes OSC 7 with a host of
#     its own, as a shell does after ssh: the second line is
#     HOST › other-N · /tmp.
# Before the script, the bar is local, dark grey. Root is the server's
# measure of the pty (docs/spec/screen.md §4.8). A program cannot set it,
# and the harness has no root, so only internal/gui/titlebar's tests
# check red.
# Then the window buttons. Which show, and where, is GNOME's
# button-layout setting, which the window reads from the settings
# portal. Headless sway has no portal, so the window shows GNOME's
# default, a close button only; the last session checks that. This
# session sets the layout through the driver, as the portal would, to get all
# three buttons. Maximise and minimise ask for their actions:
# the key log shows them, and sway does neither to this window. A drag
# on the bar moves the window. The close button closes the window, and
# the client detaches. The harness then stops the session.
#
# sway grants client-side decorations only to a floating window. The
# window floats from its start, so it is in the middle of the output.
swaymsg 'for_window [all] floating enable' >/dev/null
log="$out/moseygui-bar.log"
start
drv buttons appmenu:minimize,maximize,close || fail "the driver did not set the buttons"
# rect: the window's x, y and width on the output, from sway.
rect() { swaymsg -t get_tree | jq -r --argjson pid "$gui" '.. | objects | select(.pid? == $pid and (.app_id // "" | startswith("mosey.") | not)) | "\(.rect.x) \(.rect.y) \(.rect.width)"'; }
# csd: the bar has a height, so sway lets the window draw it.
csd() { [ "$(barh)" -gt 0 ]; }
waitfor "the client-side bar" csd
h=$(barh)
# The Wayland app ID that scripts/build-gui.sh sets: GNOME matches the
# window to moseygui.desktop by it (terminal.md §11).
appid=$(swaymsg -t get_tree | jq -r --argjson pid "$gui" '.. | objects | select(.pid? == $pid and (.app_id // "" | startswith("mosey.") | not)) | .app_id')
[ "$appid" = moseygui ] || fail "the window's app ID is $appid, not moseygui"
# bar KIND TITLE SUBTITLE: the key log's last header is this.
bar() {
  grep 'bar title=' "$log" | tail -1 |
    grep -qF "bar title=\"$2\" subtitle=\"$3\" kind=$1 "
}
# kind KIND: the key log's last header has the colour of KIND.
kind() { grep 'bar title=' "$log" | tail -1 | grep -q " kind=$1 "; }
# shown KIND: grim's pixel 2 pixels in from the window's top left, on the
# bar and left of its text, is the colour that the key log gives for
# KIND.
shown() {
  local want seen x y
  want=$(grep "bar title=.* kind=$1 " "$log" | tail -1 | sed -n 's/.* colour=\([0-9a-f]*\)$/\1/p')
  read -r x y _ < <(rect)
  seen=$(grim -g "$((x + 2)),$((y + 2)) 1x1" -t ppm - | tail -c 3 | od -An -tx1 | tr -d ' \n')
  [ -n "$want" ] && [ "$seen" = "$want" ]
}
# me: the server's host, which it measures (screen.md §4.10). The second
# line starts with it, and a host that the shell names follows after "›".
me=$(uname -n)
waitfor "the local bar" kind local
waitfor "the local bar's colour" shown local
grep 'bar title=' "$log" | tail -1 | grep -q 'colour=2e2e32$' || fail "the local bar is not Adwaita's dark grey"
title="printf '\\033]0;bar-title-$n\\007\\033]7;file://far-$n%s/bar-$n\\033\\\\' \"\$HOME\""
# A container writes its own host name in OSC 7, as chase does.
printf '%s\n' \
  "printf '\\033]666;vte.container.name=box-$n\\033\\\\'" \
  "${title/far-/box-}" "head -n 1 >/dev/null" >"$HARNESS_DIR/container.sh"
printf '%s\n' \
  "printf '\\033]666;vte.container.\\033\\\\'" \
  "printf '\\033]666;vte.ext.mosey.remote=far-$n\\033\\\\'" \
  "$title" "head -n 1 >/dev/null" >"$HARNESS_DIR/remote.sh"
# long: 24 parts of 10 letters, wider than the bar at any window size
# that the output allows, then last-N. It unsets remote.sh's mark
# first: while a remote mark is set, an OSC 7 host that is not its host
# shows no directory (ui.md §13) [D: Dan, 2026-12-28].
long=$(printf 'abcdefghij/%.0s' $(seq 24))last-$n
printf '%s\n' \
  "printf '\\033]666;vte.ext.mosey.remote\\033\\\\'" \
  "printf '\\033]666;vte.container.name=box-$n\\033\\\\'" \
  "printf '\\033]0;bar-title-$n\\007\\033]7;file://box-$n%s/$long\\033\\\\' \"\$HOME\"" \
  "head -n 1 >/dev/null" >"$HARNESS_DIR/long.sh"
wtype "sh $HARNESS_DIR/container.sh" -k Return
waitfor "the container bar" bar container "bar-title-$n" "$me › box-$n · ~/bar-$n"
waitfor "the container bar's colour" shown container
grim "$out/moseygui-bar.png"
wtype -k Return
waitfor "prompt after the container script" prompt
wtype "sh $HARNESS_DIR/remote.sh" -k Return
waitfor "the remote bar" bar remote "bar-title-$n" "$me › far-$n · ~/bar-$n"
waitfor "the remote bar's colour" shown remote
wtype -k Return
waitfor "prompt after the remote script" prompt
wtype "sh $HARNESS_DIR/long.sh" -k Return
# cut: the key log's last header is the container's, and its subtitle
# is box-N · …/ then the end of the path: the name and the last part
# stay, and the start of the path is gone.
cut() {
  grep 'bar title=' "$log" | tail -1 |
    grep -qE "bar title=\"bar-title-$n\" subtitle=\"$me › box-$n · …/[a-j/]*last-$n\" kind=container "
}
waitfor "the long path cut at its start" cut
wtype -k Return
waitfor "prompt after the long script" prompt
printf '%s\n' "printf '\\033]666;vte.container.\\033\\\\'" "$title" "printf '\\033]7;file://other-$n/tmp\\033\\\\'" "head -n 1 >/dev/null" >"$HARNESS_DIR/other.sh"
wtype "sh $HARNESS_DIR/other.sh" -k Return
# The shell names its host, with no remote mark: the host shows as a
# claim, and the colour stays local (screen.md §8.8).
waitfor "the bar with the shell's host" bar local "bar-title-$n" "$me › other-$n · /tmp"
wtype -k Return
waitfor "prompt after the host script" prompt


# A drag on the bar's left end moves the window. The Gio fork asks sway
# to move it when the pointer moves with the button down (G14 (9)), and
# gives the window a pointer Cancel for the press. sway then takes the
# pointer from the window, which Gio gives as a second Cancel. The
# pointer moves on only after that: a release that comes before sway's
# grab ends the drag before it starts.
moved() { [ "$(rect)" != "$1" ]; }
# drag: press on the bar's left end and move a little; when sway has the
# pointer, move it further and release.
drag() {
  local x y cancels
  read -r x y _ < <(rect)
  rawpointer move $((x + 10)) $((y + h / 2))
  cancels=$(grep -c 'pointer Cancel' "$log" || true)
  rawpointer press left
  rawpointer move $((x + 30)) $((y + h / 2))
  waitfor "sway's move grab" counted 'pointer Cancel' $((cancels + 2))
  rawpointer move $((x + 110)) $((y + h / 2 + 50))
  rawpointer release left
}
before=$(rect)
drag
waitfor "the window moved by its bar" moved "$before"

# The buttons are libadwaita's size (cmd/moseygui/bar.go), and the key
# log gives the centre of each ("bar buttons=minimize@X:Y,..."), in the
# window's pixels. The key log also shows the action of each click, and
# the window's mode as Gio has it.
# The Gio fork reads the mode from sway's states (G14 (8)), so the key
# log shows what sway does. sway does not maximise a floating window: Gio
# first counts the window maximised, and then sway's answer makes it
# windowed again. So the restore button cannot be checked here.
# buttons: the key log's last list of buttons.
buttons() { grep 'bar buttons=' "$log" | tail -1 | sed 's/.*bar buttons=//'; }
# button NAME: a click on the centre of the button NAME.
button() {
  local x y at
  read -r x y _ < <(rect)
  at=$(buttons | tr , '\n' | sed -n "s/^$1@//p")
  [ -n "$at" ] || fail "no $1 button in $(buttons)"
  rawpointer move $((x + ${at%:*})) $((y + ${at#*:}))
  rawpointer press left
  rawpointer release left
}
# The three buttons, in the layout's order, on the right end.
three() { [ "$(buttons | sed 's/@[0-9:]*//g')" = minimize,maximize,close ]; }
waitfor "three buttons" three
# mode MODE: the key log's last window mode is MODE.
mode() { grep 'window mode=' "$log" | tail -1 | grep -q "mode=$1 "; }
# tiled T: the key log's last window state has tiled=T.
tiled() { grep 'window mode=' "$log" | tail -1 | grep -q "tiled=$1$"; }
nobar() { [ "$(barh)" -eq 0 ]; }
button maximize
waitfor "the maximise button" counted 'bar action=ActionMaximize$' 1
waitfor "the maximise request" counted 'window mode=maximized ' 1
waitfor "sway's refusal of the maximise" mode windowed
# A double-click on the bar asks to maximise too. The fork gives both
# clicks to the window, because the pointer does not move (G14 (9)).
dclick() {
  local x y
  read -r x y _ < <(rect)
  rawpointer move $((x + 10)) $((y + h / 2))
  rawpointer press left
  rawpointer release left
  rawpointer press left
  rawpointer release left
}
dclick
waitfor "a double-click on the bar" counted 'bar action=ActionMaximize$' 2
waitfor "sway's refusal of the second maximise" mode windowed
# xdg-shell has no minimised state, and sway does not minimise a window.
# Gio counts the window minimised until the user reaches it again: then
# the bar still moves it. Before the fork read the states, the window
# stayed minimised for good, and the drag did nothing.
button minimize
waitfor "the minimise button" counted 'bar action=ActionMinimize$' 1
waitfor "the minimise request" mode minimized
before=$(rect)
drag
waitfor "the window moved by its bar after a minimise" moved "$before"
waitfor "the window shown again" mode windowed

button close
waitfor "the close button" counted 'bar action=ActionClose$' 1
status=0
waitgui || status=$?
[ "$status" -eq 0 ] || fail "moseygui ended with status $status after the close button"

# What sway does by itself reaches a new window too (G14 (8)): a full
# screen hides the bar, and a tiled window is tiled=true (sway then draws
# the decorations itself). This needs no clicks, so sway may give the
# window any size and place.
log="$out/moseygui-states.log"
start
waitfor "the client-side bar" csd
# With no layout from the driver and no settings portal, the bar shows GNOME's
# default layout, appmenu:close: only a close button, on the right.
closeonly() { buttons | grep -qx 'close@[0-9]*:[0-9]*'; }
waitfor "only a close button" closeonly
at=$(buttons | sed 's/.*@//')
read -r _ _ wd < <(rect)
[ "${at%:*}" -gt $((wd / 2)) ] || fail "the close button is not on the right: $(buttons), width $wd"

# The cursor blinks while the window has the keyboard focus (terminal.md
# §8.2), at GNOME's default cycle of 1200 ms, as there is no portal. The key
# log says each change ("cursor on=... blinking=..."). Two off halves are
# two whole changes of the cycle. A program's steady shape does not blink:
# after its output the key log says blinking=false, and the keys and output
# that follow do not start the blink again (with a blinking shape they do).
# A blinking block (DECSCUSR 1) blinks again, and a steady block (DECSCUSR
# 2) does not. The checks wait for lines; GNOME's timeout, 10 s after the
# last key or output, is longer than each of them takes.
#
# The key log also gives the cursor's shape and its rectangle in the
# terminal's area ("cursor shape=N rect=X0,Y0-X1,Y1"). An underline and a
# bar are as thick as GNOME Console's (internal/gui/cursor): 0.04 of the
# cell's height, rounded, and at least one pixel at the harness's scale
# of 1. An underline is on the cell's bottom row and as wide as the
# cell; a bar is at the cell's left edge and as tall as the cell. grim
# checks the pixels: the line is the cursor's colour, and the pixel just
# past it is the background, as the cell after the prompt is blank. Both
# shapes are steady here, so the cursor is on.
offs() { grep -c 'cursor on=false' "$log" || true; }
blinkstate() { grep 'cursor on=' "$log" | tail -1 | grep -q "$1$"; }
# steadyafter N WHAT: a key and its output do not start the blink again.
steadyafter() {
  local seen
  seen=$(grep -c 'cursor on=' "$log")
  wtype "echo still-$1" -k Return
  waitfor "the line after the $2" line "still-$1"
  waitfor "prompt after the $2" prompt
  if grep 'cursor on=' "$log" | tail -n +$((seen + 1)) | grep -q 'blinking=true'; then
    fail "the $2 blinked after a key"
  fi
}
size=$(sed -n 's/.*cell \([0-9.]*\)x\([0-9]*\)$/\1 \2/p' "$log" | head -1)
[ -n "$size" ] || fail "no cell size in the key log"
read -r cw ch <<<"$size"
thick=$(((ch * 4 + 50) / 100))
[ "$thick" -ge 1 ] || thick=1
# shaped N: the key log's last cursor shape is N. It sets x0 y0 x1 y1.
shaped() {
  local r
  r=$(grep 'cursor shape=' "$log" | tail -1 |
    sed -n "s/.*cursor shape=$1 rect=\([0-9]*\),\([0-9]*\)-\([0-9]*\),\([0-9]*\)$/\1 \2 \3 \4/p")
  [ -n "$r" ] && read -r x0 y0 x1 y1 <<<"$r"
}
# pixel X Y: grim's colour at X, Y from the top left of the cells, as
# rrggbb.
pixel() {
  local wx wy
  read -r wx wy _ < <(rect)
  grim -g "$((wx + $(side) + $1)),$((wy + $(barh) + $2)) 1x1" -t ppm - | tail -c 3 | od -An -tx1 | tr -d ' \n'
}
# drawn X Y X2 Y2: the cursor's colour (opaque, Dracula's foreground) is
# at X, Y, and the background at X2, Y2.
drawn() { [ "$(pixel "$1" "$2")" = f8f8f2 ] && [ "$(pixel "$3" "$4")" = 282a36 ]; }
# underlined and barred: the key log's last cursor is an underline, or a
# bar, and grim shows it at that cursor's rectangle. The key log gives
# the rectangle when a frame draws the cursor, which can come after the
# screen shows the line or the prompt. So each try reads the rectangle
# again: the pixels at an old rectangle never match.
underlined() { shaped 4 && drawn $(((x0 + x1) / 2)) $((y1 - 1)) $(((x0 + x1) / 2)) $((y0 - 1)); }
barred() { shaped 6 && drawn "$x0" $(((y0 + y1) / 2)) "$x1" $(((y0 + y1) / 2)); }
waitfor "the cursor's blink" counted 'cursor on=false' 2
wtype "printf '\\033[4 q'; echo steady-$n" -k Return
waitfor "the steady line" line "steady-$n"
waitfor "a steady cursor" blinkstate 'on=true blinking=false'
steadyafter "$n" "steady underline (DECSCUSR 4)"
waitfor "the underline's pixels" underlined
[ $((y1 - y0)) -eq "$thick" ] && [ $((y1 % ch)) -eq 0 ] && [ $((x1 - x0)) -ge $((${cw%.*} - 1)) ] ||
  fail "the underline is $x0,$y0-$x1,$y1, not $thick px on the bottom of a ${cw}x$ch cell"
grim "$out/moseygui-cursor-underline.png"
wtype "printf '\\033[6 q'; echo bar-$n" -k Return
waitfor "the bar's line" line "bar-$n"
waitfor "the bar's pixels" barred
[ $((x1 - x0)) -eq "$thick" ] && [ $((y1 - y0)) -eq "$ch" ] ||
  fail "the bar is $x0,$y0-$x1,$y1, not $thick px down a ${cw}x$ch cell"
grim "$out/moseygui-cursor-bar.png"
before=$(offs)
wtype "printf '\\033[1 q'; echo blinking-$n" -k Return
waitfor "the blinking line" line "blinking-$n"
waitfor "the blink after DECSCUSR 1" counted 'cursor on=false' $((before + 2))
wtype "printf '\\033[2 q'; echo block-$n" -k Return
waitfor "the steady block's line" line "block-$n"
waitfor "a steady block" blinkstate 'on=true blinking=false'
steadyafter "block-$n" "steady block (DECSCUSR 2)"
waitfor "the block in the key log" shaped 2
[ $((y1 - y0)) -eq "$ch" ] && [ $((x1 - x0)) -ge $((${cw%.*} - 1)) ] ||
  fail "the block is $x0,$y0-$x1,$y1, not a ${cw}x$ch cell"
grim "$out/moseygui-cursor-block.png"

swaymsg "[pid=$gui app_id=^moseygui$] fullscreen enable" >/dev/null
waitfor "the full screen" mode fullscreen
waitfor "no bar in the full screen" nobar
swaymsg "[pid=$gui app_id=^moseygui$] fullscreen disable" >/dev/null
waitfor "the end of the full screen" mode windowed
waitfor "the bar after the full screen" csd
# sway (wlroots 0.20) sends a decoration mode only when it differs from
# the mode of the last configure that the window acked. So the window
# must ack the tiling before it floats again, or it never gets the
# client-side mode back. The Gio fork sends each ack before the program
# sees the configure (G14 (11)), so tiled=true in the key log means that
# sway has the ack.
swaymsg "[pid=$gui app_id=^moseygui$] floating disable" >/dev/null
waitfor "the tiled window" tiled true
swaymsg "[pid=$gui app_id=^moseygui$] floating enable" >/dev/null
waitfor "the floating window" tiled false
waitfor "the bar after the tiling" csd
finish

# Program status (OSC 7501, terminal.md §1.6), in a session of its own. A
# script sets the records as a program does, and the key log says what the
# bar's mark shows ("bar mark=STATE kind=... progress=... app=... label=...
# at=X:Y r=R"). grim reads the mark's colour and saves each state. The mark
# and the app start the top line: "● app · title".
#   - working spins, and working with a progress shows a ring;
#   - blocked shows a red mark;
#   - while another window has the focus, blocked makes sway mark the
#     window urgent, and done shows a green dot;
#   - when the window has the focus again, the done mark goes, and the
#     app stays;
#   - idle shows the app and no mark, and a clear leaves the title alone.
log="$out/moseygui-status.log"
start
waitfor "the client-side bar" csd
# markis STATE: the key log's last mark is STATE ("" for none).
markis() { grep 'bar mark=' "$log" | tail -1 | grep -q "bar mark=$1 "; }
# topis TEXT: the key log's last top line is TEXT.
topis() { grep 'bar title=' "$log" | tail -1 | grep -qF "bar title=\"$1\" "; }
# topstarts TEXT: the key log's last top line starts with TEXT.
topstarts() { grep 'bar title=' "$log" | tail -1 | grep -qF "bar title=\"$1"; }
# markpixel DX: grim's pixel DX pixels right of the mark's centre.
markpixel() {
  local x y at
  read -r x y _ < <(rect)
  at=$(grep 'bar mark=' "$log" | tail -1 | sed -n 's/.* at=\([0-9]*:[0-9]*\) .*/\1/p')
  grim -g "$((x + ${at%:*} + $1)),$((y + ${at#*:})) 1x1" -t ppm - | tail -c 3 | od -An -tx1 | tr -d ' \n'
}
# markcolour DX RRGGBB: that pixel is RRGGBB.
markcolour() { [ "$(markpixel "$1")" = "$2" ]; }
# shot NAME: the window alone, saved as OUT/moseygui-status-NAME.png.
shot() {
  local x y w
  read -r x y w < <(rect)
  grim -g "$x,$y ${w}x$(($(barh) + 40))" "$out/moseygui-status-$1.png"
}
osc() { printf '%s' "printf '\\033]7501;$1\\033\\\\'"; }
printf '%s\n' "printf '\\033]0;agent-$n\\007'" "$(osc state=working:app=cargo)" "head -n 1 >/dev/null" \
  "$(osc state=working:app=cargo:progress=40)" "head -n 1 >/dev/null" \
  "$(osc state=blocked:kind=permission:app=claude)" "head -n 1 >/dev/null" >"$HARNESS_DIR/status.sh"
wtype "sh $HARNESS_DIR/status.sh" -k Return
waitfor "the spinner" markis working
grep 'bar mark=' "$log" | tail -1 | grep -q 'progress=none app="cargo" label="Working"' ||
  fail "the spinner's mark: $(grep 'bar mark=' "$log" | tail -1)"
waitfor "the app before the title" topis "cargo · agent-$n"
shot working
wtype -k Return
waitfor "the progress ring" grep -q 'bar mark=working kind= progress=40 app="cargo"' "$log"
shot progress
wtype -k Return
waitfor "the blocked mark" markis blocked
grep 'bar mark=' "$log" | tail -1 | grep -q 'kind=permission progress=none app="claude" label="Waiting for permission"' ||
  fail "the blocked mark: $(grep 'bar mark=' "$log" | tail -1)"
# Left of the "!", inside the circle: Adwaita's accent red.
r=$(grep 'bar mark=' "$log" | tail -1 | sed -n 's/.* r=\([0-9]*\)$/\1/p')
waitfor "the blocked mark's red" markcolour "-$((r / 2))" e62d42
waitfor "the blocked app before the title" topis "claude · agent-$n"
shot blocked
wtype -k Return
waitfor "prompt after the status script" prompt

# Another window takes the focus, and then the program asks and ends.
# It works first: only a change to blocked asks for attention, and the
# status script left a blocked mark.
printf '%s\n' "$(osc state=working:app=claude)" \
  "while [ ! -e $HARNESS_DIR/go-blocked ]; do sleep 0.05; done" \
  "$(osc state=blocked:kind=question:app=claude)" \
  "while [ ! -e $HARNESS_DIR/go-done ]; do sleep 0.05; done" \
  "$(osc state=done:app=claude)" "head -n 1 >/dev/null" >"$HARNESS_DIR/away.sh"
wtype "sh $HARNESS_DIR/away.sh" -k Return
waitfor "the away script's start" typed "away.sh"
waitfor "the away script's working mark" markis working
dragsrc "$HARNESS_DIR/away.sh" >"$HARNESS_DIR/away.log" 2>&1 &
dragpid=$!
unfocused() { grep 'window focused=' "$log" | tail -1 | grep -q 'focused=false'; }
waitfor "the other window's focus" unfocused
touch "$HARNESS_DIR/go-blocked"
waitfor "the blocked mark away" grep -q 'bar mark=blocked kind=question' "$log"
# The blocked mark asks the desktop for attention (GO10, G14 (14)): the
# window asks for its own activation with a token that has no serial,
# and sway marks it urgent, because it does not have the focus.
urgent() {
  [ "$(swaymsg -t get_tree | jq --argjson pid "$gui" '.. | objects | select(.pid? == $pid and (.app_id // "" | startswith("mosey.") | not)) | .urgent')" = "$1" ]
}
waitfor "the request for attention" grep -q 'attention$' "$log"
waitfor "the urgent window" urgent true
# The request asks only for attention, and never takes the focus (Dan,
# 2026-12-28): sway keeps the focus on dragsrc, and moseygui's last
# focus line says that it has none. This checks the fact once, with no
# wait: a wait would pass if the focus left and came back.
awayfocus() {
  unfocused &&
    [ "$(swaymsg -t get_tree | jq '.. | objects | select(.focused? == true) | .pid')" = "$dragpid" ]
}
awayfocus || fail "the request for attention took the focus"
touch "$HARNESS_DIR/go-done"
waitfor "the done mark" markis "done"
waitfor "the done mark's green" markcolour 0 33d17a
awayfocus || fail "the focus left dragsrc before it ended"
shot "done"
kill "$dragpid" 2>/dev/null || true
wait "$dragpid" 2>/dev/null || true
dragpid=""
waitfor "the focus back on moseygui" focused
waitfor "the urgency gone with the focus" urgent false
# Seen: the done mark goes, and the app stays.
waitfor "the done mark seen" markis ""
# The shell's prompt may set a title of its own, so only the app counts.
waitfor "the app after the done is seen" topstarts "claude · "
wtype -k Return
waitfor "prompt after the away script" prompt

# idle: no mark, and the app stays. A clear takes the app away. The idle
# record has an app of its own, so the line shows that it came.
printf '%s\n' "printf '\\033]0;agent-$n\\007'" "$(osc state=idle:app=codex)" "head -n 1 >/dev/null" \
  "$(osc state=clear)" "head -n 1 >/dev/null" >"$HARNESS_DIR/idle.sh"
wtype "sh $HARNESS_DIR/idle.sh" -k Return
waitfor "the idle app before the title" topis "codex · agent-$n"
waitfor "no idle mark" grep -q 'bar mark= kind= progress=none app="codex" label=""' "$log"
shot idle
wtype -k Return
waitfor "the title alone after a clear" topis "agent-$n"
wtype -k Return
waitfor "prompt after the idle script" prompt
wtype "exit" -k Return
status=0
waitgui || status=$?
[ "$status" -eq 0 ] || fail "moseygui ended with status $status after the status checks"

# Ctrl+Shift+N opens a new window where the shell is, as in GNOME Console
# (terminal.md §7.1, internal/gui/newwindow). A script writes OSC 7 with a
# directory on this machine: the bar shows this machine's name before it.
# Then Ctrl+Shift+N starts a new moseygui in that directory, as the leader
# of a session of its own. The key log shows that it gets no MOSEY_FROM.
# mosey makes its processes non-dumpable (internal/nocore), so /proc does
# not show their directory. The new window has the same environment, so it
# writes the same key log and screen file. sway gives it the keyboard, so
# the harness types pwd there, and then exit, which ends it. A shell that
# names another host gives MOSEY_FROM instead: newwindow's tests check that,
# because here the new window would need ssh to that host.
log="$out/moseygui-newwindow.log"
start
nw="$HARNESS_DIR/new-$n"
mkdir -p "$nw"
printf '%s\n' "printf '\\033]7;file://localhost%s\\033\\\\' '$nw'" >"$HARNESS_DIR/here.sh"
# The shell goes to the directory too: a login shell whose prompt writes
# OSC 7 itself (vte.sh in NixOS's /etc/bashrc) then names the same one,
# and does not take the bar back to where the shell started.
wtype "cd $nw && sh $HARNESS_DIR/here.sh" -k Return
waitfor "the bar with this machine's name" grep -qF "subtitle=\"$(uname -n) · $nw\"" "$log"
waitfor "prompt after the directory script" prompt
wtype -M ctrl -M shift n -m shift -m ctrl
waitfor "the new window's start" counted 'new window ' 1
grep 'new window ' "$log" | tail -1 |
  grep -qF "args=[\"-new\" \"-close-if-idle\"] from=\"\" dir=\"$nw\"" ||
  fail "the new window started as: $(grep 'new window ' "$log" | tail -1)"
# other: the pid of a moseygui window that is not the first.
other() { swaymsg -t get_tree | jq -r --argjson pid "$gui" '.. | objects | select(.app_id? == "moseygui" and .pid? != $pid) | .pid' | head -1; }
newwin() { [ -n "$(other)" ]; }
waitfor "the new window" newwin
new=$(other)
follow "$new"
[ "$(ps -o sid= -p "$new" | tr -d ' ')" = "$new" ] || fail "the new window does not lead its session"
waitfor "the new window's keys" counted 'keys ready=true' 2
waitfor "the new window's prompt" prompt
wtype "pwd" -k Return
waitfor "the new window's directory" line "$nw"
wtype "exit" -k Return
gone() { ! kill -0 "$new" 2>/dev/null; }
waitfor "the new window's end" gone
swaymsg "[pid=$gui app_id=^moseygui$] kill" >/dev/null
status=0
waitgui || status=$?
[ "$status" -eq 0 ] || fail "moseygui ended with status $status after the new window"

# The window's stack (jump.md §14.3): in a window on a, `mosey b` hands
# up. The window then shows b on top of a, and its bar the measured
# chain "a › HOST", where HOST is the name b's server measures. When b
# ends, a shows again, and the command on a exits with b's status: 0,
# as mosey's own when the shell exits (bootstrap.md §10). Then
# `moseygui -J a b` shows the same chain (§7.6). a and b are one
# throwaway sshd on 127.0.0.1 under two names, as in the e2e tests
# (internal/e2e/jump_ssh_test.go). Its sessions get the harness's own
# HOME and XDG_RUNTIME_DIR, so the harness stops them at its end, and the
# far shell reads no profile (internal/testkit/sshdtest). Hand-up needs
# the session to a to forward the agent (§14.1 step 4), so a throwaway
# agent holds the throwaway user key. Each session keeps its own title,
# screen and scrollback (§14.3): a and b each set a title, b prints
# only-on-b, and after the pop the window shows a's title and screen,
# and a search of a's scrollback does not find only-on-b. Each session
# is a new one (-new): the Ctrl+Shift+N check leaves its first window's
# session detached, and a and b are the same server, so without -new
# they would attach to it, a login shell whose prompt sets the title.
far="$HARNESS_DIR/far"
mkdir -p "$far"
ssh-keygen -q -t ed25519 -N '' -C mosey-harness -f "$far/host"
ssh-keygen -q -t ed25519 -N '' -C mosey-harness -f "$far/user"
printf '%s\n' '#!/bin/sh' '[ $# -eq 0 ] && exec /bin/sh -i' 'exec /bin/sh "$@"' >"$far/plainsh"
chmod +x "$far/plainsh"
agent="$far/agent.sock"
ssh-agent -D -a "$agent" >/dev/null 2>&1 &
agentpid=$!
# agentup: the agent answers. ssh-add -l exits 1 for an agent with no
# keys, and 2 when it cannot reach one.
agentup() {
  local st=0
  SSH_AUTH_SOCK="$agent" ssh-add -l >/dev/null 2>&1 || st=$?
  [ "$st" -ne 2 ]
}
gui=$agentpid waitfor "the throwaway agent" agentup
SSH_AUTH_SOCK="$agent" ssh-add -q "$far/user" 2>/dev/null || fail "ssh-add of the throwaway key"
# sshd wants its own path in full. A port can be taken: then sshd ends,
# and another is tried.
sshd=$(command -v sshd)
listening() { (exec 3<>"/dev/tcp/127.0.0.1/$port") 2>/dev/null; }
for _ in 1 2 3 4 5 6 7 8 9 10; do
  port=$((20000 + RANDOM % 40000))
  printf '%s\n' "Port $port" "ListenAddress 127.0.0.1" "HostKey $far/host" \
    "PidFile $far/sshd.pid" "AuthorizedKeysFile $far/user.pub" \
    "PasswordAuthentication no" "KbdInteractiveAuthentication no" \
    "StrictModes no" "UsePAM no" "AllowAgentForwarding yes" \
    "AllowTcpForwarding no" "X11Forwarding no" \
    "SetEnv HOME=$HOME XDG_RUNTIME_DIR=$XDG_RUNTIME_DIR XDG_STATE_HOME=$XDG_STATE_HOME __NIXOS_SET_ENVIRONMENT_DONE=1 PATH=$bin:$PATH SHELL=$far/plainsh" \
    >"$far/sshd_config"
  "$sshd" -t -f "$far/sshd_config" || fail "sshd refuses the throwaway config"
  "$sshd" -D -f "$far/sshd_config" -E "$far/sshd.log" &
  sshdpid=$!
  until listening || ! kill -0 "$sshdpid" 2>/dev/null; do sleep 0.05; done
  listening && break
  wait "$sshdpid" 2>/dev/null || true
  sshdpid=""
done
[ -n "$sshdpid" ] || fail "the throwaway sshd did not listen"
printf '[127.0.0.1]:%s %s\n' "$port" "$(cat "$far/host.pub")" >"$far/known_hosts"
printf '%s\n' "Host a b" "  HostName 127.0.0.1" "  Port $port" "  User $USER" \
  "  IdentityFile $far/user" "  IdentitiesOnly yes" "  IdentityAgent SSH_AUTH_SOCK" \
  "  ForwardAgent yes" "  UserKnownHostsFile $far/known_hosts" \
  "  GlobalKnownHostsFile /dev/null" "  StrictHostKeyChecking yes" >"$far/ssh_config"
here=$(uname -n)
# subtitle TEXT: the bar's newest second line starts with TEXT.
subtitle() { grep 'bar title=' "$log" | tail -1 | grep -qF "subtitle=\"$1"; }
# ontop N: the window showed layer N last: 1 is the session that the
# window started, 2 the first hand-up's (cmd/moseygui/layer.go).
ontop() { [ "$(grep '^session shown ' "$log" | tail -1)" = "session shown layer=$1" ]; }

log="$out/moseygui-handup.log"
rm -f "$screen"
env SSH_AUTH_SOCK="$agent" MOSEYGUI_DRIVER=1 SHELL=/bin/sh \
  "$bin/moseygui" -predict never -remote "$bin/mosey" -new -- -F "$far/ssh_config" a 2>"$log.stderr" &
gui=$!
record
waitfor "a's prompt" prompt
waitfor "keyboard focus on a" ready
waitfor "a's bar" subtitle "$here"
if subtitle "a › "; then fail "a's bar shows a jump host"; fi
wtype "printf '\\033]0;title-a\\007'" -k Return
waitfor "a's title" topis "title-a"
waitfor "a's prompt after its title" prompt
# Path A (jump.md §14.1): the window's own session on a. The driver's
# bar has typed facts (driver.md §5): one measured hop, the server's
# host, and the program's title [D: Dan, 2026-12-28].
# barhas JQ: the driver's tree of moseygui $gui passes the jq test JQ on
# its bar.
barhas() { drv tree | jq -e ".windows[0].bar | $1" >/dev/null; }
waitfor "path A's typed bar" barhas \
  "(.hops | map([.name, .role, (.claim // false)])) == [[\"$here\", \"host\", false]] and .kind == \"remote\" and .title == \"title-a\""
wtype "mosey -new b" -k Return
waitfor "b shown on top of a" ontop 2
waitfor "the chain in b's bar" subtitle "a › $here"
waitfor "b's prompt" prompt
wtype "printf '\\033]0;title-b\\007'; echo only-on-b" -k Return
waitfor "b's title" topis "title-b"
waitfor "b's output" line "only-on-b"
grim "$out/moseygui-handup.png"
# Ctrl+Shift+N on b opens b through a (jump.md §14.4): b is the name
# that a resolves. The new window gets a's host as typed, with the user
# and the port, which is not 22, that the client resolved for a, and the
# -F of the first window. It makes its own jump connection to a, and
# its bar shows the chain. It writes the same key log and screen file;
# sway gives it the keyboard, so the harness types exit there, which
# ends it. The counts before it keep its lines apart from the first
# window's.
# grep -c exits 1 for no line, and still prints 0.
readies=$(grep -c 'keys ready=true' "$log" || true)
shown=$(grep -c 'session shown layer=1$' "$log" || true)
wtype -M ctrl -M shift n -m shift -m ctrl
waitfor "the new window's start on b" counted 'new window args=' 1
grep 'new window ' "$log" | tail -1 |
  grep -qF "args=[\"-J\" \"$USER@a:$port\" \"-new\" \"--\" \"-F\" \"$far/ssh_config\" \"b\"] from=\"\" dir=\"\"" ||
  fail "the new window on b started as: $(grep 'new window ' "$log" | tail -1)"
waitfor "the new window on b" newwin
new=$(other)
follow "$new"
waitfor "the new window's keys on b" counted 'keys ready=true' $((readies + 1))
# Its bar shows A as its -J names it, in the hop's normal form (§7.6).
waitfor "the chain in the new window's bar" counted "bar title=.* subtitle=\"$USER@a:$port › $here" 1
waitfor "the new window's prompt on b" prompt
wtype "echo new-on-b" -k Return
waitfor "the new window's output on b" line "new-on-b"
wtype "exit" -k Return
waitfor "the new window's end on b" gone
# The new window's last line is its keys ready=true: it logs no false
# when it ends, so ready would pass on its line. The first window logs
# its own true when sway gives it the keyboard again: the count waits
# for that line, and the keys then go to b's window.
waitfor "keyboard focus on b again" counted 'keys ready=true' $((readies + 2))
wtype "exit" -k Return
waitfor "a shown again" counted 'session shown layer=1$' $((shown + 1))
waitfor "a shown again, last" ontop 1
waitfor "a's bar again" subtitle "$here"
waitfor "a's title again" topis "title-a"
waitfor "a's prompt after b" prompt
if line "only-on-b"; then fail "a's screen shows b's output"; fi
# nomatch: the last search line is the search for only-on-b, and it
# found no match in a's screen and scrollback.
nomatch() { grep 'find ' "$log" | tail -1 | grep -F 'find text="only-on-b" ' | grep -qF ' match=false '; }
wtype -M ctrl -M shift f -m shift -m ctrl
waitfor "the search open on a" counted 'find open$' 1
wtype "only-on-b"
waitfor "no only-on-b in a's scrollback" nomatch
wtype -k Escape
waitfor "the search closed on a" counted 'find closed$' 1
wtype "echo b-said-\$?" -k Return
waitfor "b's status on a" line "b-said-0"
wtype "exit" -k Return
status=0
waitgui || status=$?
[ "$status" -eq 0 ] || fail "moseygui ended with status $status after the hand-up"

log="$out/moseygui-jump.log"
rm -f "$screen"
env SSH_AUTH_SOCK="$agent" MOSEYGUI_DRIVER=1 SHELL=/bin/sh \
  "$bin/moseygui" -predict never -remote "$bin/mosey" -new -J a -- -F "$far/ssh_config" b 2>"$log.stderr" &
gui=$!
record
waitfor "b's prompt through a" prompt
waitfor "keyboard focus on b" ready
waitfor "the chain in the bar of -J a b" subtitle "a › $here"
grim "$out/moseygui-jump.png"
wtype "exit" -k Return
status=0
waitgui || status=$?
[ "$status" -eq 0 ] || fail "moseygui ended with status $status after -J a b"

# Path B (jump.md §14.1): `mosey a` typed in a local session hands up.
# The session is on this machine, so the client skips the agent check
# and connects to a directly, with its own config, which is in the
# harness's throwaway home [D: Dan, 2026-12-28]. The bar then has the
# same typed facts as path A: one measured hop, no claim, remote. A
# nested client would add a as a claim after this machine.
log="$out/moseygui-local-handup.log"
rm -f "$screen"
mkdir -p "$HOME/.ssh"
cp "$far/ssh_config" "$HOME/.ssh/config"
env SSH_AUTH_SOCK="$agent" MOSEYGUI_DRIVER=1 SHELL=/bin/sh \
  "$bin/moseygui" -predict never -remote "$bin/mosey" -new localhost 2>"$log.stderr" &
gui=$!
record
waitfor "the local prompt" prompt
waitfor "keyboard focus on the local session" ready
waitfor "the local session's typed bar" barhas \
  "(.hops | map([.name, (.claim // false)])) == [[\"$here\", false]] and .kind == \"local\""
wtype "$bin/mosey -new a" -k Return
waitfor "a shown on top of the local session" ontop 2
waitfor "a's prompt from the local session" prompt
wtype "printf '\\033]0;title-b\\007'" -k Return
waitfor "path B's typed bar" barhas \
  "(.hops | map([.name, .role, (.claim // false)])) == [[\"$here\", \"host\", false]] and .kind == \"remote\" and .title == \"title-b\""
drv tree >"$out/moseygui-local-handup-tree.json"
wtype "exit" -k Return
waitfor "the local session shown again" ontop 1
waitfor "the local prompt after a" prompt
wtype "exit" -k Return
status=0
waitgui || status=$?
rm -f "$HOME/.ssh/config"
[ "$status" -eq 0 ] || fail "moseygui ended with status $status after the local hand-up"
stopssh

# The UI's surfaces in combined mode (docs/spec/ui.md §11, §13, §16). A
# layout file puts all surfaces in the one window: the terminal, and a
# column with the default place. A test owner (internal/testkit/uiowner)
# runs in the background of the session's shell, so the shell still
# takes keys. It creates a surface on $MOSEY_UI with a Text, a List and
# two Buttons, in a group with no place of its own. Its output is a file
# and its end a marker file: what a background job prints can follow the
# prompt on its line. The key log
# shows the surface in the default place, and its frame: one hop, the
# session's server, which is this machine, so the kind is local. sway
# finds one window. A click on a button gives the owner an action line,
# with the context resolved from the data that shows, and the keys still
# go to the terminal after it (§12). The surface goes
# when the owner's input ends, and with it the connection (§5.5).
log="$out/moseygui-surfaces.log"
# acted TEXT: the owner printed a line with TEXT.
acted() { [ -f "$owner.out" ] && grep -qF "$1" "$owner.out"; }
# clicksurface X Y CHECK...: click at X Y on the output, and wait until
# CHECK holds. A press on a surface counts at once: there is no click
# delay [D: Dan, 2026-12-16, step 26 (5)].
clicksurface() {
  local x=$1 y=$2
  shift 2
  rawpointer move "$x" "$y"
  rawpointer press left
  rawpointer release left
  waitfor "the click's result" "$@"
}
mkdir -p "$XDG_CONFIG_HOME/mosey"
catalog=https://github.com/danielbodart/mosey/catalog/v1
printf '%s\n' '{"version":"1.0","createSurface":{"surfaceId":"layout","catalogId":"'"$catalog"'","components":[{"id":"root","component":"Row","children":["terminal","side"]},{"id":"terminal","component":"Terminal","weight":3},{"id":"side","component":"Column","children":["machines","surfaces"],"weight":1},{"id":"machines","component":"Surfaces","group":"machines","weight":1},{"id":"surfaces","component":"Surfaces","group":"","weight":2}],"metadata":{"extensions":{"mosey_mode":"combined","mosey_keys":{"Ctrl+Tab":{"event":{"name":"focusNext"}}}}}}}' \
  >"$XDG_CONFIG_HOME/mosey/layout.jsonl"
# The stand-in xdg-open of the links' session is on PATH, for openUrl
# below. LC_MONETARY is for the formatCurrency call of the checks surface
# below: its amount takes German marks, and every other category stays C.
start PATH="$HARNESS_DIR/bin:$PATH" LC_MONETARY=de_DE.UTF-8
grep -q 'layout mode=combined$' "$log" || fail "the layout file did not give combined mode"
owner="$HARNESS_DIR/owner"
mkfifo "$owner.in"
# The harness holds the FIFO open for reading and writing, so that it
# never waits for the owner to open it, and the owner's input ends only
# when the harness closes it.
exec 4<>"$owner.in"
wtype "($HARNESS_DIR/tools/uiowner \"\$MOSEY_UI\" <$owner.in >$owner.out; touch $owner.done) &" -k Return
waitfor "prompt after the owner's start" prompt
printf '%s\n' '{"version":"1.0","createSurface":{"surfaceId":"hosts","catalogId":"'"$catalog"'","components":[{"id":"root","component":"Column","children":["title","list","buttons"]},{"id":"title","component":"Text","text":"Machines","variant":"title"},{"id":"list","component":"List","children":{"componentId":"host","path":"/hosts"}},{"id":"host","component":"Text","text":{"@path":"name"}},{"id":"buttons","component":"Row","children":["open","close"]},{"id":"open","component":"Button","child":"openLabel","variant":"primary","action":{"event":{"name":"open","context":{"host":{"@path":"/hosts/1/name"}}}}},{"id":"openLabel","component":"Text","text":"Open"},{"id":"close","component":"Button","child":"closeLabel","action":{"event":{"name":"close"}}},{"id":"closeLabel","component":"Text","text":"Close"}],"dataModel":{"hosts":[{"name":"localhost"},{"name":"far-'"$n"'"}]},"metadata":{"extensions":{"mosey_group":"tasks","mosey_label":"hosts-'"$n"'","mosey_keys":{"Ctrl+R":{"event":{"name":"refresh","context":{"host":{"@path":"/hosts/1/name"}}}},"Ctrl+Tab":{"event":{"name":"steal"}}}}}}}' >&4
# surfaceid: the id of the surface that the key log shows in the default
# place. The layout's place for the group machines above it stays
# empty: only moseygui -list shows the hosts list (ui.md §7.1).
surfaceid() { sed -n 's/.*surface shown id=\([0-9]*\) group=tasks place=surfaces mode=combined$/\1/p' "$log" | tail -1; }
surfaced() { [ -n "$(surfaceid)" ]; }
waitfor "the surface in the default place" surfaced
id=$(surfaceid)
waitfor "the surface's frame" grep -Eq "frame id=$id hops=1 claims=0 kind=local colour=#[0-9a-f]{6} off=false$" "$log"
grep -F "frame id=$id spoken=" "$log" | tail -1 | grep -qF "local: $(uname -n) · hosts-$n" ||
  fail "the frame says: $(grep -F "frame id=$id spoken=" "$log" | tail -1)"
windows=$(swaymsg -t get_tree | jq '[.. | objects | select(.app_id? == "moseygui")] | length')
[ "$windows" -eq 1 ] || fail "combined mode shows $windows windows"
# buttonrect SOURCE: the newest rectangle of that button, from the top
# left of the area below the bar, as "X0 Y0 X1 Y1".
buttonrect() { sed -n "s/.*surface button id=$id source=$1 rect=\([0-9]*\),\([0-9]*\)-\([0-9]*\),\([0-9]*\)$/\1 \2 \3 \4/p" "$log" | tail -1; }
buttonshown() { [ -n "$(buttonrect "$1")" ]; }
waitfor "the open button" buttonshown open
read -r x0 y0 x1 y1 <<<"$(buttonrect open)"
grim "$out/moseygui-surfaces.png"
# The window is where sway put it: the checks before this one can leave
# it floating, away from the output's top left.
read -r wx wy < <(swaymsg -t get_tree | jq -r --argjson pid "$gui" '.. | objects | select(.pid? == $pid and (.app_id // "" | startswith("mosey.") | not)) | "\(.rect.x) \(.rect.y)"')
clicksurface $((wx + (x0 + x1) / 2)) $((wy + $(barh) + (y0 + y1) / 2)) acted '"name":"open"'
grep -F '"name":"open"' "$owner.out" | grep -qF "\"host\":\"far-$n\"" ||
  fail "the action line is: $(grep -F '"name":"open"' "$owner.out")"
# The terminal keeps the keys after the click (ui.md §12).
wtype "echo after-click-$n" -k Return
waitfor "the terminal's keys after the click" line "after-click-$n"
# A press on the surface off its buttons gives it the focus (§12): the
# bottom of its place is its own, below its content. A key then goes to
# no component, and is dropped and logged. A press on the terminal
# gives the keys back to it.
hasfocus() { grep -q "surface focus id=$1 window=$2$" "$log"; }
read -r wh < <(swaymsg -t get_tree | jq -r --argjson pid "$gui" '.. | objects | select(.pid? == $pid and (.app_id // "" | startswith("mosey.") | not)) | .rect.height')
clicksurface $((wx + (x0 + x1) / 2)) $((wy + wh - 40)) hasfocus "$id" main
# The focus ring shows on the surface (ui.md §12).
waitfor "the focus ring" grep -q "surface ring id=$id window=main$" "$log"
grim "$out/moseygui-surfaces-focus.png"
wtype "q"
waitfor "the dropped key" grep -q "surface key id=$id dropped: no field takes it$" "$log"
# The terminal's frame, the title bar, draws dimmed while the surface has
# the focus (§13 "Focus").
lastbarfocus() { grep "bar focus=" "$log" | tail -1 | grep -q "focus=$1$"; }
waitfor "the terminal's frame dimmed" lastbarfocus false
# A key that the surface binds in mosey_keys sends its action to the
# owner while the surface has the focus. The surface cannot bind
# Ctrl+Tab, which the layout uses, so moseygui drops that binding and
# logs it (§12).
wtype -M ctrl r -m ctrl
waitfor "the key's action" acted '"name":"refresh"'
grep -F '"name":"refresh"' "$owner.out" | grep -qF '"sourceComponentId":"root"' ||
  fail "the key's action line is: $(grep -F '"name":"refresh"' "$owner.out")"
grep -q "surface key binding id=$id key=Ctrl+Tab dropped: the layout uses it$" "$log" ||
  fail "the surface's binding of a layout key was not dropped"
rawpointer move $((wx + 40)) $((wy + $(barh) + 40))
rawpointer press left
rawpointer release left
waitfor "the terminal's focus" grep -q "surface focus id=0 window=main$" "$log"
waitfor "the terminal's frame at full strength" lastbarfocus true
# Ctrl+Tab, the layout's focusNext, moves the focus in the order that
# the window draws: into the surface, and back to the terminal (§12).
wtype -M ctrl -k Tab -m ctrl
waitfor "the focus in the surface by Ctrl+Tab" counted "surface focus id=$id window=main$" 2
wtype -M ctrl -k Tab -m ctrl
waitfor "the focus back in the terminal by Ctrl+Tab" counted "surface focus id=0 window=main$" 2
grep -qF '"name":"steal"' "$owner.out" && fail "the surface got Ctrl+Tab, which the layout uses"
wtype "echo after-focus-$n" -k Return
waitfor "the terminal's keys after the focus" line "after-focus-$n"
# An obscured TextField in combined mode takes its keys through the main
# window's key handler, which logs each key. The key log holds no
# character of the secret (ui.md §5.6), and the owner gets it with Enter.
# Ctrl+Tab moves the focus into the only surface, and its field takes the
# keys first.
printf '%s\n' '{"version":"1.0","deleteSurface":{"surfaceId":"hosts"}}' >&4
waitfor "the hosts surface gone" grep -q "surface gone id=$id$" "$log"
printf '%s\n' '{"version":"1.0","createSurface":{"surfaceId":"secret","catalogId":"'"$catalog"'","components":[{"id":"root","component":"Column","children":["pw"]},{"id":"pw","component":"TextField","label":"Secret","value":{"@path":"/pw"},"variant":"obscured"}],"dataModel":{"pw":""},"metadata":{"extensions":{"mosey_group":"tasks","mosey_label":"secret-'"$n"'","mosey_keys":{"Enter":{"event":{"name":"secret","context":{"pw":{"@path":"/pw"}}}}}}}}}' >&4
newsurface() { [ -n "$(surfaceid)" ] && [ "$(surfaceid)" != "$id" ]; }
waitfor "the secret surface" newsurface
sid=$(surfaceid)
wtype -M ctrl -k Tab -m ctrl
waitfor "the focus in the secret surface" grep -q "surface focus id=$sid window=main$" "$log"
waitfor "the selection in the secret field" grep -q "surface select id=$sid source=pw row=0 item=0$" "$log"
secret="s3cret-$n"
wtype "$secret" -k Return
waitfor "the secret's action" acted '"name":"secret"'
grep -F '"name":"secret"' "$owner.out" | grep -qF "\"pw\":\"$secret\"" ||
  fail "the owner did not get the secret: $(grep -F '"name":"secret"' "$owner.out")"
if grep -qF "$secret" "$log" "$log.stderr"; then fail "the key log holds the secret"; fi
nochars
wtype -M ctrl -k Tab -m ctrl
waitfor "the focus back in the terminal after the secret" counted "surface focus id=0 window=main$" 3
# Fields in a List's rows (B35 of docs/plans/base-catalog-and-themes.md):
# a row is selected first, Enter goes into its field, Escape comes back
# out to the row, and ArrowDown moves to the next row. Each field keeps
# what was typed, and Enter in a one-line field goes on to mosey_keys,
# whose action carries every row's text. A DateTimeInput row and a
# ColorPicker's hex row take the keys in the same way. The driver's keys
# take the real keys' path (driver.md §4).
printf '%s\n' '{"version":"1.0","createSurface":{"surfaceId":"rows","catalogId":"'"$catalog"'","components":[{"id":"root","component":"Column","children":["list"]},{"id":"list","component":"List","children":["r1","r2","r3","r4","when","colour"]},{"id":"r1","component":"TextField","label":"One","value":{"@path":"/v/0"}},{"id":"r2","component":"TextField","label":"Two","value":{"@path":"/v/1"}},{"id":"r3","component":"TextField","label":"Three","value":{"@path":"/v/2"}},{"id":"r4","component":"TextField","label":"Four","value":{"@path":"/v/3"}},{"id":"when","component":"DateTimeInput","label":"When","value":{"@path":"/d"}},{"id":"colour","component":"ColorPicker","label":"Colour","value":{"@path":"/c"}}],"dataModel":{"v":["","","",""],"d":"","c":"#123456"},"metadata":{"extensions":{"mosey_group":"tasks","mosey_label":"rows-'"$n"'","mosey_keys":{"Enter":{"event":{"name":"rows","context":{"three":{"@path":"/v/2"},"four":{"@path":"/v/3"},"when":{"@path":"/d"},"colour":{"@path":"/c"}}}}}}}}}' >&4
# The surface by its own label: newsurface compares with the first
# surface only, so the secret surface would pass it too.
rowsid() { sed -n 's/^frame id=\([0-9]*\) spoken=".* · rows-'"$n"'"$/\1/p' "$log" | tail -1; }
rowsshown() { [ -n "$(rowsid)" ]; }
waitfor "the rows surface" rowsshown
rid=$(rowsid)
drv focus -surface "$rid" >/dev/null || fail "the driver did not focus the rows surface"
waitfor "the selection on the first row" grep -q "surface select id=$rid source=r1 row=0 item=0 edit=row$" "$log"
drv key ArrowDown ArrowDown Enter >/dev/null || fail "the driver did not press the keys"
waitfor "the keys in the third row's field" grep -q "surface select id=$rid source=r3 row=2 item=0 edit=field$" "$log"
drv type "three-$n" >/dev/null || fail "the driver did not type"
drv key Escape ArrowDown >/dev/null || fail "the driver did not press the keys"
waitfor "the fourth row" grep -q "surface select id=$rid source=r4 row=3 item=0 edit=row$" "$log"
drv screenshot "$out/moseygui-rows-row.png" >/dev/null || fail "the driver gave no screenshot"
# On a row, typed text goes into no field.
drv type "lost" >/dev/null || fail "the driver did not type"
drv key Enter >/dev/null || fail "the driver did not press Enter"
waitfor "the keys in the fourth row's field" grep -q "surface select id=$rid source=r4 row=3 item=0 edit=field$" "$log"
drv screenshot "$out/moseygui-rows-field.png" >/dev/null || fail "the driver gave no screenshot"
drv type "four-$n" >/dev/null || fail "the driver did not type"
drv key Enter >/dev/null || fail "the driver did not press Enter"
waitfor "the rows' action" acted '"name":"rows"'
rows=$(grep -F '"name":"rows"' "$owner.out" | tail -1)
for want in "\"three\":\"three-$n\"" "\"four\":\"four-$n\""; do
  case $rows in
  *"$want"*) ;;
  *) fail "the rows' action line has no $want: $rows" ;;
  esac
done
# The DateTimeInput's row, then the ColorPicker's sliders and its hex
# field. A Tab in the hex field comes back out to the row, and the next
# Tab leaves the List.
drv key Escape ArrowDown Enter >/dev/null || fail "the driver did not press the keys"
waitfor "the keys in the date" grep -q "surface select id=$rid source=when row=4 item=0 edit=field$" "$log"
drv type "20270102" >/dev/null || fail "the driver did not type the date"
waitfor "the date written" grep -q "surface date id=$rid source=when shown=\"2027-01-02\" written=true$" "$log"
drv key Escape ArrowDown ArrowDown ArrowDown ArrowDown Enter >/dev/null || fail "the driver did not press the keys"
waitfor "the keys in the hex field" grep -q "surface select id=$rid source=colour row=8 item=0 edit=field$" "$log"
drv key Backspace Backspace Backspace Backspace Backspace Backspace Backspace >/dev/null || fail "the driver did not press Backspace"
drv type "#abcdef" >/dev/null || fail "the driver did not type the colour"
waitfor "the colour written" grep -q "surface colour id=$rid source=colour value=#abcdef$" "$log"
# fieldis ID VALUE CARET SELECTION: the TextField ID shows VALUE, with
# its caret at CARET and SELECTION, JSON such as {"start":1,"end":2} or
# null (driver.md §5).
fieldis() {
  drv tree | jq -e --arg id "$1" --arg v "$2" --argjson c "$3" --argjson sel "$4" \
    '[.. | objects | select(.kind? == "TextField" and .id? == $id)][0] | .value == $v and .caret == $c and .selection == $sel' >/dev/null
}
# The hex field's caret (B34): its moves and its edits act on the one
# text that shows, as in any TextField. A character goes in at the
# caret, Shift+ArrowLeft selects it, Delete takes it out, and Ctrl+A
# selects all.
drv key Home ArrowRight >/dev/null || fail "the driver did not press the keys"
waitfor "the hex caret after Home and ArrowRight" fieldis colour "#abcdef" 1 null
drv type "9" >/dev/null || fail "the driver did not type"
waitfor "the 9 at the hex caret" fieldis colour "#9abcdef" 2 null
drv key Shift+ArrowLeft >/dev/null || fail "the driver did not press Shift+ArrowLeft"
waitfor "the 9 selected" fieldis colour "#9abcdef" 1 '{"start":1,"end":2}'
drv key Delete >/dev/null || fail "the driver did not press Delete"
waitfor "the 9 deleted" fieldis colour "#abcdef" 1 null
drv key Ctrl+A >/dev/null || fail "the driver did not press Ctrl+A"
waitfor "the whole hex selected" fieldis colour "#abcdef" 7 '{"start":0,"end":7}'
drv tree >"$out/moseygui-rows-tree.json" || fail "the driver gave no tree"
jq -e '[.. | objects | select(.editing == true)] | length == 1' "$out/moseygui-rows-tree.json" >/dev/null ||
  fail "the tree has not one field with the keys"
drv key Enter >/dev/null || fail "the driver did not press Enter"
actedTwice() { [ "$(grep -cF '"name":"rows"' "$owner.out")" -ge 2 ]; }
waitfor "the second rows action" actedTwice
rows=$(grep -F '"name":"rows"' "$owner.out" | tail -1)
case $rows in
*'"when":"2027-01-02"'*) ;;
*) fail "the date is not in the action line: $rows" ;;
esac
case $rows in
*'"colour":"#abcdef"'*) ;;
*) fail "the colour is not in the action line: $rows" ;;
esac
drv key Tab >/dev/null || fail "the driver did not press Tab"
waitfor "Tab out of the hex field" grep -q "surface select id=$rid source=colour row=8 item=0 edit=left$" "$log"
nochars
# A FileChooser (step 15 of docs/plans/base-catalog-and-themes.md, B4):
# the owner fills the list of each directory. The script is the owner:
# it answers each navigate with the entries of the new directory. The
# driver opens a directory and goes up, chooses a file, chooses two
# files with multiple, and saves a new name. Each choice is in the
# owner's action line from the confirm Button.
fdir() { # fdir DIR: the members of the chooser in the directory DIR.
  case $1 in
  /) printf '%s' '"directory":"/","entries":[{"label":"srv","value":"/srv/"}]' ;;
  /srv/) printf '%s' '"directory":"/srv/","entries":[{"label":"..","value":"/"},{"label":"docs","value":"/srv/docs/"},{"label":"a.txt","value":"/srv/a.txt"}]' ;;
  /srv/docs/) printf '%s' '"directory":"/srv/docs/","entries":[{"label":"..","value":"/srv/"},{"label":"b.txt","value":"/srv/docs/b.txt"},{"label":"c.txt","value":"/srv/docs/c.txt"}]' ;;
  esac
}
# fshow DIR MODE MULTIPLE: the owner's chooser in DIR, as a component.
fshow() { printf '%s' '{"id":"fc","component":"FileChooser",'"$(fdir "$1")"',"value":{"@path":"/chosen"},"mode":"'"$2"'","multiple":'"$3"',"action":{"event":{"name":"chosen","context":{"files":{"@path":"/chosen"}}}}}'; }
fmode=open fmulti=false
fupdate() { printf '%s\n' '{"version":"1.0","updateComponents":{"surfaceId":"files","components":['"$(fshow "$1" "$fmode" "$fmulti")"']}}' >&4; }
printf '%s\n' '{"version":"1.0","createSurface":{"surfaceId":"files","catalogId":"'"$catalog"'","components":[{"id":"root","component":"Column","children":["fc"]},'"$(fshow /srv/ open false)"'],"dataModel":{"chosen":[]},"metadata":{"extensions":{"mosey_group":"tasks","mosey_label":"files-'"$n"'"}}}}' >&4
# The surface by its own label, as the rows surface.
filesid() { sed -n 's/^frame id=\([0-9]*\) spoken=".* · files-'"$n"'"$/\1/p' "$log" | tail -1; }
filesshown() { [ -n "$(filesid)" ]; }
waitfor "the files surface" filesshown
fid=$(filesid)
ftree="$out/moseygui-files-tree.json"
# fnode TEXT: the node key of the chooser's Button with TEXT.
fnode() { drv tree >"$ftree" && jq -r --arg t "$1" '[.. | objects | select(.kind? == "Button" and .id? == "fc" and .text? == $t)][0].node // empty' "$ftree"; }
fin() { drv tree >"$ftree" && jq -e --arg d "$1" '[.. | objects | select(.kind? == "FileChooser" and .text? == $d)] | length == 1' "$ftree" >/dev/null; }
fpress() {
  local k
  k=$(fnode "$1")
  [ -n "$k" ] || fail "the chooser has no row or Button $1: $(jq -c '[.. | objects | select(.id? == "fc") | {kind, text}]' "$ftree")"
  drv press -surface "$fid" -node "$k" >"$ftree.press" || fail "the driver did not press $1: $(cat "$ftree.press")"
}
fcount() { grep -cF "$1" "$owner.out" || true; }
# fnav TEXT PATH: press the directory row TEXT, wait for the owner's
# navigate with PATH, and answer it with the new directory.
fnav() {
  local before
  before=$(fcount '"name":"navigate"')
  fpress "$1"
  navigated() { [ "$(fcount '"name":"navigate"')" -gt "$before" ]; }
  waitfor "navigate to $2" navigated
  grep -F '"name":"navigate"' "$owner.out" | tail -1 | grep -qF '"sourceComponentId":"fc"' ||
    fail "the navigate line is: $(grep -F '"name":"navigate"' "$owner.out" | tail -1)"
  grep -F '"name":"navigate"' "$owner.out" | tail -1 | grep -qF "\"context\":{\"path\":\"$2\"}" ||
    fail "the navigate line is: $(grep -F '"name":"navigate"' "$owner.out" | tail -1)"
  fupdate "$2"
  waitfor "the chooser in $2" fin "$2"
}
# fconfirm LABEL WANT: press the confirm Button and check its files.
fconfirm() {
  local before
  before=$(fcount '"name":"chosen"')
  fpress "$1"
  confirmed() { [ "$(fcount '"name":"chosen"')" -gt "$before" ]; }
  waitfor "the chooser's action" confirmed
  grep -F '"name":"chosen"' "$owner.out" | tail -1 | grep -qF "\"files\":$2" ||
    fail "the chooser's action line is: $(grep -F '"name":"chosen"' "$owner.out" | tail -1), want files $2"
}
fwrote() { [ "$(grep -c "surface file id=$fid source=fc paths=$1$" "$log")" -ge "$2" ]; }
waitfor "the chooser in /srv/" fin /srv/
# The chooser shares its place with the secret and the rows surfaces,
# and each gets one third of its height (ui.md §11). Its List keeps its
# least height (control.list.min-rows, ui.md §7), so it takes the room
# that its other parts took before, and its first row shows. Here a
# third is less than a row below the frame, so the row is cut where the
# surface ends. The driver goes up and back into /srv/ by first rows.
frowshown() { # frowshown TEXT: the List shows a part of the row TEXT.
  drv tree >"$ftree" && jq -e --arg t "$1" '[.. | objects | select(.kind? == "List" and .id? == "fc")][0] as $l
    | [.. | objects | select(.kind? == "Button" and .id? == "fc" and .text? == $t)][0].rect as $r
    | $l.rect != null and $r != null and $r.h > 0 and $r.y >= $l.rect.y and $r.y + $r.h <= $l.rect.y + $l.rect.h' "$ftree" >/dev/null
}
shared() { [ "$(drv tree | jq '[.windows[] | select(.name == "main") | .surfaces[]] | length')" -eq 3 ]; }
waitfor "three surfaces in the place" shared
waitfor "the parent's row in the shared place" frowshown ..
drv screenshot "$out/moseygui-files-shared.png" >/dev/null || fail "the driver gave no screenshot"
fnav .. /
waitfor "the srv row in the shared place" frowshown srv
fnav srv /srv/
# The rows and the secret surfaces go, so that the chooser has the place
# alone, with room for its confirm Button below its List.
printf '%s\n' '{"version":"1.0","deleteSurface":{"surfaceId":"rows"}}' '{"version":"1.0","deleteSurface":{"surfaceId":"secret"}}' >&4
waitfor "the rows surface gone" grep -q "surface gone id=$rid$" "$log"
waitfor "the secret surface gone" grep -q "surface gone id=$sid$" "$log"
fpress a.txt
waitfor "the chosen file" fwrote 1 1
fconfirm Open '["/srv/a.txt"]'
drv screenshot "$out/moseygui-files-open.png" >/dev/null || fail "the driver gave no screenshot"
# Two files with multiple: a.txt stays chosen, and b.txt in docs joins it.
fmulti=true
fupdate /srv/
fmultiple() { drv tree | jq -e '[.. | objects | select(.kind? == "FileChooser" and .multiple? == true)] | length == 1' >/dev/null; }
waitfor "the multiple chooser" fmultiple
fnav docs /srv/docs/
fpress b.txt
waitfor "the two chosen files" fwrote 2 1
fconfirm Open '["/srv/a.txt","/srv/docs/b.txt"]'
# Save a new name in docs: the field writes the directory and the name.
fmode=save fmulti=false
fupdate /srv/docs/
saving() { [ -n "$(fnode Save)" ]; }
waitfor "the save chooser" saving
k=$(jq -r '[.. | objects | select(.kind? == "TextField" and .id? == "fc")][0].node // empty' "$ftree")
[ -n "$k" ] || fail "the save chooser has no name field"
drv focus -surface "$fid" -node "$k" >/dev/null || fail "the driver did not focus the name field"
# The value holds b.txt's path from the last choice: the field shows b.txt.
drv key Ctrl+A Backspace >/dev/null || fail "the driver did not clear the name"
drv type "new-$n.txt" >/dev/null || fail "the driver did not type the name"
fsaved() { grep -q "surface file id=$fid source=fc paths=1$" "$log" && drv tree | jq -e --arg v "new-$n.txt" '[.. | objects | select(.kind? == "TextField" and .id? == "fc" and .value? == $v)] | length == 1' >/dev/null; }
waitfor "the typed name" fsaved
# The name field's caret (B34), as the hex field's: a click at its start
# puts the caret there, a character goes in at the caret, and Delete
# and Ctrl+A act on the text that shows. The name is new-N.txt again
# at the end.
name="new-$n.txt"
read -r nx ny < <(drv tree | jq -r '[.. | objects | select(.kind? == "TextField" and .id? == "fc")][0].rect | "\(.x + 12) \(.y + (.h / 2 | floor))"')
drv click "$nx" "$ny" >/dev/null || fail "the driver did not click the name field"
waitfor "the name's caret at its start" fieldis fc "$name" 0 null
drv key End ArrowLeft ArrowLeft ArrowLeft ArrowLeft >/dev/null || fail "the driver did not press the keys"
waitfor "the name's caret before .txt" fieldis fc "$name" $((${#name} - 4)) null
drv type "X" >/dev/null || fail "the driver did not type"
waitfor "the X at the name's caret" fieldis fc "new-${n}X.txt" $((${#name} - 3)) null
drv key Shift+ArrowLeft Delete >/dev/null || fail "the driver did not press the keys"
waitfor "the X deleted" fieldis fc "$name" $((${#name} - 4)) null
drv key Ctrl+A >/dev/null || fail "the driver did not press Ctrl+A"
waitfor "the whole name selected" fieldis fc "$name" ${#name} '{"start":0,"end":'${#name}'}'
drv screenshot "$out/moseygui-files-save.png" >/dev/null || fail "the driver gave no screenshot"
fconfirm Save "[\"/srv/docs/new-$n.txt\"]"
nochars
# Checks (step 16 of docs/plans/base-catalog-and-themes.md, B9): a
# TextField with a required and a regex check shows the message of each
# check that fails, and the tree has them. The Send Button's check fails
# too, so it is disabled and a press sends nothing. Once the text passes,
# the checks go and the press arrives at the owner. Its context has a
# formatString call, which arrives resolved (B24), and a formatCurrency
# call, in moseygui's LC_MONETARY (step 17).
# The chooser goes first, so that the checks surface has the place alone.
printf '%s\n' '{"version":"1.0","deleteSurface":{"surfaceId":"files"}}' >&4
waitfor "the files surface gone" grep -q "surface gone id=$fid$" "$log"
# shellcheck disable=SC2016 # ${/code} is formatString's, not the shell's
printf '%s\n' '{"version":"1.0","createSurface":{"surfaceId":"checks","catalogId":"'"$catalog"'","components":[{"id":"root","component":"Column","children":["code","send"]},{"id":"code","component":"TextField","label":"Code","value":{"@path":"/code"},"@checks":[{"condition":{"@call":"required","args":{"value":{"@path":"/code"}}},"message":"Enter a code"},{"condition":{"@call":"regex","args":{"value":{"@path":"/code"},"pattern":"^[A-Z]{3}$"}},"message":"Three capitals"}]},{"id":"send","component":"Button","child":"sendl","action":{"event":{"name":"code","context":{"code":{"@path":"/code"},"said":{"@call":"formatString","args":{"value":"Code: ${/code}"}},"price":{"@call":"formatCurrency","args":{"value":1234.5,"currency":"EUR"}}}}},"@checks":[{"condition":{"@call":"regex","args":{"value":{"@path":"/code"},"pattern":"^[A-Z]{3}$"}}}]},{"id":"sendl","component":"Text","text":"Send"}],"dataModel":{"code":""},"metadata":{"extensions":{"mosey_group":"tasks","mosey_label":"checks-'"$n"'"}}}}' >&4
# The surface by its own label, as the rows surface.
checksid() { sed -n 's/^frame id=\([0-9]*\) spoken=".* · checks-'"$n"'"$/\1/p' "$log" | tail -1; }
checksshown() { [ -n "$(checksid)" ]; }
waitfor "the checks surface" checksshown
cid=$(checksid)
ctree="$out/moseygui-checks-tree.json"
# checksare ID MESSAGES: the failed checks of the component ID say
# MESSAGES, a JSON list of strings.
checksare() {
  drv tree >"$ctree" && jq -e --arg id "$1" --argjson m "$2" \
    '[.. | objects | select(.id? == $id and has("kind"))][0] | [(.checks // [])[].message] == $m' "$ctree" >/dev/null
}
sendis() { drv tree >"$ctree" && jq -e --argjson e "$1" '[.. | objects | select(.id? == "send" and .kind? == "Button")][0].enabled == $e' "$ctree" >/dev/null; }
waitfor "the code field's two messages" checksare code '["Enter a code","Three capitals"]'
jq -e '[.. | objects | select(.id? == "code" and .kind? == "TextField")][0].invalid == true' "$ctree" >/dev/null ||
  fail "the code field is not invalid: $(jq -c '[.. | objects | select(.id? == "code")][0]' "$ctree")"
sendis false || fail "the Send Button is not disabled"
drv screenshot "$out/moseygui-checks.png" >/dev/null || fail "the driver gave no screenshot"
drv press -surface "$cid" -id send >"$ctree.press" || fail "the driver did not press Send: $(cat "$ctree.press")"
waitfor "the disabled Send's press dropped" grep -q "surface press id=$cid source=send action=code not sent: its checks fail$" "$log"
if acted '"name":"code"'; then fail "a disabled Button sent its action"; fi
drv focus -surface "$cid" >/dev/null || fail "the driver did not focus the checks surface"
waitfor "the selection in the code field" grep -q "surface select id=$cid source=code row=0 item=0$" "$log"
drv type "ab" >/dev/null || fail "the driver did not type"
waitfor "the code field's regex message alone" checksare code '["Three capitals"]'
drv key Backspace Backspace >/dev/null || fail "the driver did not press Backspace"
drv type "ABC" >/dev/null || fail "the driver did not type"
waitfor "the code field with no failed check" checksare code '[]'
waitfor "the Send Button enabled" sendis true
drv press -surface "$cid" -id send >"$ctree.press" || fail "the driver did not press Send: $(cat "$ctree.press")"
waitfor "the code's action" acted '"name":"code"'
for want in '"code":"ABC"' '"said":"Code: ABC"' '"price":"€1.234,50"'; do
  grep -F '"name":"code"' "$owner.out" | grep -qF "$want" ||
    fail "the code's action line has no $want: $(grep -F '"name":"code"' "$owner.out")"
done
# B36 of docs/plans/base-catalog-and-themes.md: valid A2UI works. A
# TextField with a placeholder shows it in its empty field and its label
# above it; a Button's @accessibility label is its name in the tree; a
# @metadata is taken and dropped; and the press sends the event's
# userMessage, resolved from the data model, in the owner's action line.
printf '%s\n' '{"version":"1.0","deleteSurface":{"surfaceId":"checks"}}' >&4
waitfor "the checks surface gone" grep -q "surface gone id=$cid$" "$log"
printf '%s\n' '{"version":"1.0","createSurface":{"surfaceId":"b36","catalogId":"'"$catalog"'","components":[{"id":"root","component":"Column","children":["who","go"]},{"id":"who","component":"TextField","label":"Name","value":{"@path":"/who"},"placeholder":"Ada Lovelace","@metadata":{"extensions":{"vendor_x":{"a":1}}}},{"id":"go","component":"Button","child":"gol","action":{"event":{"name":"b36","userMessage":{"@path":"/said"}}},"@accessibility":{"label":"Send the name","description":"Sends it to the owner"}},{"id":"gol","component":"Text","text":"Go"}],"dataModel":{"who":"","said":"said-'"$n"'"},"metadata":{"extensions":{"mosey_group":"tasks","mosey_label":"b36-'"$n"'"}}}}' >&4
b36id() { sed -n 's/^frame id=\([0-9]*\) spoken=".* · b36-'"$n"'"$/\1/p' "$log" | tail -1; }
b36shown() { [ -n "$(b36id)" ]; }
waitfor "the B36 surface" b36shown
bid=$(b36id)
btree="$out/moseygui-b36-tree.json"
b36field() {
  drv tree >"$btree" && jq -e '[.. | objects | select(.id? == "who" and .kind? == "TextField")][0] | .placeholder == "Ada Lovelace" and .accessibility.label == "Name"' "$btree" >/dev/null
}
waitfor "the placeholder in the tree" b36field
jq -e '[.. | objects | select(.id? == "go" and .kind? == "Button")][0].accessibility | .label == "Send the name" and .description == "Sends it to the owner"' "$btree" >/dev/null ||
  fail "the Button's @accessibility is not its name: $(jq -c '[.. | objects | select(.id? == "go")][0]' "$btree")"
drv screenshot "$out/moseygui-placeholder.png" >/dev/null || fail "the driver gave no screenshot"
drv press -surface "$bid" -id go >"$btree.press" || fail "the driver did not press Go: $(cat "$btree.press")"
waitfor "the B36 action" acted '"name":"b36"'
grep -F '"name":"b36"' "$owner.out" | grep -qF '"userMessage":"said-'"$n"'"' ||
  fail "the B36 action line has no userMessage: $(grep -F '"name":"b36"' "$owner.out")"
printf '%s\n' '{"version":"1.0","deleteSurface":{"surfaceId":"b36"}}' >&4
waitfor "the B36 surface gone" grep -q "surface gone id=$bid$" "$log"
# B36 (5): an id is any text with no control character. A surface, a
# Button and an event with "-", "." and a space in their ids show, the
# driver presses the Button by its id, the owner's line names them as
# they are, and the log writes a plain id as it is and quotes the other.
printf '%s\n' '{"version":"1.0","createSurface":{"surfaceId":"b36-ids.v2","catalogId":"'"$catalog"'","components":[{"id":"root","component":"Column","children":["send-it.now"]},{"id":"send-it.now","component":"Button","child":"a b","action":{"event":{"name":"send.it-now"}}},{"id":"a b","component":"Text","text":"Send"}],"metadata":{"extensions":{"mosey_group":"tasks","mosey_label":"ids-'"$n"'"}}}}' >&4
idsid() { sed -n 's/^frame id=\([0-9]*\) spoken=".* · ids-'"$n"'"$/\1/p' "$log" | tail -1; }
idsshown() { [ -n "$(idsid)" ]; }
waitfor "the B36 ids surface" idsshown
iid=$(idsid)
drv tree >"$btree" || fail "the driver gave no tree"
jq -e '[.. | objects | select(.id? == "a b" and .kind? == "Text")] | length == 1' "$btree" >/dev/null ||
  fail "the tree has no Text \"a b\": $(jq -c '[.. | objects | select(.id? == "a b")]' "$btree")"
drv press -surface "$iid" -id send-it.now >"$btree.press" || fail "the driver did not press send-it.now: $(cat "$btree.press")"
waitfor "the B36 ids action" acted '"name":"send.it-now"'
grep -F '"name":"send.it-now"' "$owner.out" | grep -F '"surfaceId":"b36-ids.v2"' | grep -qF '"sourceComponentId":"send-it.now"' ||
  fail "the ids action line is wrong: $(grep -F '"name":"send.it-now"' "$owner.out")"
waitfor "the ids press logged" grep -q "surface press id=$iid source=send-it.now action=send.it-now$" "$log"
printf '%s\n' '{"version":"1.0","deleteSurface":{"surfaceId":"b36-ids.v2"}}' >&4
waitfor "the B36 ids surface gone" grep -q "surface gone id=$iid$" "$log"
# openUrl as a Button's action (stage 3 step 18 of
# docs/plans/base-catalog-and-themes.md, B9): a press opens the URL that
# its url resolves to, through the stand-in xdg-open, as a Ctrl+click on
# a terminal link does, and sends the owner no action line. A mailto: URL,
# which the link policy refuses, opens nothing. A press of an event's
# Button after them sends its action, so the owner's output holds every
# action that the presses before it sent.
: >"$opened"
# shellcheck disable=SC2016 # ${/page} is formatString's, not the shell's
printf '%s\n' '{"version":"1.0","createSurface":{"surfaceId":"links","catalogId":"'"$catalog"'","components":[{"id":"root","component":"Row","children":["docs","mail","after"]},{"id":"docs","component":"Button","child":"docsl","action":{"functionCall":{"@call":"openUrl","args":{"url":{"@call":"formatString","args":{"value":"https://docs.example/${/page}"}}}}}},{"id":"docsl","component":"Text","text":"Docs"},{"id":"mail","component":"Button","child":"maill","action":{"functionCall":{"@call":"openUrl","args":{"url":{"@path":"/mail"}}}}},{"id":"maill","component":"Text","text":"Mail"},{"id":"after","component":"Button","child":"afterl","action":{"event":{"name":"after"}}},{"id":"afterl","component":"Text","text":"After"}],"dataModel":{"page":"p-'"$n"'","mail":"mailto:m-'"$n"'@b.example"},"metadata":{"extensions":{"mosey_group":"tasks","mosey_label":"links-'"$n"'"}}}}' >&4
# The surface by its own label, as the rows surface.
linksid() { sed -n 's/^frame id=\([0-9]*\) spoken=".* · links-'"$n"'"$/\1/p' "$log" | tail -1; }
linksshown() { [ -n "$(linksid)" ]; }
waitfor "the links surface" linksshown
lid=$(linksid)
drv press -surface "$lid" -id docs >/dev/null || fail "the driver did not press Docs"
waitfor "the Docs press opened" opens 1
[ "$(cat "$opened")" = "1 https://docs.example/p-$n" ] || fail "the opener got $(cat "$opened"), not 1 https://docs.example/p-$n"
drv press -surface "$lid" -id mail >/dev/null || fail "the driver did not press Mail"
waitfor "the mailto: press refused" grep -q "link refused$" "$log"
drv press -surface "$lid" -id after >/dev/null || fail "the driver did not press After"
waitfor "the After action" acted '"name":"after"'
[ "$(wc -l <"$opened")" -eq 1 ] || fail "the mailto: press opened $(tail -1 "$opened")"
if grep -F '"sourceComponentId":"docs"' "$owner.out" || grep -F '"sourceComponentId":"mail"' "$owner.out"; then
  fail "an openUrl press sent an action to the owner"
fi
nochars
drv focus >/dev/null || fail "the driver did not focus the terminal"
exec 4>&-
waitfor "the owner's end" test -f "$owner.done"
waitfor "the surface gone" grep -q "surface gone id=$sid$" "$log"
rm -f "$XDG_CONFIG_HOME/mosey/layout.jsonl"
finish

# The hosts list (docs/spec/ui.md §7.1, §11, §16) shows only on request:
# plain moseygui shows none, and moseygui -list shows it alone, with no
# session [D: Dan, 2026-12-16]. It is a local surface of localhost, the
# ssh config's Host names and the hosts file, from this machine: its one
# hop is this host, in the local colour. With no session window, it and
# each sessions list get a window of their own, as in separate mode.
# The harness floats them at fixed places (scripts/gui-harness.sh), so
# a window that opens or closes does not move them under a click.
hostsid=18446744073709551615
mkdir -p "$XDG_STATE_HOME/mosey"
printf 'box-%s\n' "$n" >"$XDG_STATE_HOME/mosey/hosts"
# The session window that the sessions list shows, with a marker in its
# shell for the takeover below.
log="$out/moseygui-sessions-window.log"
guisession="gui-sessions-$n"
start
guisession=
guiname="gui-sessions-$n"
wtype "marker=kept-$n" -k Return
waitfor "prompt after the marker" prompt
first=$gui
if grep -q 'hosts list' "$log"; then
  fail "plain moseygui showed the hosts list"
fi
# A HOST with -list is a usage error: the list is of this computer.
status=0
"$bin/moseygui" -list localhost 2>"$out/moseygui-list-host.log" || status=$?
if [ "$status" -eq 0 ] || ! grep -qF 'moseygui: -list shows the hosts of this computer.' "$out/moseygui-list-host.log"; then
  fail "moseygui -list localhost ended with status $status: $(cat "$out/moseygui-list-host.log")"
fi
# The names of one host share a row (ui.md §7.1) [D: Dan, 2026-12-16]:
# boxalias leads where the hosts file's box leads, so the row shows
# boxalias, the first name, with box after it, and a press opens
# boxalias. The config is the harness's own HOME's, never the user's.
case $HOME in "$HARNESS_DIR"/*) ;; *) fail "HOME is not the harness's: $HOME" ;; esac
mkdir -p "$HOME/.ssh"
printf '%s\n' "Host boxalias-$n" "  HostName box-$n" >"$HOME/.ssh/config"
log="$out/moseygui-hosts.log"
env MOSEYGUI_DRIVER=1 SHELL=/bin/sh "$bin/moseygui" -list 2>"$log.stderr" &
gui=$!
record
list=$gui
waitfor "the hosts list" grep -Eq 'hosts list hosts=[0-9]+ rows=[0-9]+$' "$log"
waitfor "the alias's row" grep -qF "surface row id=$hostsid source=row context={\"host\":\"boxalias-$n\"} rect=" "$log"
# A system ssh_config with a line that mosey's own SSH refuses fails
# every name: each then has a row of its own, and the log says why.
# Stock Ubuntu's file resolves, as mosey ignores its
# GSSAPIAuthentication (ssh.md §3.5) [D: Dan, 2026-12-16].
if grep -qF "hosts list: boxalias-$n has a row of its own: " "$log"; then
  fail "the rows of one host: $(grep -F "hosts list: boxalias-$n has a row of its own: " "$log" | sed 's/.*own: //')"
elif grep -qF "surface row id=$hostsid source=row context={\"host\":\"box-$n\"} rect=" "$log"; then
  fail "box-$n has a row of its own beside boxalias-$n"
fi
waitfor "the hosts list's own window" grep -q "surface shown id=$hostsid group=machines place=window mode=separate$" "$log"
# hostswin FIELDS: the jq fields of the hosts window of -list.
hostswin() { swaymsg -t get_tree | jq -r --argjson pid "$list" '.. | objects | select(.pid? == $pid and .app_id? == "mosey.machines") | '"$1"; }
hostsshown() { [ -n "$(hostswin .id)" ]; }
waitfor "the hosts window in sway" hostsshown
[ "$(swaymsg -t get_tree | jq --argjson pid "$list" '[.. | objects | select(.pid? == $pid)] | length')" -eq 1 ] ||
  fail "moseygui -list shows more than the hosts window"
waitfor "the hosts window's frame" grep -Eq "frame id=$hostsid hops=1 claims=0 kind=local colour=#[0-9a-f]{6} off=false$" "$log"
grep -F "frame id=$hostsid spoken=" "$log" | tail -1 | grep -qF "local: $(uname -n) · hosts" ||
  fail "the hosts list's frame says: $(grep -F "frame id=$hostsid spoken=" "$log" | tail -1)"
hoststitle() { hostswin .name | grep -qxF "$(uname -n) · hosts"; }
waitfor "the hosts window's title from its frame" hoststitle
grim "$out/moseygui-hosts.png"
ownalign "$hostsid" hosts
# A click on localhost, the first row, opens its sessions list (ui.md
# §3.7, §7.1): a connection with no terminal to this machine's server,
# whose list is a surface of group sessions, with moseygui's seq for the
# first list (hosts.Seq - 1), in a window of its own. The list has a row
# for the session window's own session, and the fixed row New session.
# A press goes to the server, which only logs it, and moseygui opens the
# new window itself.
id=$hostsid
firstrow() { sed -n "s/.*surface button id=$hostsid source=row rect=\([0-9]*\),\([0-9]*\)-\([0-9]*\),\([0-9]*\)$/\1 \2 \3 \4/p" "$log" | head -1; }
waitfor "the hosts list's first row" sh -c "grep -q 'surface button id=$hostsid source=row rect=' '$log'"
read -r hx hy < <(hostswin '"\(.rect.x) \(.rect.y)"')
read -r x0 y0 x1 y1 <<<"$(firstrow)"
sessid=18446744073709551614
clicksurface $((hx + (x0 + x1) / 2)) $((hy + (y0 + y1) / 2)) grep -q "sessions open host=localhost id=$sessid$" "$log"
grep -q "hosts press host=localhost$" "$log" || fail "no press on localhost in the log"
waitfor "the sessions list's own window" grep -q "surface shown id=$sessid group=sessions place=window mode=separate$" "$log"
# sesswin FIELDS: the jq fields of the sessions window of -list.
sesswin() { swaymsg -t get_tree | jq -r --argjson pid "$list" '.. | objects | select(.pid? == $pid and .app_id? == "mosey.sessions") | '"$1"; }
sessshown() { [ -n "$(sesswin .id)" ]; }
waitfor "the sessions window in sway" sessshown
waitfor "the sessions list's frame" grep -Eq "frame id=$sessid hops=[0-9]+ claims=0 kind=local colour=#[0-9a-f]{6} off=false$" "$log"
ownrow() { grep "sessions list host=localhost names=" "$log" | tail -1 | grep -qF "\"$guiname\""; }
waitfor "the session window's own session in the sessions list" ownrow
id=$sessid
waitfor "the New session row" grep -q "surface button id=$sessid source=new rect=" "$log"
grim "$out/moseygui-sessions.png"
ownalign "$sessid" sessions
# A press on New session opens a new window with a new session on the
# list's host, as `moseygui HOST` does with -new (ui.md §7.1, option C).
# The list then shows one more session. sway gives the new window the
# keys, so exit there ends it.
read -r sx sy < <(sesswin '"\(.rect.x) \(.rect.y)"')
read -r x0 y0 x1 y1 <<<"$(sed -n "s/.*surface button id=$sessid source=new rect=\([0-9]*\),\([0-9]*\)-\([0-9]*\),\([0-9]*\)$/\1 \2 \3 \4/p" "$log" | tail -1)"
listed=$(grep "sessions list host=localhost names=" "$log" | tail -1)
clicksurface $((sx + (x0 + x1) / 2)) $((sy + (y0 + y1) / 2)) grep -q "sessions press host=localhost source=new action=new session=\"\"$" "$log"
waitfor "the New session window's start" grep -qF 'new window args=["-new" "localhost"] from="" dir=""' "$log"
# terminals: the pids of the session windows that are not the first.
terminals() { swaymsg -t get_tree | jq -r --argjson pid "$first" '.. | objects | select(.app_id? == "moseygui" and .pid? != $pid) | .pid'; }
moreterminals() { [ -n "$(terminals)" ]; }
waitfor "the New session window" moreterminals
new=$(terminals | head -1)
follow "$new"
waitfor "the New session window's keys" counted 'keys ready=true' 1
# more: the list shows more sessions than before the press.
more() { [ "$(grep "sessions list host=localhost names=" "$log" | tail -1 | grep -o '"[^"]*"' | wc -l)" -gt "$(echo "$listed" | grep -o '"[^"]*"' | wc -l)" ]; }
waitfor "the new session in the sessions list" more
# newname: the name of the new session, which the list did not have.
newname=$(grep "sessions list host=localhost names=" "$log" | tail -1 | grep -o '"[^"]*"' | grep -vxF -f <(echo "$listed" | grep -o '"[^"]*"') | head -1)
[ -n "$newname" ] || fail "no new name in the sessions list: $(grep "sessions list host=localhost names=" "$log" | tail -1)"
grim "$out/moseygui-sessions-new.png"
wtype "exit" -k Return
waitfor "the New session window's end" gone
nowin() { [ -z "$(terminals)" ]; }
waitfor "the New session window gone from sway" nowin
# The ended session leaves the list. Until then the rows can move, so
# a click on a row waits for it: a press counts at once (ui.md §11).
notlisted() { ! grep "sessions list host=localhost names=" "$log" | tail -1 | grep -qF "$newname"; }
waitfor "the ended session gone from the sessions list" notlisted
# A press on the session window's own row opens a new window that
# attaches to that session by its name, with -s (ui.md §7.1, option C).
# The new window takes the session over (D26), so the first window
# ends. The shell in the new window is the same one: the marker that the
# first window's shell set is still there.
ownrect() { grep -F "surface row id=$sessid source=row context={\"session\":\"$guiname\"} rect=" "$log" | tail -1 | sed -n 's/.* rect=\([0-9]*\),\([0-9]*\)-\([0-9]*\),\([0-9]*\)$/\1 \2 \3 \4/p'; }
read -r x0 y0 x1 y1 <<<"$(ownrect)"
clicksurface $((sx + (x0 + x1) / 2)) $((sy + (y0 + y1) / 2)) grep -q "sessions press host=localhost source=row action=attach session=\"$guiname\"$" "$log"
waitfor "the attach window's start" grep -qF "new window args=[\"-s\" \"$guiname\" \"localhost\"] from=\"\" dir=\"\"" "$log"
# firstgone: the first window has exited (a zombie that the shell has
# not reaped yet counts).
firstgone() { ! kill -0 "$first" 2>/dev/null || grep -q '^State:[[:space:]]*Z' "/proc/$first/status" 2>/dev/null; }
waitfor "the first window's end by the takeover" firstgone
status=0
wait "$first" || status=$?
[ "$status" -ne 0 ] || fail "the first window ended with status 0, not taken over"
attached() { [ -n "$(swaymsg -t get_tree | jq -r '.. | objects | select(.app_id? == "moseygui") | .pid' | head -1)" ]; }
waitfor "the attach window" attached
new=$(swaymsg -t get_tree | jq -r '.. | objects | select(.app_id? == "moseygui") | .pid' | head -1)
follow "$new"
[ "$new" != "$first" ] || fail "the first window did not end"
waitfor "the attach window's keys" counted 'keys ready=true' 2
wtype "echo \$marker" -k Return
waitfor "the session's own shell in the attach window" line "kept-$n"
grim "$out/moseygui-sessions-attach.png"
wtype "exit" -k Return
waitfor "the attach window's end" gone
# A sessions list's window that the user closes ends its connection,
# with END to the server, and a new click on the host opens a new list
# with the next seq (ui.md §7.1, §11).
swaymsg "[pid=$list app_id=^mosey\\.sessions$] kill" >/dev/null
waitfor "the sessions window's close ends its list" grep -q "surface window closed id=$sessid: the sessions list of localhost ends$" "$log"
waitfor "the sessions list's connection closed" grep -q "sessions closed host=localhost id=$sessid$" "$log"
sessid=18446744073709551613
# This time by keyboard only (ui.md §12) [D: Dan, 2026-12-16, step 26
# (8)]. The hosts window takes the keys with the window's focus, and the
# selection is on its first row, localhost. End and Home move the
# selection, and Enter presses the selected row, which opens its
# sessions list.
# focusnow WINDOW SEQ: the last focus line of the window says SEQ.
focusnow() { grep "surface focus id=[0-9]* window=$1$" "$log" | tail -1 | grep -q "id=$2 "; }
# selrow SEQ SOURCE ROW: the last selection line of the surface SEQ
# names SOURCE and ROW, an extended regular expression.
selrow() { grep "surface select id=$1 " "$log" | tail -1 | grep -Eq "source=$2 row=$3 item=[0-9]+$"; }
swaymsg "[pid=$list app_id=^mosey\\.machines$] focus" >/dev/null
waitfor "the hosts list's focus with its window's" focusnow "$hostsid" "$hostsid"
waitfor "the selection on the first host" selrow "$hostsid" row 0
grim "$out/moseygui-hosts-select.png"
wtype -k End
waitfor "the selection on the last host" selrow "$hostsid" row '[1-9][0-9]*'
wtype -k Home
waitfor "the selection on the first host again" selrow "$hostsid" row 0
wtype -k Return
waitfor "the sessions list by Enter" grep -q "sessions open host=localhost id=$sessid$" "$log"
grep -q "hosts key host=localhost$" "$log" || fail "Enter on localhost is not in the log as a key"
waitfor "the second sessions list's own window" grep -q "surface shown id=$sessid group=sessions place=window mode=separate$" "$log"
# The sessions list's window takes the keys too. Tab selects New
# session, and Space presses it: a new window with a new session opens.
# Then, in the list, Shift+Tab goes round to the first session's row.
waitfor "the sessions list's focus with its window's" focusnow "$sessid" "$sessid"
waitfor "the New session row of the second list" grep -q "surface button id=$sessid source=new rect=" "$log"
wtype -k Tab
waitfor "the selection on New session" selrow "$sessid" new 0
pressednew=$(grep -c "sessions press host=localhost source=new action=new session=\"\"$" "$log")
listed=$(grep "sessions list host=localhost names=" "$log" | tail -1)
wtype -k space
waitfor "New session by Space" counted "sessions press host=localhost source=new action=new session=\"\"$" $((pressednew + 1))
waitfor "the New session window by Space" moreterminals
new=$(terminals | head -1)
follow "$new"
waitfor "the new session in the second sessions list" more
swaymsg "[pid=$list app_id=^mosey\\.sessions$] focus" >/dev/null
waitfor "the sessions list's focus again" focusnow "$sessid" "$sessid"
wtype -M shift -k Tab -m shift
waitfor "the selection on the first session" selrow "$sessid" row 0
grim "$out/moseygui-sessions-select.png"
swaymsg "[pid=$new app_id=^moseygui$] focus" >/dev/null
waitfor "the keyboard's New session window's keys" counted 'keys ready=true' 3
wtype "exit" -k Return
waitfor "the keyboard's New session window's end" gone
# The user closes the hosts window: -list ends, and its sessions list
# with it, with END to the server.
swaymsg "[pid=$list app_id=^mosey\\.machines$] kill" >/dev/null
gui=$$
status=0
wait "$list" || status=$?
wait "$recpid" || true
[ "$status" -eq 0 ] || fail "moseygui -list ended with status $status"
grep -q "surface window closed id=$hostsid: the hosts list ends$" "$log" ||
  fail "the hosts window's close did not end the hosts list"
grep -q "sessions list of localhost closed: context canceled" "$log" ||
  fail "moseygui -list did not end its sessions list's connection"
rm -f "$XDG_STATE_HOME/mosey/hosts" "$HOME/.ssh/config"

# The copy question (docs/spec/ui.md §7.4) [D: Dan, 2026-12-16, option
# A]: moseygui with no terminal on stdin shows D7's question as a local
# surface, with No and Yes. The host is a throwaway sshd on 127.0.0.1
# whose PATH has no mosey, under the name nomosey. It shares the
# harness's HOME, so the copy goes to the harness's ~/.local/bin, which
# no other check uses, and goes at the end of each part. The harness
# floats the question's window at a fixed place.
#
# First moseygui -new nomosey, with -F, by keyboard only: No copies
# nothing and records nothing, and moseygui ends with an error. Yes copies mosey, records
# the host in upload-hosts, and the session's prompt shows. Then the
# sessions list of -list: a click on the host asks. No copies nothing,
# and the list does not open; a second click asks again, with a new
# seq, and Yes copies mosey and the list shows. A click resolves the
# host with the default config, so this part needs a system ssh_config
# that resolves (as the rows of one host above).
case $HOME in "$HARNESS_DIR"/*) ;; *) fail "HOME is not the harness's: $HOME" ;; esac
[ ! -e "$HOME/.local/bin/mosey" ] || fail "the harness's ~/.local/bin/mosey is there before the copy"
# The far PATH is one directory with a link to each program of this
# PATH but mosey's own: a directory of PATH can hold mosey beside the
# tools that the probe runs.
farpath="$far/nomosey-bin"
mkdir -p "$farpath"
(
  IFS=:
  for d in $PATH; do
    for f in "$d"/*; do
      name=${f##*/}
      case $name in mosey | moseygui) continue ;; esac
      [ -f "$f" ] && [ -x "$f" ] && [ ! -e "$farpath/$name" ] && ln -s "$f" "$farpath/$name"
    done
  done
) || true
for _ in 1 2 3 4 5 6 7 8 9 10; do
  port=$((20000 + RANDOM % 40000))
  printf '%s\n' "Port $port" "ListenAddress 127.0.0.1" "HostKey $far/host" \
    "PidFile $far/sshd.pid" "AuthorizedKeysFile $far/user.pub" \
    "PasswordAuthentication no" "KbdInteractiveAuthentication no" \
    "StrictModes no" "UsePAM no" "AllowAgentForwarding no" \
    "AllowTcpForwarding no" "X11Forwarding no" \
    "SetEnv HOME=$HOME XDG_RUNTIME_DIR=$XDG_RUNTIME_DIR XDG_STATE_HOME=$XDG_STATE_HOME __NIXOS_SET_ENVIRONMENT_DONE=1 PATH=$farpath SHELL=$far/plainsh" \
    >"$far/sshd_config"
  "$sshd" -t -f "$far/sshd_config" || fail "sshd refuses the throwaway config"
  "$sshd" -D -f "$far/sshd_config" -E "$far/sshd.log" &
  sshdpid=$!
  until listening || ! kill -0 "$sshdpid" 2>/dev/null; do sleep 0.05; done
  listening && break
  wait "$sshdpid" 2>/dev/null || true
  sshdpid=""
done
[ -n "$sshdpid" ] || fail "the throwaway sshd did not listen"
printf '[127.0.0.1]:%s %s\n' "$port" "$(cat "$far/host.pub")" >"$far/known_hosts"
mkdir -p "$HOME/.ssh"
printf '%s\n' "Host nomosey-$n" "  HostName 127.0.0.1" "  Port $port" "  User $USER" \
  "  IdentityFile $far/user" "  IdentitiesOnly yes" "  IdentityAgent none" \
  "  UserKnownHostsFile $far/known_hosts" "  GlobalKnownHostsFile /dev/null" \
  "  StrictHostKeyChecking yes" >"$far/nomosey_config"
cp "$far/nomosey_config" "$HOME/.ssh/config"
uploads="$XDG_STATE_HOME/mosey/upload-hosts"
# conswin FIELDS: the jq fields of the question's window of $gui.
conswin() { swaymsg -t get_tree | jq -r --argjson pid "$gui" '.. | objects | select(.pid? == $pid and .app_id? == "mosey.consent") | '"$1"; }
consshown() { [ -n "$(conswin .id)" ]; }
# ask ANSWER [SHOT]: wait for the question cid of $gui, and press ANSWER
# on it. With SHOT, save a screenshot of the question as SHOT first:
# after a no, the start fails and the windows go.
ask() {
  waitfor "the copy question" grep -q "consent shown id=$cid$" "$log"
  waitfor "the question's own window" grep -q "surface shown id=$cid group=consent place=window mode=separate$" "$log"
  waitfor "the question's window in sway" consshown
  waitfor "the question's frame" grep -Eq "frame id=$cid hops=1 claims=0 kind=local colour=#[0-9a-f]{6} off=false$" "$log"
  waitfor "the question's $1 button" grep -q "surface button id=$cid source=$1 rect=" "$log"
  local cx cy x0 y0 x1 y1
  read -r cx cy < <(conswin '"\(.rect.x) \(.rect.y)"')
  read -r x0 y0 x1 y1 <<<"$(sed -n "s/.*surface button id=$cid source=$1 rect=\([0-9]*\),\([0-9]*\)-\([0-9]*\),\([0-9]*\)$/\1 \2 \3 \4/p" "$log" | tail -1)"
  id=$cid
  if [ -n "${2:-}" ]; then grim "$2"; fi
  clicksurface $((cx + (x0 + x1) / 2)) $((cy + (y0 + y1) / 2)) grep -q "consent answer id=$cid answer=$1$" "$log"
}
# askkeys ANSWER [SHOT]: as ask, by keyboard only (ui.md §7.4, §12)
# [D: Dan, 2026-12-16, step 26 (8), (9)]. The question's window takes
# the keys with the window's focus. It has no List, so nothing is
# selected, and Enter answers the default, yes. For no, Tab selects
# No, the first button, and Space presses it.
askkeys() {
  waitfor "the copy question" grep -q "consent shown id=$cid$" "$log"
  waitfor "the question's window in sway" consshown
  waitfor "the question's $1 button" grep -q "surface button id=$cid source=$1 rect=" "$log"
  waitfor "the question's focus with its window's" grep -q "surface focus id=$cid window=$cid$" "$log"
  if [ -n "${2:-}" ]; then grim "$2"; fi
  if [ "$1" = yes ]; then
    wtype -k Return
  else
    wtype -k Tab
    waitfor "the selection on No" grep -q "surface select id=$cid source=no row=0 item=0$" "$log"
    wtype -k space
  fi
  waitfor "the answer by key" grep -q "consent answer id=$cid answer=$1$" "$log"
  grep -q "consent key id=$cid source=" "$log" || fail "the answer $1 did not come from a key"
}
# nothingcopied: no copy and no record after a no.
nothingcopied() {
  [ ! -e "$HOME/.local/bin/mosey" ] || fail "no copied mosey all the same"
  if grep -qs "@127.0.0.1:$port$" "$uploads"; then fail "no recorded the host"; fi
}
# copied: the copy and the record after a yes.
copied() {
  [ -x "$HOME/.local/bin/mosey" ] || fail "yes copied no mosey"
  grep -qx "$USER@127.0.0.1:$port" "$uploads" || fail "yes did not record the host: $(cat "$uploads" 2>/dev/null)"
}
log="$out/moseygui-consent-new.log"
cid=18446744073709551550
for answer in no yes; do
  rm -f "$screen"
  env MOSEYGUI_DRIVER=1 SHELL=/bin/sh \
    "$bin/moseygui" -predict never -new -- -F "$far/nomosey_config" "nomosey-$n" </dev/null 2>"$log.stderr" &
  gui=$!
record
  shot=""
  [ "$answer" = no ] && shot="$out/moseygui-consent.png"
  if [ "$answer" = no ]; then
    waitfor "the copy question" grep -q "surface button id=$cid source=no rect=" "$log"
    ownalign "$cid" consent
  fi
  askkeys "$answer" "$shot"
  if [ "$answer" = no ]; then
    status=0
    waitgui || status=$?
    [ "$status" -ne 0 ] || fail "moseygui -new nomosey ended with status 0 after no"
    grep -qF "not copying mosey to nomosey-$n" "$log.stderr" || fail "moseygui after no did not say why it ended"
    nothingcopied
  else
    waitfor "the prompt of the session after yes" prompt
    copied
    grim "$out/moseygui-consent-yes.png"
    waitfor "the session window's keys after the question" ready
    wtype "exit" -k Return
    status=0
    waitgui || status=$?
    [ "$status" -eq 0 ] || fail "moseygui -new nomosey ended with status $status after yes"
  fi
done
rm -f "$HOME/.local/bin/mosey" "$uploads"
log="$out/moseygui-consent.log"
env MOSEYGUI_DRIVER=1 SHELL=/bin/sh "$bin/moseygui" -list </dev/null 2>"$log.stderr" &
gui=$!
record
list=$gui
waitfor "the hosts window in sway" hostsshown
waitfor "the hosts list" grep -Eq 'hosts list hosts=[0-9]+ rows=[0-9]+$' "$log"
if grep -qF "hosts list: nomosey-$n has a row of its own: " "$log"; then
  fail "the copy question of a sessions list: $(grep -F "hosts list: nomosey-$n has a row of its own: " "$log" | sed 's/.*own: //')"
fi
answers="no yes"
noroute() { grep -F "surface row id=$hostsid source=row context={\"host\":\"nomosey-$n\"} rect=" "$log" | tail -1 | sed -n 's/.* rect=\([0-9]*\),\([0-9]*\)-\([0-9]*\),\([0-9]*\)$/\1 \2 \3 \4/p'; }
norow() { [ -n "$(noroute)" ]; }
waitfor "the row of the host with no mosey" norow
read -r hx hy < <(hostswin '"\(.rect.x) \(.rect.y)"')
for answer in $answers; do
  if [ "$answer" = no ]; then
    sessid=18446744073709551614 cid=18446744073709551550
  else
    sessid=18446744073709551613 cid=18446744073709551549
  fi
  id=$hostsid
  read -r x0 y0 x1 y1 <<<"$(noroute)"
  clicksurface $((hx + (x0 + x1) / 2)) $((hy + (y0 + y1) / 2)) grep -q "sessions open host=nomosey-$n id=$sessid$" "$log"
  ask "$answer"
  if [ "$answer" = no ]; then
    waitfor "the list's end after no" grep -q "sessions closed host=nomosey-$n id=$sessid$" "$log"
    grep -q "sessions list of nomosey-$n closed: .*not copying mosey to nomosey-$n" "$log" ||
      fail "the list after no ended with: $(grep "sessions list of nomosey-$n closed" "$log")"
    nothingcopied
  else
    waitfor "the sessions list after yes" grep -q "surface shown id=$sessid group=sessions place=window mode=separate$" "$log"
    copied
    waitfor "the sessions window in sway after yes" sessshown
    waitfor "the New session row after yes" grep -q "surface button id=$sessid source=new rect=" "$log"
    grim "$out/moseygui-consent-list.png"
  fi
done
swaymsg "[pid=$list app_id=^mosey\\.machines$] kill" >/dev/null
gui=$$
status=0
wait "$list" || status=$?
wait "$recpid" || true
[ "$status" -eq 0 ] || fail "moseygui -list ended with status $status after the copy question"
# The passphrase question (docs/spec/ui.md §7.5, ssh.md §4.3.1) [D: Dan,
# 2026-12-19]: moseygui with no terminal on stdin asks for the
# passphrase of an encrypted key file on a local surface, with an
# obscured TextField [D: Dan, 2026-12-20]. The host is the same throwaway
# sshd, and the key is the user key, encrypted in a copy. mosey is in the
# harness's ~/.local/bin from the copy above, so no copy question comes.
# The question starts in its field. A wrong passphrase and Enter, which
# the surface binds to OK, ask again with a new seq. The right one goes
# by the pointer: the eye shows the text and hides it again, and a click
# on OK logs in. The buttons sit at the end of their Row (justify end).
# Neither passphrase is in the key log.
pass="right-$n"
cp "$far/user" "$far/enc"
ssh-keygen -q -p -P "" -N "$pass" -f "$far/enc" || fail "ssh-keygen could not encrypt the key"
sed "s|IdentityFile $far/user|IdentityFile $far/enc|" "$far/nomosey_config" >"$far/pass_config"
grep -q "IdentityFile $far/enc" "$far/pass_config" || fail "the passphrase config has no encrypted key"
log="$out/moseygui-passphrase.log"
rm -f "$screen"
env MOSEYGUI_DRIVER=1 SHELL=/bin/sh \
  "$bin/moseygui" -predict never -new -- -F "$far/pass_config" "nomosey-$n" </dev/null 2>"$log.stderr" &
gui=$!
record
# passrect SOURCE: the newest rectangle of that button of the question
# pid, from its window's top left, as "X0 Y0 X1 Y1".
passrect() { sed -n "s/.*surface button id=$pid source=$1 rect=\([0-9]*\),\([0-9]*\)-\([0-9]*\),\([0-9]*\)$/\1 \2 \3 \4/p" "$log" | tail -1; }
# passclick SOURCE CHECK...: click the middle of that button, and wait
# until CHECK holds.
passclick() {
  local cx cy x0 y0 x1 y1 src=$1
  shift
  read -r cx cy < <(conswin '"\(.rect.x) \(.rect.y)"')
  read -r x0 y0 x1 y1 <<<"$(passrect "$src")"
  clicksurface $((cx + (x0 + x1) / 2)) $((cy + (y0 + y1) / 2)) "$@"
}
# Each try has its own seq, one less each time. The seqs are past
# bash's arithmetic, so they are written out.
for try in wrong right; do
  pid=18446744073709551486
  [ "$try" = wrong ] || pid=18446744073709551485
  waitfor "the passphrase question" grep -q "passphrase shown id=$pid$" "$log"
  waitfor "the question's own window" grep -q "surface shown id=$pid group=consent place=window mode=separate$" "$log"
  waitfor "the question's window in sway" consshown
  waitfor "the question's focus with its window's" grep -q "surface focus id=$pid window=$pid$" "$log"
  waitfor "the selection in the field" grep -q "surface select id=$pid source=field row=0 item=0$" "$log"
  if [ "$try" = wrong ]; then
    # The driver types the wrong one and presses Enter, through the
    # handlers that the keyboard reaches. Its tree shows the field's
    # dots, never the text (docs/spec/driver.md §6). The right one comes
    # from the keyboard, through Wayland, below.
    drv type -window "$pid" "wrong-$n" || fail "the driver did not type into the field"
    wrong="wrong-$n"
    dots=$(printf '•%.0s' $(seq ${#wrong}))
    # The act ran before the frame that the tree is read from. A window
    # that draws no frame in 5 s gives its last tree, marked stale
    # (docs/spec/driver.md §5), so the step reads it again until a frame
    # came. The tree is OUT/moseygui-tree-passphrase.json.
    tree="$out/moseygui-tree-passphrase.json"
    freshtree() { drv tree -window "$pid" >"$tree" && [ "$(jq -r '.windows[0].stale // false' "$tree")" = false ]; }
    waitfor "a tree of the question from a new frame" freshtree
    field=$(jq -r '.. | objects | select(.kind? == "TextField") | .value' "$tree")
    [ "$field" = "$dots" ] || fail "the driver's tree shows the field as $field, not $dots"
    # The eye shows the text to the user, but not to the driver: the
    # tree keeps the dots. A screenshot works, as for the user. A press
    # by id shows it, and a click on the eye's place hides it again.
    drv press -window "$pid" -surface "$pid" -id field.eye || fail "the driver did not press the eye"
    waitfor "the eye's press by the driver" grep -q "surface field id=$pid source=field shown=true$" "$log"
    drv tree -window "$pid" >"$tree.shown"
    [ "$(jq -r '.. | objects | select(.kind? == "TextField") | "\(.value) \(.revealed)"' "$tree.shown")" = "$dots true" ] ||
      fail "the driver's tree with the eye open: $(cat "$tree.shown")"
    drv screenshot -window "$pid" "$out/moseygui-shown.png" ||
      fail "the driver gave no screenshot with the eye open"
    read -r ex ey < <(jq -r '.. | objects | select(.kind? == "Eye") | .rect | "\(.x + (.w / 2 | floor)) \(.y + (.h / 2 | floor))"' "$tree.shown")
    drv click -window "$pid" "$ex" "$ey" || fail "the driver did not click the eye"
    waitfor "the eye's click by the driver" grep -q "surface field id=$pid source=field shown=false$" "$log"
    if grep -qF "wrong-$n" "$tree" "$tree.shown"; then fail "the driver's tree holds the passphrase"; fi
    drv key -window "$pid" Enter || fail "the driver did not press Enter"
    waitfor "the $try passphrase's answer" grep -q "passphrase answer id=$pid given=true$" "$log"
    grep -q "passphrase key id=$pid source=root action=ok$" "$log" || fail "the $try passphrase did not come from Enter"
    continue
  fi
  wtype "$pass"
  # The text shows as dots after the frame that it brought; the eye and
  # OK are where that frame drew them.
  waitfor "the field's eye" grep -q "surface button id=$pid source=field.eye rect=" "$log"
  waitfor "the question's OK button" grep -q "surface button id=$pid source=ok rect=" "$log"
  grim "$out/moseygui-passphrase.png"
  ownalign "$pid" passphrase
  read -r _ _ okx1 _ <<<"$(passrect ok)"
  read -r cancelx0 _ _ _ <<<"$(passrect cancel)"
  width=$(conswin .rect.width)
  [ "$cancelx0" -gt $((width / 2)) ] && [ "$okx1" -gt $((width - 64)) ] ||
    fail "the buttons are not at the end of their row: cancel from $cancelx0, OK to $okx1, in $width"
  passclick field.eye grep -q "surface field id=$pid source=field shown=true$" "$log"
  passclick field.eye grep -q "surface field id=$pid source=field shown=false$" "$log"
  passclick ok grep -q "passphrase answer id=$pid given=true$" "$log"
  grep -q "passphrase press id=$pid source=ok action=ok$" "$log" || fail "the $try passphrase did not come from a click on OK"
done
waitfor "the prompt of the session after the passphrase" prompt
if grep -qF -e "$pass" -e "wrong-$n" "$log" "$log.stderr"; then fail "the key log holds a passphrase"; fi
nochars
waitfor "the session window's keys after the question" ready
wtype "exit" -k Return
status=0
waitgui || status=$?
[ "$status" -eq 0 ] || fail "moseygui -new with an encrypted key ended with status $status"
# UI forwarding is an opt-in for each connection (docs/spec/ui.md §3.4,
# ssh.md §3.11) [D: Dan, 2026-12-16, step 26]. The same host, through
# the same throwaway sshd, with MoseyForwardUI refuse (the default),
# then allow [D: Dan, 2026-12-19: no ask]. A test owner in the remote
# session's shell creates a surface. With refuse, the hello has no ui:
# the client's log says so, and no surface shows. With allow, the
# owner's surface shows in a window of its own (separate mode, the
# default), and moseygui asks nothing. mosey is in the harness's
# ~/.local/bin from the copy above, so no copy question comes.
clientlog="$XDG_STATE_HOME/mosey/client.log"
# hostsurface: the key log shows the owner's surface.
hostsurface() { grep -q "surface shown id=[0-9]* group=tasks " "$log"; }
# focusmain: give the session's window the keyboard focus back, and wait
# until it has the keys. lastfocused: the key log's last word on the
# window's focus is true.
lastfocused() { grep "window focused=" "$log" | tail -1 | grep -q "focused=true$"; }
focusmain() {
  swaymsg "[pid=$gui app_id=^moseygui\$] focus" >/dev/null
  waitfor "the session's window focused" lastfocused
  waitfor "the session's window's keys" ready
}
for mode in refuse allow; do
  cfg="$far/ui-$mode"
  { echo "IgnoreUnknown Mosey*"; cat "$far/nomosey_config"; } >"$cfg"
  [ "$mode" = refuse ] || echo "  MoseyForwardUI allow" >>"$cfg"
  log="$out/moseygui-ui-$mode.log"
  rm -f "$screen"
  env MOSEYGUI_DRIVER=1 SHELL=/bin/sh \
    "$bin/moseygui" -predict never -new -- -F "$cfg" "nomosey-$n" </dev/null 2>"$log.stderr" &
  gui=$!
record
  waitfor "the prompt of the $mode session" prompt
  waitfor "the $mode window's keys" ready
  owner="$HARNESS_DIR/owner-$mode"
  mkfifo "$owner.in"
  exec 4<>"$owner.in"
  wtype "($HARNESS_DIR/tools/uiowner \"\$MOSEY_UI\" <$owner.in >$owner.out; touch $owner.done) &" -k Return
  waitfor "prompt after the owner's start" prompt
  printf '%s\n' '{"version":"1.0","createSurface":{"surfaceId":"far","catalogId":"'"$catalog"'","components":[{"id":"root","component":"Column","children":["t"]},{"id":"t","component":"Text","text":"from the host"}],"metadata":{"extensions":{"mosey_group":"tasks","mosey_label":"ui-'"$mode"'"}}}}' >&4
  if [ "$mode" = allow ]; then
    waitfor "the host's surface with allow" hostsurface
    grep -q "surface shown id=[0-9]* group=tasks place=window mode=separate$" "$log" ||
      fail "the host's surface with allow is not in a window of its own"
    if grep -q "consent shown" "$log"; then fail "moseygui asked a question with allow"; fi
    # sway gives the surface's new window the focus. Wait for it, so
    # that the focus does not move while the keys below are typed.
    sid=$(sed -n 's/.*surface shown id=\([0-9]*\) group=tasks .*/\1/p' "$log" | tail -1)
    waitfor "the focus on the host surface's window" grep -q "surface window id=$sid focused=true$" "$log"
    grim "$out/moseygui-ui-allow.png"
  else
    grep "no ui offered: MoseyForwardUI is refuse" "$clientlog" | grep -qF "host=nomosey-$n" ||
      fail "the client's log does not say that refuse offers no ui"
    # The terminal still works, and by then no surface showed.
    focusmain
    wtype "echo ui-$mode-$n" -k Return
    waitfor "the terminal after $mode" line "ui-$mode-$n"
    if hostsurface; then fail "a surface showed with $mode"; fi
  fi
  exec 4>&-
  # The surface goes with its owner, and its window with it: wait for
  # that before the session's window takes the keys back.
  if [ "$mode" = allow ]; then
    waitfor "the host's surface gone" grep -q "surface gone id=$sid$" "$log"
  fi
  focusmain
  wtype "exit" -k Return
  status=0
  waitgui || status=$?
  [ "$status" -eq 0 ] || fail "moseygui with $mode ended with status $status"
  if [ "$mode" = refuse ] && hostsurface; then fail "a surface showed with $mode"; fi
done
stopssh
rm -f "$HOME/.ssh/config" "$HOME/.local/bin/mosey" "$uploads"

# The UI's surfaces in separate mode (docs/spec/ui.md §11, §12, §13,
# §16). With no layout file the built-in layout is separate: the window
# shows only the terminal, and a surface of a group with no place gets a
# window of its own, in the same process. Its title bar is its frame, so
# sway finds it by its title, which ends with the surface's label. sway
# gives the new window the keyboard focus, but the surface gets no keys:
# a key is dropped and logged. A click on its button gives the owner its
# action, and does not give the surface the focus; a press off the
# buttons does. When the user closes the window, the surface is hidden,
# and it goes when the owner ends.
log="$out/moseygui-separate.log"
start
grep -q 'layout mode=separate$' "$log" || fail "with no layout file the mode is not separate"
owner="$HARNESS_DIR/owner-separate"
mkfifo "$owner.in"
exec 5<>"$owner.in"
wtype "($HARNESS_DIR/tools/uiowner \"\$MOSEY_UI\" <$owner.in >$owner.out; touch $owner.done) &" -k Return
waitfor "prompt after the owner's start" prompt
label="separate-$n"
printf '%s\n' '{"version":"1.0","createSurface":{"surfaceId":"hosts","catalogId":"'"$catalog"'","components":[{"id":"root","component":"Column","children":["title","list","buttons"]},{"id":"title","component":"Text","text":"Machines","variant":"title"},{"id":"list","component":"List","children":{"componentId":"host","path":"/hosts"}},{"id":"host","component":"Text","text":{"@path":"name"}},{"id":"buttons","component":"Row","children":["open","close"]},{"id":"open","component":"Button","child":"openLabel","variant":"primary","action":{"event":{"name":"open","context":{"host":{"@path":"/hosts/1/name"}}}}},{"id":"openLabel","component":"Text","text":"Open"},{"id":"close","component":"Button","child":"closeLabel","action":{"event":{"name":"close"}}},{"id":"closeLabel","component":"Text","text":"Close"}],"dataModel":{"hosts":[{"name":"localhost"},{"name":"far-'"$n"'"}]},"metadata":{"extensions":{"mosey_group":"tasks","mosey_label":"'"$label"'"}}}}' >&5
surfaceid() { sed -n 's/.*surface shown id=\([0-9]*\) group=tasks place=window mode=separate$/\1/p' "$log" | tail -1; }
waitfor "the surface's own window" surfaced
id=$(surfaceid)
waitfor "the surface's frame" grep -Eq "frame id=$id hops=1 claims=0 kind=local colour=#[0-9a-f]{6} off=false$" "$log"
# swin FIELDS: the jq fields of the surface's window, or nothing. Its
# app_id is mosey. and its group (ui.md §11).
swin() { swaymsg -t get_tree | jq -r --arg l "$label" '.. | objects | select(.app_id? == "mosey.tasks" and ((.name // "") | endswith($l))) | '"$1" | head -1; }
swinshown() { [ -n "$(swin .id)" ]; }
waitfor "the surface's window in sway" swinshown
windows=$(swaymsg -t get_tree | jq '[.. | objects | select(.app_id? == "moseygui" or .app_id? == "mosey.tasks")] | length')
[ "$windows" -eq 2 ] || fail "separate mode shows $windows windows; want the session's and the surface's"
# The surface's window takes the keys when the window manager gives it
# the focus, as any app's window does (ui.md §12) [D: Dan, 2026-12-16,
# step 26 (5)].
waitfor "the surface window's keyboard focus" grep -q "surface window id=$id focused=true$" "$log"
waitfor "the surface's focus with its window's" hasfocus "$id" "$id"
waitfor "the focus ring on the surface's window" grep -q "surface ring id=$id window=$id$" "$log"
wtype "q"
waitfor "the key dropped with the focus" grep -q "surface key id=$id dropped: no field takes it$" "$log"
# The layout's keys act in a surface's own window too: Ctrl+0,
# zoomReset, is the layout's, so the surface does not get it, and it
# acts on a terminal, which this window does not have.
wtype -M ctrl 0 -m ctrl
waitfor "the layout's key in the surface's window" grep -q "surface window id=$id local action=zoomReset: no terminal here$" "$log"
waitfor "the open button" buttonshown open
read -r x0 y0 x1 y1 <<<"$(buttonrect open)"
grim "$out/moseygui-separate.png"
read -r sx sy < <(swin '"\(.rect.x) \(.rect.y)"')
clicksurface $((sx + (x0 + x1) / 2)) $((sy + (y0 + y1) / 2)) acted '"name":"open"'
grep -F '"name":"open"' "$owner.out" | grep -qF "\"host\":\"far-$n\"" ||
  fail "the action line is: $(grep -F '"name":"open"' "$owner.out")"
grim "$out/moseygui-separate-focus.png"
# A click in the session's window gives it the keyboard back, and the
# surface loses the focus with its window's.
read -r mx my < <(swaymsg -t get_tree | jq -r --argjson pid "$gui" '.. | objects | select(.pid? == $pid and (.app_id // "" | startswith("mosey.") | not)) | "\(.rect.x) \(.rect.y)"' | head -1)
rawpointer move $((mx + 40)) $((my + $(barh) + 40))
rawpointer press left
rawpointer release left
waitfor "the surface's focus gone with its window's" grep -q "surface focus id=0 window=$id$" "$log"
waitfor "the session window's keys" ready
wtype "echo after-separate-$n" -k Return
waitfor "the terminal's keys in separate mode" line "after-separate-$n"
# The user closes the surface's window: it stays hidden, with no window.
swaymsg "[con_id=$(swin .id)] kill" >/dev/null
waitfor "the hidden surface" grep -q "surface window closed id=$id: hidden" "$log"
swingone() { [ -z "$(swin .id)" ]; }
waitfor "the surface's window gone" swingone
# The owner deletes the hidden surface, then creates it again: a new
# window opens. sway moves it to another workspace, where it gets no
# frames, and the owner deletes it there: moseygui closes the window all
# the same (ui.md §11).
printf '%s\n' '{"version":"1.0","deleteSurface":{"surfaceId":"hosts"}}' >&5
waitfor "the hidden surface gone" grep -q "surface gone id=$id$" "$log"
printf '%s\n' '{"version":"1.0","createSurface":{"surfaceId":"hosts","catalogId":"'"$catalog"'","components":[{"id":"root","component":"Text","text":"again"}],"metadata":{"extensions":{"mosey_group":"tasks","mosey_label":"'"$label"'"}}}}' >&5
again() { local i; i=$(surfaceid); [ -n "$i" ] && [ "$i" != "$id" ]; }
waitfor "the surface's new window" again
id=$(surfaceid)
waitfor "the new window in sway" swinshown
swaymsg "[con_id=$(swin .id)] move to workspace hidden-$n" >/dev/null
printf '%s\n' '{"version":"1.0","deleteSurface":{"surfaceId":"hosts"}}' >&5
waitfor "the deleted surface gone" grep -q "surface gone id=$id$" "$log"
waitfor "the window of the deleted surface closed on another workspace" swingone
exec 5>&-
waitfor "the owner's end" test -f "$owner.done"
waitfor "the session window's keys after the surface windows" ready
# The window lost the keyboard focus to the surface's window on purpose,
# so finish's check of the focus does not apply.
wtype "exit" -k Return
status=0
waitgui || status=$?
[ "$status" -eq 0 ] || fail "moseygui ended with status $status in separate mode"

# The watch of the layout file (docs/spec/ui.md §11): a change applies at
# once, with no restart. A refused file keeps the layout that shows and
# puts the error in the white bar; a good file gives its mode; with the
# file gone, the built-in layout is back. Each step waits for the key
# log line of the file event's result, never for a time.
log="$out/moseygui-watch.log"
start
waitfor "the watch of the layout file" grep -q 'layout watched$' "$log"
separates() { grep -c 'layout mode=separate$' "$log" || true; }
before=$(separates)
printf '%s\n' 'not a layout' >"$XDG_CONFIG_HOME/mosey/layout.jsonl"
waitfor "the refused layout file" grep -q 'layout refused: ' "$log"
waitfor "the error in the white bar" grep -q 'white bar text="reading the layout file ' "$log"
grim "$out/moseygui-watch-refused.png"
printf '%s\n' '{"version":"1.0","createSurface":{"surfaceId":"layout","catalogId":"'"$catalog"'","components":[{"id":"root","component":"Row","children":["terminal","side"]},{"id":"terminal","component":"Terminal","weight":3},{"id":"side","component":"Column","children":["surfaces"],"weight":1},{"id":"surfaces","component":"Surfaces","group":""}],"metadata":{"extensions":{"mosey_mode":"combined"}}}}' \
  >"$XDG_CONFIG_HOME/mosey/layout.jsonl"
waitfor "the changed layout file" grep -q 'layout mode=combined$' "$log"
waitfor "the white bar gone" grep -q 'white bar text=""$' "$log"
rm -f "$XDG_CONFIG_HOME/mosey/layout.jsonl"
sepagain() { [ "$(separates)" -gt "$before" ]; }
waitfor "the built-in layout after the file went" sepagain

# The watch of the theme file (docs/spec/ui.md §7.2), in the same watch:
# a refused file keeps the theme and puts the error in the white bar; a
# good one applies at once; with the file gone, the built-in theme is
# back.
clears() { grep -c 'white bar text=""$' "$log" || true; }
cleared=$(clears)
printf '%s\n' '{"color":' >"$XDG_CONFIG_HOME/mosey/theme.json"
waitfor "the refused theme file" grep -q 'theme refused: ' "$log"
waitfor "the theme error in the white bar" grep -q 'white bar text="reading the theme file ' "$log"
# The $ names are the format's, not the shell's.
# shellcheck disable=SC2016
printf '%s\n' '{"color":{"$type":"color","primary":{"$value":"#ff0000"}}}' >"$XDG_CONFIG_HOME/mosey/theme.json"
waitfor "the changed theme file" grep -q 'theme primary=#ff0000$' "$log"
clearagain() { [ "$(clears)" -gt "$cleared" ]; }
waitfor "the white bar gone after the theme" clearagain
grim "$out/moseygui-watch-theme.png"
rm -f "$XDG_CONFIG_HOME/mosey/theme.json"
waitfor "the built-in theme after the file went" grep -q 'theme primary=#5fe3b8$' "$log"
finish

echo "gui-smoke: ok (hello-$n, Ctrl+C, font zoom, kitty keys, mouse, selection, scrollback, alternate-screen wheel, paste, clipboard, links, menu, file drop, focus reports, OSC 52, bell, title bar, window buttons, program status, the urgency hint, cursor blink, cursor shapes, new window, hand-up, the typed bar of path A and B, new window through a jump host, -J, surfaces in combined and separate mode, the hosts list of -list, the copy question, the passphrase question, the align of own surfaces, fields in a List's rows, a FileChooser, checks and a call in a context, openUrl, MoseyForwardUI refuse and allow, the layout and theme files' watch); screenshots in $out"

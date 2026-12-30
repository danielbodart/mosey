#!/usr/bin/env bash
# The AT-SPI check of moseygui (docs/spec/accessibility.md §7), in the
# headless harness. It starts a private accessibility bus and the
# registry, starts moseygui -list with AT_SPI_BUS_ADDRESS, and reads the
# hosts list through libatspi, the library of Orca (pyatspi,
# scripts/a11y-client.py). It checks the tree, the frame's facts as
# text, and a press of the localhost row through Action.DoAction, which
# opens the sessions list as a click does. In a local session it checks
# the terminal's name, its text, its text and caret events, that it has
# the focus, and a long command that wraps. It saves the tree as OUT/a11y-tree.txt.
#
# usage: scripts/gui-a11y.sh [BIN [OUT]]
#   BIN: the directory with moseygui and the static mosey. Default:
#        dist/linux-amd64.
#   OUT: where the results go. Default: dist/gui-a11y.
#
# The harness has no session bus, so moseygui finds the bus through
# AT_SPI_BUS_ADDRESS, as Qt does too. The status on the session bus is
# checked by the tests of cmd/moseygui/internal/atspibus.
set -euo pipefail

root=$(git -C "$(dirname "$0")" rev-parse --show-toplevel)
bin=$(realpath "${1:-$root/dist/linux-amd64}")
out=${2:-$root/dist/gui-a11y}
mkdir -p "$out"
out=$(realpath "$out")

# Outside the harness, start it and run this script again inside it.
if [ -z "${HARNESS_DIR:-}" ]; then
  HARNESS_MOSEY="$bin/mosey" exec "$root/scripts/gui-harness.sh" "$0" "$bin" "$out"
fi

nixout() { nix-build --no-out-link "$root/nix/gui-build.nix" -A "$1" 2>/dev/null; }
dbus=$(nixout dbus) atspi=$(nixout at-spi2-core) gi=$(nixout gobject-introspection) py=$(nixout a11y-python)

log="$out/moseygui.log"
busdir="$HARNESS_DIR/a11y"
mkdir -p "$busdir"
buspid="" regpid="" gui="" recpid="" listgui="" listrec="" listener=""
stop() {
  for p in "$gui" "$recpid" "$listgui" "$listrec" "$listener" "$regpid" "$buspid"; do
    [ -z "$p" ] || kill "$p" 2>/dev/null || true
  done
}
fail() {
  echo "gui-a11y: $*" >&2
  echo "--- moseygui's driver log:" >&2
  cat "$log" >&2 || true
  echo "--- moseygui's stderr:" >&2
  cat "$log.stderr" >&2 || true
  echo "--- the bus and the registry:" >&2
  cat "$busdir/bus.log" "$busdir/registry.log" >&2 || true
  stop
  exit 1
}
trap stop EXIT

# waitfor DESCRIPTION COMMAND...: run COMMAND until it succeeds. The
# limit only ends a failed run.
waitfor() {
  local what=$1 deadline=$((SECONDS + 60))
  shift
  until "$@"; do
    [ "$SECONDS" -lt "$deadline" ] || fail "no $what after 60 s"
    sleep 0.05
  done
}

# The accessibility bus, as at-spi-bus-launcher makes it: only this uid
# connects (EXTERNAL), and anything may be sent, received and owned. Its socket is
# in /tmp, as the launcher's: the harness's directory can make a socket
# path that is too long. The launcher itself is not used, because it
# runs the dbus-daemon of a NixOS system path.
cat >"$busdir/bus.conf" <<EOF
<!DOCTYPE busconfig PUBLIC "-//freedesktop//DTD D-Bus Bus Configuration 1.0//EN"
 "http://www.freedesktop.org/standards/dbus/1.0/busconfig.dtd">
<busconfig>
  <type>accessibility</type>
  <listen>unix:dir=/tmp</listen>
  <auth>EXTERNAL</auth>
  <policy context="default">
    <allow send_destination="*"/>
    <allow receive_type="method_call"/>
    <allow receive_type="method_return"/>
    <allow receive_type="error"/>
    <allow receive_type="signal"/>
    <allow own="*"/>
  </policy>
</busconfig>
EOF
"$dbus/bin/dbus-daemon" --config-file="$busdir/bus.conf" --nofork --print-address=1 \
  >"$busdir/address" 2>"$busdir/bus.log" &
buspid=$!
waitfor "the accessibility bus" test -s "$busdir/address"
address=$(head -1 "$busdir/address")

# The registry, started here and not by the bus: it reads the bus's
# address from AT_SPI_BUS_ADDRESS, which an activation by the bus does
# not give it.
env AT_SPI_BUS_ADDRESS="$address" "$atspi/libexec/at-spi2-registryd" >"$busdir/registry.log" 2>&1 &
regpid=$!
registered() {
  "$dbus/bin/dbus-send" --bus="$address" --print-reply --dest=org.freedesktop.DBus / \
    org.freedesktop.DBus.NameHasOwner string:org.a11y.atspi.Registry 2>/dev/null | grep -q 'boolean true'
}
waitfor "the registry" registered

# client ARGS...: scripts/a11y-client.py on the bus.
client() {
  env AT_SPI_BUS_ADDRESS="$address" GI_TYPELIB_PATH="$atspi/lib/girepository-1.0:$gi/lib/girepository-1.0" \
    "$py/bin/python3" -I "$root/scripts/a11y-client.py" "$@"
}

# moseygui -list: the hosts list, a surface with a row for each host.
env MOSEYGUI_DRIVER=1 SHELL=/bin/sh AT_SPI_BUS_ADDRESS="$address" "$bin/moseygui" -list 2>"$log.stderr" &
gui=$!
: >"$log"
"$bin/moseygui" -driver -pid "$gui" events >>"$log" 2>&1 &
recpid=$!
waitfor "the bridge" grep -q 'accessibility bridge on=true$' "$log"
waitfor "the hosts list" grep -Eq 'hosts list hosts=[0-9]+ rows=[0-9]+$' "$log"

# The tree: the hosts window, its frame's facts as text, and a
# button for the localhost row.
host=$(uname -n)
tree() { client tree >"$out/a11y-tree.txt" 2>"$out/a11y-client.log"; }
hasrow() { tree && grep -q "^ *button 'localhost" "$out/a11y-tree.txt"; }
waitfor "the localhost row in the tree" hasrow
grep -q "^application 'moseygui'" "$out/a11y-tree.txt" || fail "no application: $(cat "$out/a11y-tree.txt")"
grep -q "^  frame '" "$out/a11y-tree.txt" || fail "no frame: $(cat "$out/a11y-tree.txt")"
grep -qF "label 'local: $host · hosts' [enabled sensitive showing visible] text='local: $host · hosts'" "$out/a11y-tree.txt" ||
  fail "the frame's facts are not text: $(cat "$out/a11y-tree.txt")"

# A press through AT-SPI goes where a click goes: the sessions list of
# localhost opens.
[ "$(client press button localhost)" = True ] || fail "DoAction did not press the row"
waitfor "the sessions list" grep -q 'sessions open host=localhost id=' "$log"
# frames: the tree shows a second window, the sessions list's.
frames() { tree && [ "$(grep -c "^  frame '" "$out/a11y-tree.txt")" -ge 2 ]; }
waitfor "the sessions list's window in the tree" frames

# The terminal's name and the bar's facts (accessibility.md §3): a
# session on this machine is "Terminal on HOST". A nested client's
# remote mark, printed here as the nested client writes it, makes the
# keys' host the claim, so the name says that host once. read holds the
# shell, so that its prompt does not set the title again; a nested root
# mark adds "as root" [D: Dan, 2026-12-28]. Path A and path B with a
# real sshd are checked through the driver's typed bar in gui-smoke.sh;
# the name is built from those fields (internal/gui/atspi).
# The hosts list stays open: stop ends it at the exit.
listgui=$gui listrec=$recpid
log="$out/moseygui-term.log"
env MOSEYGUI_DRIVER=1 SHELL=/bin/sh AT_SPI_BUS_ADDRESS="$address" "$bin/moseygui" -predict never -new localhost 2>"$log.stderr" &
gui=$!
: >"$log"
"$bin/moseygui" -driver -pid "$gui" events >>"$log" 2>&1 &
recpid=$!
waitfor "the bridge of the session" grep -q 'accessibility bridge on=true$' "$log"
named() { tree && grep -qF "terminal '$1' " "$out/a11y-tree.txt"; }
waitfor "the local terminal's name" named "Terminal on $host"
# typeline TEXT: the driver types TEXT and Enter in the session.
typeline() {
  [ -z "$1" ] || "$bin/moseygui" -driver -pid "$gui" type "$1" || fail "the driver did not type"
  "$bin/moseygui" -driver -pid "$gui" key Enter || fail "the driver did not press Enter"
}
# The terminal's text (accessibility.md §4): a reader hears the typed
# command and its output as text-changed events, reads the text, and
# finds the caret at the prompt. The terminal is the focused object, as
# Orca's terminal script needs.
events="$out/a11y-events.txt"
# A file of an earlier run must not pass for this listener's.
rm -f "$events"
# Not through client(): a function in the background is a subshell, so
# $! would be the subshell and a kill would leave python running. env
# execs python in its own process, so $! is python.
env AT_SPI_BUS_ADDRESS="$address" GI_TYPELIB_PATH="$atspi/lib/girepository-1.0:$gi/lib/girepository-1.0" \
  "$py/bin/python3" -I "$root/scripts/a11y-client.py" listen "$events" 2>"$out/a11y-listen.log" &
listener=$!
waitfor "the event listener" grep -qsx listening "$events"
typeline "echo hello"
inserted() { grep -q "^object:text-changed:insert .*hello" "$events"; }
waitfor "a text-changed insert of hello" inserted
output() { client text terminal "Terminal on" >"$out/a11y-text.txt" && grep -qx hello "$out/a11y-text.txt"; }
waitfor "the output line in the terminal's text" output
grep -q '^object:text-caret-moved ' "$events" || fail "no caret event: $(cat "$events")"
prompt() { [[ "$(client before-caret terminal "Terminal on")" == *'$ ' ]]; }
waitfor "the caret after the new prompt" prompt
[ "$(client focused)" = "terminal 'Terminal on $host'" ] || fail "the focused object: $(client focused)"
# A command longer than a row wraps (accessibility.md §4.1): its rows
# join with no line feed, and a line is still one drawn row.
long=$(printf 'w%.0s' {1..300})
typeline ": $long"
joined() { client text terminal "Terminal on" >"$out/a11y-wrap.txt" && grep -qF ": $long" "$out/a11y-wrap.txt"; }
waitfor "the long command with no line feed at the wrap" joined
client rows terminal "Terminal on" ": $long" >"$out/a11y-rows.txt" || fail "no rows: $(cat "$out/a11y-rows.txt")"
{ read -r s1 e1 first && read -r s2 e2 second; } <"$out/a11y-rows.txt"
[[ $first == *"w'" && $second =~ ^\'w+\'$ && $s2 == "$e1" && $e2 -gt $s2 && $s1 -lt $e1 ]] ||
  fail "the lines across the wrap: $(cat "$out/a11y-rows.txt")"
kill "$listener" 2>/dev/null || true
listener=""
typeline "printf '\\033]666;vte.ext.mosey.remote=far-host\\033\\\\\\033]2;far-title\\033\\\\'; read -r x"
waitfor "the nested terminal's name" named "Terminal on far-host"
[ "$(client describe terminal "Terminal on far-host")" = far-title ] ||
  fail "the terminal's description: $(client describe terminal "Terminal on far-host")"
# The bar's facts change in their own update, after the terminal's
# name, so a tree that names the terminal can still show the old panel.
remotefacts() { tree && grep -qF "panel 'remote: " "$out/a11y-tree.txt"; }
waitfor "the bar's remote facts" remotefacts
facts=$(grep -F "panel 'remote: " "$out/a11y-tree.txt" | head -1) || fail "no remote facts: $(cat "$out/a11y-tree.txt")"
[ "$(grep -o "far-host" <<<"$facts" | wc -l)" -eq 1 ] && [ "$(grep -oF "$host" <<<"$facts" | wc -l)" -eq 1 ] ||
  fail "the bar's facts do not name each host once: $facts"
typeline "" # ends the read
typeline "printf '\\033]666;vte.ext.mosey.root=1\\033\\\\'"
waitfor "the root claim in the name" named "Terminal on far-host as root"
typeline exit
wait "$gui" || fail "the session's moseygui ended with an error"
gui=""
echo "gui-a11y: the tree is in $out/a11y-tree.txt"

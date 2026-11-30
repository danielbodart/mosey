#!/usr/bin/env bash
# Starts moseygui on a new local session in the headless harness, types
# into it, and saves a screenshot to $1.
# Run it as: scripts/headless.sh scripts/smoke.sh OUT.png
set -euo pipefail
out=${1:?usage: smoke.sh OUT.png}
S8_HEAPPROFILE="${out%.png}.heap" S8_STATS=1 SHELL=/bin/sh bin/moseygui -remote "$PWD/bin/mosey" -new 2>"${out%.png}.log" &
pid=$!
sleep 3
wtype 'printf "\033[1;31mred \033[42mgreen-bg\033[0m \033[4munder\033[0m ok\n"; ls --color=always /'
wtype -k Return
sleep 1
for c in e c h o ' ' t y p e d; do wtype "$c"; sleep 0.1; done
wtype -k Return
sleep 1
grim "$out"
sleep 22
# End the session, so that no test session is left on the machine.
wtype 'exit'
wtype -k Return
sleep 1
kill "$pid" 2>/dev/null || true
wait "$pid" 2>/dev/null || true
cp -r "$HOME/.local/state" "${out%.png}-state" 2>/dev/null || true

#!/bin/sh
# Runs the downloaded hc (.hc/herdr-core) with every path it reads in a
# scratch directory: its own HC_SESSION, HOME, XDG runtime, state, config
# and data dirs, and an empty environment besides. hc uses the systemd user
# manager only when XDG_RUNTIME_DIR is the real one
# (herdr-core platform/systemd.rs manager()), so this core never writes a
# unit or asks for linger, and never meets Dan's real core.
#
#   S9_SCRATCH=/var/tmp/s9-hc scripts/hc-isolated.sh connect
set -eu
here=$(cd "$(dirname "$0")/.." && pwd)
scratch=${S9_SCRATCH:?set S9_SCRATCH to a scratch directory}
case $scratch in /var/tmp/* | /tmp/*) ;; *) echo "S9_SCRATCH must be under /var/tmp or /tmp" >&2; exit 2 ;; esac
mkdir -p "$scratch/home" "$scratch/run" "$scratch/state" "$scratch/config" "$scratch/data"
chmod 700 "$scratch/run"
exec env -i \
  HOME="$scratch/home" \
  XDG_RUNTIME_DIR="$scratch/run" \
  XDG_STATE_HOME="$scratch/state" \
  XDG_CONFIG_HOME="$scratch/config" \
  XDG_DATA_HOME="$scratch/data" \
  HC_SESSION=s9 \
  HC_TEST_ISOLATED=1 \
  PATH=/run/current-system/sw/bin:/usr/bin:/bin \
  SHELL=/bin/sh \
  TERM=xterm-256color \
  "$here/.hc/herdr-core" "$@"

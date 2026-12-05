#!/bin/sh
# A stand-in for a coding agent inside a real hc terminal: it reports its
# status with OSC 7501 (the format herdr-core's status.rs encodes) and
# walks through the states it is given, then stays in the last one. It
# costs nothing: no model is called.
#
#   fake-agent.sh APP TITLE STATE:SECONDS...
#   fake-agent.sh claude "Port the flexbox layer" working:4 blocked:6 done:0
set -eu
app=$1 title=$2
shift 2
b64=$(printf %s "$title" | base64 | tr -d '\n')
for step in "$@"; do
  state=${step%%:*} secs=${step#*:}
  printf '\033]7501;state=%s:app=%s:title=%s\033\\' "$state" "$app" "$b64"
  printf '%s: %s\r\n' "$app" "$state"
  if [ "$secs" = 0 ]; then
    exec sleep 100000
  fi
  sleep "$secs"
done
exec sleep 100000

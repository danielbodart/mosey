#!/bin/sh
# Runs one s16 command in Dan's interactive desktop session through a
# scheduled task (/it), because a real local server would run there and
# its token (medium, not elevated) differs from the SSH session's. The
# task is named mosey-s16 and is deleted afterwards. s16w.exe is the
# GUI-subsystem build, so no console window opens on the desktop. The
# start date is in the past, so the task never runs by itself.
#
#   scripts/desktop-task.sh SSH_CONFIG OUTFILE ARGS...
set -eu
cfg=$1; out=$2; shift 2
dir='C:\Users\dan\AppData\Local\mosey-test\s16'
ssh="ssh -F $cfg dan-desktop-win"
$ssh "del $dir\\$out 2>nul & schtasks /create /tn mosey-s16 /tr \"$dir\\s16w.exe $* -where desktop -out $dir\\$out\" /sc once /sd 01/01/2020 /st 00:00 /it /f && schtasks /run /tn mosey-s16"
# Wait for the run to finish: the task leaves Running.
i=0
while [ $i -lt 240 ]; do
	sleep 10
	i=$((i + 1))
	st=$($ssh "schtasks /query /tn mosey-s16 /fo list" | tr -d '\r' | sed -n 's/^Status: *//p')
	[ "$st" = Running ] || break
done
$ssh "schtasks /delete /tn mosey-s16 /f"
echo "task status at the end: $st"

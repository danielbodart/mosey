# Observe the socket file Git for Windows' own ssh-agent makes (black box).
cd /c/Users/dan/AppData/Local/mosey-test/s17
rm -f git-agent.sock
eval "$(ssh-agent -a /c/Users/dan/AppData/Local/mosey-test/s17/git-agent.sock)" >/dev/null
echo "agent pid $SSH_AGENT_PID sock $SSH_AUTH_SOCK"
ssh-add -l
powershell -NoProfile -c "[IO.File]::ReadAllBytes(\"C:\\Users\\dan\\AppData\\Local\\mosey-test\\s17\\git-agent.sock\") -join \" \""; cmd //c type "C:\\Users\\dan\\AppData\\Local\\mosey-test\\s17\\git-agent.sock"; echo
cmd //c attrib 'C:\Users\dan\AppData\Local\mosey-test\s17\git-agent.sock'
ssh-agent -k

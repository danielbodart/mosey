@echo off
cd /d C:\Users\dan\AppData\Local\mosey-test\s17
set D=C:\Users\dan\AppData\Local\mosey-test\s17
set WIN=C:\Windows\System32\OpenSSH\ssh-add.exe
set GIT=C:\Users\dan\scoop\apps\git\current\usr\bin\ssh-add.exe
"%WIN%" -V 2>&1
"%GIT%" -V 2>&1
start /b s17.exe fakeagent -pipe \\.\pipe\mosey-s17-agent -unix %D%\agent.sock -cyg %D%\agent.cyg -for 45s >nul
ping -n 3 127.0.0.1 >nul
for %%s in (\\.\pipe\mosey-s17-agent %D%\agent.sock %D%\agent.cyg /c/Users/dan/AppData/Local/mosey-test/s17/agent.sock /c/Users/dan/AppData/Local/mosey-test/s17/agent.cyg //./pipe/mosey-s17-agent) do (
  echo === SSH_AUTH_SOCK=%%s
  set SSH_AUTH_SOCK=%%s
  call :both
)
goto :eof
:both
echo --- Windows OpenSSH:
"%WIN%" -l 2>&1
echo --- Git for Windows:
"%GIT%" -l 2>&1
goto :eof

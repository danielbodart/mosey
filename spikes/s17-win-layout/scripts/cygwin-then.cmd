@echo off
cd /d C:\Users\dan\AppData\Local\mosey-test\s17
start /b s17.exe fakeagent -cyg C:\Users\dan\AppData\Local\mosey-test\s17\agent.cyg -for 15s >nul
ping -n 3 127.0.0.1 >nul
echo before:
type agent.cyg
echo.
set SSH_AUTH_SOCK=C:\Users\dan\AppData\Local\mosey-test\s17\agent.cyg
C:\Windows\System32\OpenSSH\ssh-add.exe -l
echo after Windows ssh-add:
type agent.cyg
echo.
C:\Users\dan\scoop\apps\git\current\usr\bin\ssh-add.exe -l

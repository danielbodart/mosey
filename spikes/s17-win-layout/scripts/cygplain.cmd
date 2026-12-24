@echo off
cd /d C:\Users\dan\AppData\Local\mosey-test\s17
start /b s17.exe fakeagent -cyg C:\Users\dan\AppData\Local\mosey-test\s17\agent.cyg -for 20s >nul
ping -n 3 127.0.0.1 >nul
set SSH_AUTH_SOCK=/c/Users/dan/AppData/Local/mosey-test/s17/agent.cyg
echo plain: & C:\Users\dan\scoop\apps\git\current\usr\bin\ssh-add.exe -l
set SSH_AUTH_SOCK=C:\Users\dan\AppData\Local\mosey-test\s17\agent.cyg
echo winpath:
C:\Users\dan\scoop\apps\git\current\usr\bin\ssh-add.exe -l

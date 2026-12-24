@echo off
rem Runs inside the Windows Terminal tab: start one child per flag set.
cd /d C:\Users\dan\AppData\Local\mosey-test\s17
s17.exe info
for %%f in (none detached newgroup nowindow detached+newgroup breakaway detached+breakaway nowindow+breakaway) do s17.exe launch -tag wt-%%f -flags %%f -for 15m >nul
s17.exe localclient -mode handlelist -for 15m >nul
s17.exe pipeserver > tab-pipeserver.txt 2>&1
echo ready> tab-ready.txt

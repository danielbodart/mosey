@echo off
rem UDP binds by two programs the firewall has never seen, loopback first.
copy /y s17.exe s17-fw-lo.exe >nul
copy /y s17.exe s17-fw-any.exe >nul
start "" /b s17-fw-lo.exe udpbind -addr 127.0.0.1:60017 -for 20s
ping -n 6 127.0.0.1 >nul
powershell -NoProfile -ExecutionPolicy Bypass -File shot.ps1 C:\Users\dan\AppData\Local\mosey-test\s17\fw-lo.png
s17.exe windows > fw-lo-windows.txt
start "" /b s17-fw-any.exe udpbind -addr 0.0.0.0:60018 -for 20s
ping -n 6 127.0.0.1 >nul
powershell -NoProfile -ExecutionPolicy Bypass -File shot.ps1 C:\Users\dan\AppData\Local\mosey-test\s17\fw-any.png
s17.exe windows > fw-any-windows.txt
echo done> fw-done.txt

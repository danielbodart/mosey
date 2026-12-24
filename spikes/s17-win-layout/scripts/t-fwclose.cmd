@echo off
s17.exe windows -close "Windows Security" -how syscmd
ping -n 3 127.0.0.1 >nul
s17.exe windows -close "Windows Security" -how esc
ping -n 3 127.0.0.1 >nul
s17.exe windows -match Security > fw-after-close.txt
powershell -NoProfile -ExecutionPolicy Bypass -File shot.ps1 C:\Users\dan\AppData\Local\mosey-test\s17\fw-closed.png

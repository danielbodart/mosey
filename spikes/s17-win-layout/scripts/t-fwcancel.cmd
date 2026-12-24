@echo off
powershell -NoProfile -ExecutionPolicy Bypass -File fwcancel.ps1
ping -n 3 127.0.0.1 >nul
powershell -NoProfile -ExecutionPolicy Bypass -File shot.ps1 C:\Users\dan\AppData\Local\mosey-test\s17\fw-closed.png

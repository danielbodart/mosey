@echo off
rem Opens a Windows Terminal window whose one tab runs in-tab.cmd.
s17.exe info -log C:\Users\dan\AppData\Local\mosey-test\s17\s17.log
start "" wt.exe -w s17win new-tab --title s17tab --suppressApplicationTitle cmd /k C:\Users\dan\AppData\Local\mosey-test\s17\in-tab.cmd

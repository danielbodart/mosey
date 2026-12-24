@echo off
rem Run by the scheduled task mosey-s17 in the interactive session.
rem It runs the script named in task-what.txt, one line per command.
cd /d C:\Users\dan\AppData\Local\mosey-test\s17
set /p WHAT=<task-what.txt
call %WHAT%

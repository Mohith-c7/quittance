@echo off
rem Opens a window in the folder for downloads in which "quittance verify" works. See docs\development\try-the-loop.md.
if not exist "%~dp0..\..\.cache\lab\bin\quittance.exe" (
  echo Start try-quittance once. It builds the program that checks a pack.
  pause
  exit /b 1
)
set "PATH=%~dp0..\..\.cache\lab\bin;%PATH%"
for /f "delims=" %%d in ('powershell -NoProfile -Command "(New-Object -ComObject Shell.Application).Namespace('shell:Downloads').Self.Path"') do cd /d "%%d"
title Check a pack
cmd /k echo Paste the command that Quittance shows beside the pack, and press Enter.

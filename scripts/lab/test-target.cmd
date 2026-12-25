@echo off
rem Opens the test target of the lab in this window. See docs\development\try-the-loop.md.
where node >nul 2>nul
if errorlevel 1 (
  echo Node.js is missing. Install version 22 or later from https://nodejs.org.
  pause
  exit /b 1
)
goto #end# 2>nul || title Test target & node "%~dp0test-target.mjs"

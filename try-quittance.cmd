@echo off
rem Starts Quittance with a small lab on this computer. docs\development\try-the-loop.md says what to do with it.
rem Another port than 8080: try-quittance 8081
where node >nul 2>nul
if errorlevel 1 (
  echo.
  echo Node.js is missing. Install version 22 or later from https://nodejs.org.
  echo Then open a new window and start this again.
  echo.
  pause
  exit /b 1
)
rem The failing goto ends this file before Node.js starts. Otherwise Windows asks after Ctrl+C whether to end the batch job.
goto #end# 2>nul || title Quittance & node "%~dp0scripts\lab\try-quittance.mjs" %*

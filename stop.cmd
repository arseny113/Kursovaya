@echo off
setlocal EnableExtensions DisableDelayedExpansion
cd /d "%~dp0"
if not defined GKL_PGBIN for %%V in (18 17 16 15 14) do if not defined GKL_PGBIN if exist "%ProgramFiles%\PostgreSQL\%%V\bin\pg_ctl.exe" set "GKL_PGBIN=%ProgramFiles%\PostgreSQL\%%V\bin"
if defined GKL_PGBIN set "PATH=%GKL_PGBIN%;%PATH%"
if not exist ".runtime\db\PG_VERSION" exit /b 0
pg_ctl status -D "%CD%\.runtime\db" >nul 2>nul
if errorlevel 1 exit /b 0
pg_ctl -D "%CD%\.runtime\db" -m fast -w -t 90 stop

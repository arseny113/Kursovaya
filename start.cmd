@echo off
setlocal EnableExtensions DisableDelayedExpansion
cd /d "%~dp0"
if not defined GKL_PGBIN for %%V in (18 17 16 15 14) do if not defined GKL_PGBIN if exist "%ProgramFiles%\PostgreSQL\%%V\bin\initdb.exe" set "GKL_PGBIN=%ProgramFiles%\PostgreSQL\%%V\bin"
if defined GKL_PGBIN set "PATH=%GKL_PGBIN%;%PATH%"
where initdb >nul 2>nul || (echo Install PostgreSQL or set GKL_PGBIN to its bin directory. & goto fail)
where psql >nul 2>nul || goto fail
if not exist gkl.exe (
 echo Building application...
 go build -o gkl.exe . || goto fail
)
set "PGDATA=%CD%\.runtime\db"
set "PGHOST=127.0.0.1"
set "PGPORT=55437"
set "PGUSER=gkl"
set "PGDATABASE=gkl_demo"
set "PGCONNECT_TIMEOUT=5"
set "PGCLIENTENCODING=UTF8"
if not exist ".runtime" mkdir ".runtime" || goto fail
if not exist ".runtime\password" (
 if exist ".runtime\db\PG_VERSION" goto fail
 powershell.exe -NoProfile -Command "[IO.File]::WriteAllText((Join-Path $PWD '.runtime\password'),[Guid]::NewGuid().ToString('N'))" || goto fail
)
set /p PGPASSWORD=<".runtime\password"
if not exist ".runtime\db\PG_VERSION" (
 echo Creating isolated PostgreSQL cluster. First start can take several minutes...
 initdb -D "%PGDATA%" --encoding=UTF8 --locale=C --username=gkl --auth=scram-sha-256 --pwfile=".runtime\password" || goto fail
)
pg_ctl status -D "%PGDATA%" >nul 2>nul
if errorlevel 1 (
 pg_ctl -D "%PGDATA%" -o "-h 127.0.0.1 -p 55437 -c shared_buffers=32MB" -l "%CD%\.runtime\postgres.log" -w -t 120 start || goto fail
)
psql -X -w -d postgres -Atc "SELECT datname FROM pg_database WHERE datname='gkl_demo'" | findstr /x gkl_demo >nul
if errorlevel 1 createdb -w gkl_demo || goto fail
if "%~1"=="check" (
 psql -X -w -d gkl_demo -c "SELECT current_database(),version()"
 exit /b %ERRORLEVEL%
)
echo Open http://127.0.0.1:8787 in your browser. Stop with Ctrl+C, then run stop.cmd.
gkl.exe
if errorlevel 1 goto fail
exit /b 0
:fail
echo Check the README and .runtime\postgres.log.
if not "%~1"=="check" pause
exit /b 1

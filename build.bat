@echo off
setlocal EnableExtensions
cd /d "%~dp0"

rem git describe --dirty is broken on Windows.
set "VERSION="
for /f "delims=" %%v in ('git describe --tags --match "v[0-9]*" --always 2^>nul') do set "VERSION=%%v"
if /i "%VERSION:~0,1%"=="v" set "VERSION=%VERSION:~1%"

if not exist build mkdir build
go build -ldflags "-X go.nyet.org/xdfkit/api.Version=%VERSION%" -o build\xdfkit.exe .\cmd\xdfkit
if errorlevel 1 exit /b 1
exit /b 0

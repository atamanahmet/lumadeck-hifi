@echo off
"C:\Program Files\Git\bin\sh.exe" "%~dp0scripts/deploy.sh" %*
set code=%errorlevel%
if "%~1"=="" pause
exit /b %code%

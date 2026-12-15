@echo off
setlocal
cd /d "%~dp0"
set "PY=%LOCALAPPDATA%\Programs\Python\Python311\python.exe"
if not exist "%PY%" (
  echo Python 3.11 was not found at %PY%
  echo Install Python 3.11, then run this file again.
  pause
  exit /b 1
)
"%PY%" server.py
echo.
echo The MRTA demo server stopped. Press any key to close this window.
pause >nul

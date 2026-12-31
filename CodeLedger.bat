@echo off
rem SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
rem Required Notice: Copyright Techinshit (https://github.com/Techinshit)
rem
rem CodeLedger GUI launcher for Windows.
rem Double-click this file to open the CodeLedger browser GUI.
setlocal EnableExtensions
chcp 65001 >nul
cd /d "%~dp0"

if exist "codeledger.exe" goto run
echo codeledger.exe 실행 파일을 찾을 수 없습니다.
echo 이 파일을 codeledger.exe 실행 파일과 같은 폴더에 두세요: "%CD%"
echo.
echo Windows용 실행 파일이 없다면 Go가 설치된 환경에서 다음 명령으로 빌드하세요:
echo   go build -o codeledger.exe .
echo.
echo Enter 키를 누르면 이 창을 닫습니다.
pause >nul
exit /b 1

:run
"codeledger.exe" gui %*
set "status=%ERRORLEVEL%"
if "%status%"=="0" goto done
echo.
echo CodeLedger GUI가 오류로 종료되었습니다. (종료 코드 %status%)
:done
echo.
echo Enter 키를 누르면 이 창을 닫습니다.
pause >nul
exit /b %status%

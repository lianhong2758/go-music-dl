@echo off
setlocal EnableExtensions DisableDelayedExpansion
cd /d "%~dp0" || exit /b 1
set "APP=desktop_app\kotlin"
set "TYPE=debug"
if defined ANDROID_KEYSTORE_FILE set "TYPE=release"
if /i "%~1"=="release" set "TYPE=release"
if /i "%~1"=="debug" set "TYPE=debug"
if "%TYPE%"=="release" (
    if not defined ANDROID_KEYSTORE_FILE goto :missingKey
    if not exist "%ANDROID_KEYSTORE_FILE%" goto :missingKey
    if not defined ANDROID_KEYSTORE_PASSWORD goto :missingKey
    if not defined ANDROID_HOME set "ANDROID_HOME=%ANDROID_SDK_ROOT%"
)
set "SIGNER=%ANDROID_HOME%\build-tools\36.0.0\apksigner.bat"
if "%TYPE%"=="release" if not exist "%SIGNER%" (
    echo ERROR: Missing %SIGNER%
    exit /b 1
)

set "TASK=assembleDebug"
if "%TYPE%"=="release" set "TASK=assembleRelease"
call "%APP%\gradlew.bat" -p "%APP%" -Pabi=all %TASK%
if errorlevel 1 exit /b 1
set "APKS=%APP%\build\outputs\apk\%TYPE%"
call :publish universal music-dl.apk || exit /b 1
call :publish arm64-v8a music-dl_arm64-v8a.apk || exit /b 1
call :publish x86_64 music-dl_x86_64.apk || exit /b 1
exit /b 0

:publish
if "%TYPE%"=="debug" (
    copy /y "%APKS%\MusicDL-%~1-debug.apk" "%~2" >nul || exit /b 1
) else (
    call "%SIGNER%" sign --ks "%ANDROID_KEYSTORE_FILE%" --ks-pass env:ANDROID_KEYSTORE_PASSWORD --out "%~2" "%APKS%\MusicDL-%~1-release-unsigned.apk" || exit /b 1
    call "%SIGNER%" verify "%~2" || exit /b 1
)
echo Built %~2 (%TYPE%)
exit /b 0

:missingKey
echo ERROR: Set ANDROID_KEYSTORE_FILE and ANDROID_KEYSTORE_PASSWORD for a release build.
exit /b 1

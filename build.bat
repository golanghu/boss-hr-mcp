@echo off
chcp 65001 >nul
setlocal

echo [1/3] 编译 Windows 可执行文件...
if not exist dist mkdir dist
go build -ldflags="-s -w" -o dist\boss-mcp.exe .
if errorlevel 1 goto :fail

echo [2/3] 生成 Inno Setup 安装包...
set "ISCC="
if not defined ISCC if exist "%LOCALAPPDATA%\InnoSetup6\ISCC.exe" set "ISCC=%LOCALAPPDATA%\InnoSetup6\ISCC.exe"
if not defined ISCC if exist "%ProgramFiles(x86)%\Inno Setup 6\ISCC.exe" set "ISCC=%ProgramFiles(x86)%\Inno Setup 6\ISCC.exe"
if not defined ISCC if exist "%ProgramFiles%\Inno Setup 6\ISCC.exe" set "ISCC=%ProgramFiles%\Inno Setup 6\ISCC.exe"
if not defined ISCC if exist "%ProgramFiles(x86)%\Inno Setup 7\ISCC.exe" set "ISCC=%ProgramFiles(x86)%\Inno Setup 7\ISCC.exe"
if not defined ISCC if exist "%ProgramFiles%\Inno Setup 7\ISCC.exe" set "ISCC=%ProgramFiles%\Inno Setup 7\ISCC.exe"

if defined ISCC (
  "%ISCC%" installer\install.iss
  if errorlevel 1 goto :pkgfail
) else (
  echo 未检测到 Inno Setup 6/7，跳过安装包生成。
  echo 安装方式：winget download --id JRSoftware.InnoSetup -e -s winget --accept-package-agreements --accept-source-agreements
)

echo [3/3] 完成。
echo 可执行文件：dist\boss-mcp.exe
echo 安装包：dist\招聘助手Setup.exe
goto :end

:fail
echo 编译失败。
exit /b 1

:pkgfail
echo 安装包生成失败，请检查 installer\install.iss。
exit /b 1

:end
endlocal

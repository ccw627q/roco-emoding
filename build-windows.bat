@echo off
REM ========================================
REM  rocom-capture Windows 构建脚本
REM ========================================
REM  需要:
REM    - Go 1.26+ (已加入 PATH)
REM    - Node.js (前端构建用，可选，如已构建过前端可跳过)
REM    - Git Bash 或 WSL (执行 go build 时不需要)
REM ========================================

setlocal
cd /d "%~dp0"

echo ========================================
echo   Build: rocom-capture Windows
echo ========================================

REM 步骤 1: 构建前端（可选，如果 internal/server/web/ 已存在则跳过）
if not exist "internal\server\web\index.html" (
    echo [1/3] 构建前端...
    if not exist "web\node_modules" (
        echo   安装 npm 依赖...
        cd web
        call npm install
        if errorlevel 1 (
            echo npm install 失败
            exit /b 1
        )
        cd ..
    )
    cd web
    call npm run build
    if errorlevel 1 (
        echo 前端构建失败
        exit /b 1
    )
    cd ..
) else (
    echo [1/3] 前端已构建，跳过
)

REM 步骤 2: 构建 Go 二进制
echo [2/3] 构建 rocom-capture.exe...
set CGO_ENABLED=0
set GOOS=windows
set GOARCH=amd64
go build -trimpath -ldflags "-s -w -H windowsgui" -o rocom-capture.exe ./cmd/rocom-capture
if errorlevel 1 (
    echo Go 构建失败
    exit /b 1
)

REM 步骤 3: 嵌入图标和版本资源
echo [3/3] 嵌入图标资源...
go-winres patch --in winres\winres.json --no-backup rocom-capture.exe
if errorlevel 1 (
    echo 图标嵌入失败
    exit /b 1
)

echo.
echo ========================================
echo   Build complete!
echo ========================================
echo.
echo 产物: rocom-capture.exe
echo.
echo 前置要求: 安装 Npcap (https://nmap.org/npcap/)
echo.
echo 实时抓包:
echo   rocom-capture.exe -iface "以太网" -port 8195 -addr :4939
echo.
echo 列出可用网卡:
echo   安装 Npcap 后可用 "getmac /v" 或 "ipconfig" 查看
echo.
echo 离线回放:
echo   rocom-capture.exe -pcap capture.pcap -addr :4939
echo.
endlocal

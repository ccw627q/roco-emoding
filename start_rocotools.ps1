# RocoTools 启动脚本
# 用法: E:\rocom-capture\start_rocotools.ps1
# 启动后用浏览器打开 http://127.0.0.1:5173/

# Node.js/npm 路径修正 (TRAE 内部路径可能不在系统 PATH 中)
$NODE_DIR = "$env:USERPROFILE\AppData\Roaming\TRAE SOLO CN\ModularData\ai-agent\vm\tools\node"
if ((Test-Path "$NODE_DIR\npm.cmd") -and -not (Get-Command npm -ErrorAction SilentlyContinue)) {
    $env:Path += ";$NODE_DIR"
    Write-Host "已添加 Node.js 路径到 PATH" -ForegroundColor Gray
}

# 检查 npm
if (-not (Get-Command npm -ErrorAction SilentlyContinue)) {
    Write-Host "[ERROR] 找不到 npm，请确保 Node.js 已安装" -ForegroundColor Red
    Write-Host "如果 Node.js 安装在其他位置，请手动将其添加到 PATH" -ForegroundColor Yellow
    exit 1
}

Write-Host ""
Write-Host "==========================================" -ForegroundColor Cyan
Write-Host "   启动 RocoTools..." -ForegroundColor Cyan
Write-Host "==========================================" -ForegroundColor Cyan
Write-Host ""
Write-Host "启动后请用浏览器打开: http://127.0.0.1:5173/" -ForegroundColor Green
Write-Host "按 Ctrl+C 停止服务" -ForegroundColor Gray
Write-Host ""

# RocoTools 已拆成独立项目, 默认在仓库同级的 E:\RocoTools
$ROCOTOOLS_HOME = if ($env:ROCO_TOOLS_HOME) { $env:ROCO_TOOLS_HOME } else { "E:\RocoTools" }
Set-Location $ROCOTOOLS_HOME
npm run dev

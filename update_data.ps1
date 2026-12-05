# RocoTools 数据更新脚本
# 用法: 在 PowerShell 中运行 .\update_data.ps1
# 前提: 已用 FModel 导出最新的 Bin 目录到 E:\rocom-capture\parsed\NRC\Content\ScriptC\Data\Bin

$ErrorActionPreference = "Stop"

$BIN_DIR = "E:\rocom-capture\parsed\NRC\Content\ScriptC\Data\Bin"
$DECODE_SCRIPT = "E:\rocom-capture\roco-decode\bin2json.py"
$CONVERT_SCRIPT = "E:\rocom-capture\roco-decode\convert_to_rocotools.py"
$ROCOTOOLS_HOME = if ($env:ROCO_TOOLS_HOME) { $env:ROCO_TOOLS_HOME } else { "E:\RocoTools" }
$ROCOTOOLS_DATA = "$ROCOTOOLS_HOME\src\assets\data"

Write-Host "========================================" -ForegroundColor Cyan
Write-Host "  RocoTools 数据更新" -ForegroundColor Cyan
Write-Host "========================================" -ForegroundColor Cyan
Write-Host ""

# Step 1: Check Bin directory
if (-not (Test-Path $BIN_DIR)) {
    Write-Host "[ERROR] Bin directory not found: $BIN_DIR" -ForegroundColor Red
    Write-Host "Please export Bin folder from FModel first." -ForegroundColor Yellow
    exit 1
}
Write-Host "[1/3] Bin directory found: $BIN_DIR" -ForegroundColor Green

# Step 2: Decode .bytes to .json
Write-Host ""
Write-Host "[2/3] Decoding .bytes files..." -ForegroundColor Yellow
python $DECODE_SCRIPT $BIN_DIR
if ($LASTEXITCODE -ne 0) {
    Write-Host "[ERROR] Decode failed." -ForegroundColor Red
    exit 1
}
Write-Host "      Decode complete." -ForegroundColor Green

# Step 3: Convert to RocoTools format
Write-Host ""
Write-Host "[3/3] Converting to RocoTools format..." -ForegroundColor Yellow
python $CONVERT_SCRIPT $BIN_DIR $ROCOTOOLS_DATA
if ($LASTEXITCODE -ne 0) {
    Write-Host "[ERROR] Conversion failed." -ForegroundColor Red
    exit 1
}
Write-Host "      Conversion complete." -ForegroundColor Green

Write-Host ""
Write-Host "========================================" -ForegroundColor Cyan
Write-Host "  Update complete!" -ForegroundColor Green
Write-Host "  If dev server is running, data will hot-reload automatically." -ForegroundColor Cyan
Write-Host "========================================" -ForegroundColor Cyan

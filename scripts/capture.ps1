# Windows PowerShell 抓包脚本
# 依赖: 安装 Npcap (WinPcap 兼容模式) 或 Wireshark(自带 tshark)
# 用法: .\capture.ps1 [-Iface "以太网"] [-Port 8195] [-OutputDir ".\pcap"]

param(
    [string]$Iface = "",
    [int]$Port = 8195,
    [string]$OutputDir = ".\pcap",
    [int]$RotateSeconds = 3600,  # 每小时轮转一个文件
    [int]$MaxFiles = 50         # 最多保留 50 个文件
)

$ErrorActionPreference = "Stop"

# 自动选择网卡:取第一个有 IP 的非回环网卡
if (-not $Iface) {
    $adapters = Get-NetAdapter | Where-Object { $_.Status -eq "Up" -and $_.InterfaceDescription -notmatch "Loopback|Virtual|Miniport" }
    if ($adapters.Count -eq 0) {
        Write-Error "未找到可用网卡，请手动指定 -Iface"
    }
    $Iface = $adapters[0].InterfaceDescription
    Write-Host "自动选择网卡: $Iface"
}

# 创建输出目录
New-Item -ItemType Directory -Force -Path $OutputDir | Out-Null

$timestamp = Get-Date -Format "yyyyMMdd-HHmmss"
$outFile = Join-Path $OutputDir "capture-$timestamp.pcap"

# 优先用 tshark(Wireshark)，其次用 dumpcap
$tshark = Get-Command tshark -ErrorAction SilentlyContinue
$dumpcap = Get-Command dumpcap -ErrorAction SilentlyContinue

if ($tshark) {
    Write-Host "使用 tshark 抓包..."
    & tshark -i $Iface -f "tcp port $Port" -b duration:$RotateSeconds -b files:$MaxFiles -w $outFile -s 0
} elseif ($dumpcap) {
    Write-Host "使用 dumpcap 抓包..."
    & dumpcap -i $Iface -f "tcp port $Port" -b duration:$RotateSeconds -b files:$MaxFiles -w $outFile -s 0
} else {
    Write-Error "未找到 tshark 或 dumpcap，请安装 Wireshark (https://www.wireshark.org/)"
}

Write-Host "抓包结束，输出文件: $outFile"

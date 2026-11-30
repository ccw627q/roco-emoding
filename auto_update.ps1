# RocoTools 全自动数据更新脚本
# 一键完成: 解包 pak → 解码 .bytes → 转换为 RocoTools 格式
# 用法: E:\rocom-capture\auto_update.ps1
#   -WithWardrobe    额外更新 3D 衣柜资产(清路径缓存 + gen_wardrobe.py, 冷跑 15-25 分钟)
# 增量模式: 只导出更新的文件, 首次运行或游戏更新后自动全量导出
#
# V12 PAK 支持: 使用本地修改版 CUE4Parse (FConfigurableCrypto)
#   - V11 PAK (strategy 0x00): AES-256 自定义变体 ✓ 完全支持
#   - V12 PAK (strategy 0x01~0x0F): 可配置加密系统 ✓ 完全支持
#     • 压缩块: 逐块单段 MLE 解密 (每个压缩块独立加密, 不能按 4KB 连续分块)
#     • 未压缩大文件: 按 4KB 分块解密
#   - V12 SM4 变体: 客户端自定义非置换 S-box ✓ 2026-11-05 起支持
#     • 全部 V11/V12 PAK 挂载成功

param(
    [switch]$WithWardrobe
)

$ErrorActionPreference = "Stop"

# ==================== 配置 ====================
$PAKS_DIR = "E:\WeGameApps\rail_apps\洛克王国：世界(2002304)\Win64\NRC\Content\Paks"
$AES_KEY  = "0x34254D23E47299B3B7F6C4CFDE9BD0688703446D9D8F37B2EBDDDE5B06ED5ADF"
$PARSED_DIR = "E:\rocom-capture\parsed"
$BIN_DIR = "$PARSED_DIR\NRC\Content\ScriptC\Data\Bin"
$DECODE_SCRIPT = "E:\rocom-capture\scripts\bin2json.py"  # 用新版(支持 BinDataCompressed_ROW 子目录的 schema 查找)
$CONVERT_SCRIPT = "E:\rocom-capture\roco-decode\convert_to_rocotools.py"
$ROCOTOOLS_DATA = "E:\rocom-capture\RocoTools\src\assets\data"
$NRCUNPACK_DIR = "E:\rocom-capture\NrcUnpack"
$CUE4PARSE_SRC = "E:\rocom-capture\CUE4Parse_src"  # 本地修改版 CUE4Parse 源码

# ==================== 环境路径修正 ====================
# Node.js/npm (TRAE 内部路径，可能不在系统 PATH 中)
$NODE_DIR = "$env:USERPROFILE\AppData\Roaming\TRAE SOLO CN\ModularData\ai-agent\vm\tools\node"
if ((Test-Path "$NODE_DIR\npm.cmd") -and -not (Get-Command npm -ErrorAction SilentlyContinue)) {
    $env:Path += ";$NODE_DIR"
}
# dotnet (同样可能不在 PATH 中)
$DOTNET_DIR = "$env:USERPROFILE\AppData\Roaming\TRAE SOLO CN\ModularData\ai-agent\vm\tools\dotnet"
if ((Test-Path "$DOTNET_DIR\dotnet.exe") -and -not (Get-Command dotnet -ErrorAction SilentlyContinue)) {
    $env:Path += ";$DOTNET_DIR"
}
# python: 优先使用 TRAE 内部或独立安装的 Python，跳过 Windows Store 的 stub
$TRADE_PY = "$env:USERPROFILE\AppData\Roaming\TRAE SOLO CN\ModularData\ai-agent\vm\tools\python\python.exe"
$E_PY = "E:\python\python.exe"
if (Test-Path $TRADE_PY) {
    $env:Path = "$TRADE_PY" + ";" + (($env:Path -split ';' | Where-Object { $_ -notlike '*WindowsApps*' }) -join ';')
} elseif (Test-Path $E_PY) {
    $env:Path = "E:\python" + ";" + (($env:Path -split ';' | Where-Object { $_ -notlike '*WindowsApps*' }) -join ';')
}

# ==================== 辅助函数 ====================
function Write-Step {
    param([int]$Step, [int]$Total, [string]$Message)
    Write-Host ""
    Write-Host "[$Step/$Total] $Message" -ForegroundColor Yellow
}

function Write-OK {
    param([string]$Message = "OK")
    Write-Host "  $Message" -ForegroundColor Green
}

function Write-Warn {
    param([string]$Message)
    Write-Host "  [WARN] $Message" -ForegroundColor Yellow
}

function Write-Err {
    param([string]$Message)
    Write-Host "  [ERROR] $Message" -ForegroundColor Red
}

# ==================== 主流程 ====================
Write-Host ""
Write-Host "==========================================" -ForegroundColor Cyan
Write-Host "   RocoTools 全自动数据更新" -ForegroundColor Cyan
Write-Host "   (支持 V11/V12 PAK 格式)" -ForegroundColor Cyan
Write-Host "==========================================" -ForegroundColor Cyan
Write-Host ""

# Step 0: 检查前置条件
Write-Step 0 4 "检查环境..."
if (-not (Test-Path $PAKS_DIR)) {
    Write-Err "游戏目录不存在: $PAKS_DIR"
    Write-Host "  请确认游戏已通过 WeGame 安装" -ForegroundColor Red
    exit 1
}
if (-not (Test-Path "$NRCUNPACK_DIR\NrcUnpack.csproj")) {
    Write-Err "NrcUnpack 项目不存在: $NRCUNPACK_DIR"
    exit 1
}
if (-not (Test-Path "$CUE4PARSE_SRC\CUE4Parse\CUE4Parse.csproj")) {
    Write-Warn "本地 CUE4Parse 源码不存在: $CUE4PARSE_SRC"
    Write-Warn "将使用 NuGet 版本 (可能不支持 V12 PAK)"
}
# 检查 dotnet
if (-not (Get-Command dotnet -ErrorAction SilentlyContinue)) {
    Write-Err "找不到 dotnet，请确保 .NET SDK 已安装"
    exit 1
}
# 检查 python
if (-not (Get-Command python -ErrorAction SilentlyContinue)) {
    Write-Err "找不到 python，请确保 Python 已安装"
    exit 1
}
Write-OK

# Step 1: 构建 NrcUnpack (首次或代码变更时)
Write-Step 1 4 "构建解包工具..."
Push-Location $NRCUNPACK_DIR
$buildResult = dotnet build -c Release --nologo -v q -clp:ErrorsOnly 2>&1
Pop-Location
if ($LASTEXITCODE -ne 0) {
    Write-Err "构建失败"
    Write-Host $buildResult
    exit 1
}
Write-OK "构建成功"

# Step 2: 从 pak 解包 (增量, 自动排除美术/音频/视频)
Write-Step 2 4 "解包 pak 文件..."
Write-Host "  源: $PAKS_DIR"
Write-Host "  目标: $PARSED_DIR"
Write-Host "  过滤: NRC/Content/ScriptC/Data/Bin (配置数据)"
Write-Host "  排除: 三维美术/视频/音频/AI/着色器/.luac"

$unpackArgs = @(
    "run", "-c", "Release", "--no-build", "--",
    "--paks", $PAKS_DIR,
    "--aes", $AES_KEY,
    "--out", $PARSED_DIR,
    "--filter", "NRC/Content/ScriptC/Data/Bin",
    "--force"
)

Push-Location $NRCUNPACK_DIR
& dotnet @unpackArgs
$unpackExit = $LASTEXITCODE
Pop-Location

if ($unpackExit -eq 1) {
    Write-Err "解包失败"
    exit 1
}
if ($unpackExit -eq 2) {
    Write-Warn "部分文件导出失败, 但核心数据可能已成功"
}
Write-OK "解包完成"

# Step 3: 解码 .bytes → .json
Write-Step 3 4 "解码 Bin 配置..."
if (-not (Test-Path $BIN_DIR)) {
    Write-Err "Bin 目录不存在: $BIN_DIR"
    exit 1
}
$pyCmd = Get-Command python -ErrorAction SilentlyContinue
Write-Host "  Python: $($pyCmd.Source)" -ForegroundColor Gray
$prevEAP = $ErrorActionPreference
$ErrorActionPreference = "Continue"
$decodeOutput = & python $DECODE_SCRIPT $BIN_DIR 2>&1
$ErrorActionPreference = $prevEAP
Write-Host $decodeOutput
# 解码允许部分失败(非核心文件), 只要 exit code 是 0 就继续
if ($LASTEXITCODE -ne 0) {
    Write-Err "解码失败 (exit code: $LASTEXITCODE)"
    exit 1
}
Write-OK "解码完成"

# Step 3.5: 抓取官方蛋组数据
Write-Step 3.5 4 "抓取官方蛋组数据..."
$fetchEggScript = "E:\rocom-capture\roco-decode\fetch_egg_groups.py"
if (Test-Path $fetchEggScript) {
    $prevEAP = $ErrorActionPreference
    $ErrorActionPreference = "Continue"
    $eggOutput = & python $fetchEggScript 2>&1
    $ErrorActionPreference = $prevEAP
    Write-Host $eggOutput
    if ($LASTEXITCODE -ne 0) {
        Write-Warn "蛋组数据抓取失败, 将使用上次的缓存"
    }
} else {
    Write-Warn "蛋组抓取脚本不存在, 跳过"
}

# Step 4: 转换为 RocoTools 格式
Write-Step 4 4 "转换为 RocoTools 格式..."
$prevEAP = $ErrorActionPreference
$ErrorActionPreference = "Continue"
$convertOutput = & python $CONVERT_SCRIPT $BIN_DIR $ROCOTOOLS_DATA 2>&1
$ErrorActionPreference = $prevEAP
Write-Host $convertOutput
if ($LASTEXITCODE -ne 0) {
    Write-Err "转换失败 (exit code: $LASTEXITCODE)"
    exit 1
}
Write-OK "转换完成"

# 可选 Step: 3D 衣柜资产(网格/贴图/wardrobe.json)
# 默认不跑: 冷跑 15-25 分钟且产出约 300MB, 只有游戏新增时装/套装时才需要
if ($WithWardrobe) {
    Write-Host ""
    Write-Host "[可选] 更新 3D 衣柜资产..." -ForegroundColor Yellow
    $WARDROBE_ROOT = "E:\rocom-capture\RocoTools\public\wardrobe"
    $GEN_WARDROBE = "E:\rocom-capture\scripts\gen_wardrobe.py"
    if (-not (Test-Path $GEN_WARDROBE)) {
        Write-Warn "生成器不存在: $GEN_WARDROBE"
    } else {
        # 路径缓存必须清掉, 否则游戏新增的模型/贴图扫不到
        foreach ($cache in @("$WARDROBE_ROOT\.avatar_list.txt", "$WARDROBE_ROOT\.index.txt")) {
            if (Test-Path $cache) {
                Remove-Item -LiteralPath $cache -Force
                Write-Host "  已清缓存: $cache" -ForegroundColor Gray
            }
        }
        $prevEAP = $ErrorActionPreference
        $ErrorActionPreference = "Continue"
        $wardrobeOutput = & python $GEN_WARDROBE 2>&1
        $ErrorActionPreference = $prevEAP
        Write-Host $wardrobeOutput
        if ($LASTEXITCODE -ne 0) {
            Write-Warn "衣柜资产生成失败 (exit code: $LASTEXITCODE), 其余数据已更新"
        } else {
            Write-OK "衣柜资产完成"
        }
    }
}

# 完成
Write-Host ""
Write-Host "==========================================" -ForegroundColor Cyan
Write-Host "   更新完成!" -ForegroundColor Green
Write-Host "==========================================" -ForegroundColor Cyan
Write-Host ""
Write-Host "数据文件已更新到: $ROCOTOOLS_DATA" -ForegroundColor Gray
Write-Host ""
Write-Host "下一步:" -ForegroundColor White
Write-Host "  - 如果 dev server 在运行, 页面已自动刷新" -ForegroundColor Gray
if ($WithWardrobe) {
    Write-Host "  - 3D 衣柜资产已更新 (RocoTools\public\wardrobe)" -ForegroundColor Gray
}
Write-Host "  - 如未启动, 运行: E:\rocom-capture\start_rocotools.ps1" -ForegroundColor Gray
Write-Host "  - 然后浏览器打开: http://127.0.0.1:5173/" -ForegroundColor Gray
Write-Host ""

# V12 提示
Write-Host "提示: 当前已完全支持 V11+V12 PAK 格式 (FConfigurableCrypto)" -ForegroundColor Cyan
Write-Host "  - V11 基础包: 完全支持" -ForegroundColor Gray
Write-Host "  - V12 补丁包: 完全支持 (压缩块逐块单段 MLE, 未压缩大文件 4KB 分块)" -ForegroundColor Gray
Write-Host ""

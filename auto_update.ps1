# RocoTools 全自动数据更新脚本
# 一键完成: 解包 pak → 解码 .bytes → 转换为 RocoTools 格式
# 用法: E:\rocom-capture\auto_update.ps1
#   -WithWardrobe    额外更新时装图标 + 3D 衣柜资产(清路径缓存, 冷跑 15-25 分钟)
#   -WithPets        额外更新 3D 精灵资产(网格/贴图/petmodels.json)
#   -WithWardrobe -WithPets  一次更新全部 3D 资产(精灵复用衣柜刚重建的新索引, 不重复扫包)
# 增量模式: 只导出更新的文件, 首次运行或游戏更新后自动全量导出
# 不带 -WithWardrobe 也会更新: Bin 数据 + 精灵/技能/活动/时装图标与表 + activities.json;
# 但 3D 衣柜不会重建(新增时装的 3D 网格需要 -WithWardrobe 才会导出)
#
# V12 PAK 支持: 使用本地修改版 CUE4Parse (FConfigurableCrypto)
#   - V11 PAK (strategy 0x00): AES-256 自定义变体 ✓ 完全支持
#   - V12 PAK (strategy 0x01~0x0F): 可配置加密系统 ✓ 完全支持
#     • 压缩块: 逐块单段 MLE 解密 (每个压缩块独立加密, 不能按 4KB 连续分块)
#     • 未压缩大文件: 按 4KB 分块解密
#   - V12 SM4 变体: 客户端自定义非置换 S-box ✓ 2026-11-05 起支持
#     • 全部 V11/V12 PAK 挂载成功

param(
    [switch]$WithWardrobe,
    [switch]$WithPets
)

# ==================== 启动自检 ====================
# 2026-12-10 踩坑:文件头部出现双 BOM 时,param 块失效,开关静默变成 $false,
# 表现是 Step 5 跳过时装图标导出、Step 6/7 整段不跑,但日志仍显示"更新完成"。
try {
    $raw = [System.IO.File]::ReadAllBytes($PSCommandPath)
    if ($raw.Length -ge 6 -and $raw[0] -eq 0xEF -and $raw[1] -eq 0xBB -and $raw[2] -eq 0xBF -and
        $raw[3] -eq 0xEF -and $raw[4] -eq 0xBB -and $raw[5] -eq 0xBF) {
        Write-Host "[FATAL] auto_update.ps1 头部是双 BOM:param 块会失效,-WithWardrobe/-WithPets 会静默变成 false。" -ForegroundColor Red
        Write-Host "        修复:删掉开头多余的 EF BB BF,用 UTF-8(单 BOM) 保存后重试。" -ForegroundColor Red
        exit 1
    }
} catch {
    # 读不到自身文件时不阻断,继续执行原有流程
}
if ($args.Count -gt 0) {
    $unbound = $args | Where-Object { "$_" -match '^-With' }
    if ($unbound) {
        Write-Host ("[FATAL] 开关未绑定到 param: " + ($unbound -join ' ') + "。通常是文件头部 BOM 异常导致 param 块失效,按上面的方法修复后重试。") -ForegroundColor Red
        exit 1
    }
}

$ErrorActionPreference = "Stop"

# ==================== 控制台编码 ====================
# Python/NrcUnpack 的中文输出是 UTF-8, PowerShell 5 默认按 GBK 解码会变成"锟斤拷"乱码
chcp 65001 | Out-Null
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$OutputEncoding = [System.Text.Encoding]::UTF8
$env:PYTHONIOENCODING = "utf-8"
$env:PYTHONUTF8 = "1"

# ==================== 配置 ====================
$PAKS_DIR = "E:\WeGameApps\rail_apps\洛克王国：世界(2002304)\Win64\NRC\Content\Paks"
$AES_KEY  = "0x34254D23E47299B3B7F6C4CFDE9BD0688703446D9D8F37B2EBDDDE5B06ED5ADF"
$PARSED_DIR = "E:\rocom-capture\parsed"
$BIN_DIR = "$PARSED_DIR\NRC\Content\ScriptC\Data\Bin"
$DECODE_SCRIPT = "E:\rocom-capture\scripts\bin2json.py"  # 用新版(支持 BinDataCompressed_ROW 子目录的 schema 查找)
$CONVERT_SCRIPT = "E:\rocom-capture\roco-decode\convert_to_rocotools.py"
# RocoTools 已拆成独立项目(默认在仓库同级的 E:\RocoTools), 设了 ROCO_TOOLS_HOME 就按它走,
# 并回灌给子进程, 让 scripts/gen_*.py 用同一个目录。
$ROCOTOOLS_HOME = if ($env:ROCO_TOOLS_HOME) { $env:ROCO_TOOLS_HOME } else { "E:\RocoTools" }
$env:ROCO_TOOLS_HOME = $ROCOTOOLS_HOME
$ROCOTOOLS_DATA = "$ROCOTOOLS_HOME\src\assets\data"
$NRCUNPACK_DIR = "E:\rocom-capture\NrcUnpack"
$CUE4PARSE_SRC = "E:\rocom-capture\CUE4Parse_src"  # 本地修改版 CUE4Parse 源码
$SCRIPTS_DIR = "E:\rocom-capture\scripts"
$NRCUNPACK_EXE = "$NRCUNPACK_DIR\bin\Release\net10.0\NrcUnpack.exe"
# 套装/单品图标的源图(Suits 小图、SuitsPose 立绘、Icon 单品图),gen_fashion 从这里取
$APPEAR_RAW = "NRC/Content/NewRoco/Modules/System/Appearance/Raw"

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
# python: 一律用项目 .venv(AGENTS.md 口径:依赖由 uv 管理)。
# 衣柜贴图依赖 Pillow 的具体行为(11+ 的 resize 按 alpha 预乘,alpha=0 的 _D 会被抹黑),
# 用系统 Python 会随环境漂移,而且不会报错、只会悄悄产出坏贴图,所以这里宁可硬失败。
$VENV_PY = "E:\rocom-capture\.venv\Scripts\python.exe"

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
# 检查 python:项目 .venv + Pillow(衣柜/图标生成器都靠它)
if (-not (Test-Path $VENV_PY)) {
    Write-Err "缺少项目虚拟环境: $VENV_PY，请先在 E:\rocom-capture 跑 uv sync"
    exit 1
}
& $VENV_PY -c "import PIL" 2>$null
if ($LASTEXITCODE -ne 0) {
    Write-Err ".venv 里没有 Pillow，请先在 E:\rocom-capture 跑 uv sync"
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

# Step 2.5: 导出图标/活动/时装源图(Bin 解包不含这些资产,新精灵/技能/活动/时装图标靠这里补)
# 全部增量导出(已存在跳过), 实测只导新增文件仅 2~5 秒
Write-Step 2.5 4 "导出图标/活动/时装源图..."
if (Test-Path $NRCUNPACK_EXE) {
    $iconOut = & $NRCUNPACK_EXE --paks $PAKS_DIR --aes $AES_KEY --out $PARSED_DIR `
        --filter "NRC/Content/NewRoco/Modules/System/Common/Icon/Pet256" `
        --filter "NRC/Content/NewRoco/Modules/System/BattleUI/Raw/Atlas/SkillIcon" `
        --filter "NRC/Content/NewRoco/Modules/System/BattleUI/Raw/Atlas/FeatureIcon" `
        --filter "NRC/Content/NewRoco/Modules/System/Activity/Raw" `
        --filter "$APPEAR_RAW/Suits" --filter "$APPEAR_RAW/SuitsPose" --filter "$APPEAR_RAW/Icon" 2>&1
    Write-Host ($iconOut | Out-String)
    if ($LASTEXITCODE -eq 1) {
        Write-Warn "源图导出失败, 新精灵/技能/活动/时装图标可能缺失"
    } else {
        Write-OK "源图导出完成"
    }
} else {
    Write-Warn "NrcUnpack 未构建, 跳过源图导出: $NRCUNPACK_EXE"
}

# Step 3: 解码 .bytes → .json
Write-Step 3 4 "解码 Bin 配置..."
if (-not (Test-Path $BIN_DIR)) {
    Write-Err "Bin 目录不存在: $BIN_DIR"
    exit 1
}
Write-Host "  Python: $VENV_PY" -ForegroundColor Gray
$prevEAP = $ErrorActionPreference
$ErrorActionPreference = "Continue"
$decodeOutput = & $VENV_PY $DECODE_SCRIPT $BIN_DIR 2>&1
$ErrorActionPreference = $prevEAP
Write-Host ($decodeOutput | Out-String)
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
    $eggOutput = & $VENV_PY $fetchEggScript 2>&1
    $ErrorActionPreference = $prevEAP
    Write-Host ($eggOutput | Out-String)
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
$convertOutput = & $VENV_PY $CONVERT_SCRIPT $BIN_DIR $ROCOTOOLS_DATA 2>&1
$ErrorActionPreference = $prevEAP
Write-Host ($convertOutput | Out-String)
if ($LASTEXITCODE -ne 0) {
    Write-Err "转换失败 (exit code: $LASTEXITCODE)"
    exit 1
}
Write-OK "转换完成"

# Step 4.5: 精灵/技能图标(RocoTools public/icons)
# gen_icons 把新图集裁切/转码进主工程 img/skill 等;gen_rocotools_icons 再按 pets/skills 数据转 png
Write-Step 4.5 4 "更新 RocoTools 图标..."
$GEN_ICONS = "$SCRIPTS_DIR\gen_icons.py"
$GEN_TOOLS_ICONS = "$SCRIPTS_DIR\gen_rocotools_icons.py"
$prevEAP = $ErrorActionPreference
$ErrorActionPreference = "Continue"
if (Test-Path $GEN_ICONS) {
    $iconsOut = & $VENV_PY $GEN_ICONS 2>&1
    Write-Host (($iconsOut | Select-Object -Last 4) -join "`n")
    if ($LASTEXITCODE -ne 0) { Write-Warn "gen_icons 失败, 技能图标可能缺失" }
}
if (Test-Path $GEN_TOOLS_ICONS) {
    $toolsIconsOut = & $VENV_PY $GEN_TOOLS_ICONS 2>&1
    Write-Host ($toolsIconsOut | Out-String)
    if ($LASTEXITCODE -ne 0) {
        Write-Warn "RocoTools 图标生成失败, 其余数据已更新"
    } else {
        Write-OK "RocoTools 图标完成"
    }
} else {
    Write-Warn "图标生成器不存在: $GEN_TOOLS_ICONS"
}
$ErrorActionPreference = $prevEAP

# Step 4.6: 活动排期 activities.json + 活动图
# 之前漏了这一步: activities.json 一直停留在旧快照, 新版本活动(如 3400040 生蛋破壳日)进不来
Write-Host ""
Write-Host "[4.6] 更新活动数据 (gen_activities.py)..." -ForegroundColor Yellow
$GEN_ACTIVITIES = "$SCRIPTS_DIR\gen_activities.py"
if (-not (Test-Path $GEN_ACTIVITIES)) {
    Write-Warn "生成器不存在: $GEN_ACTIVITIES"
} else {
    $prevEAP = $ErrorActionPreference
    $ErrorActionPreference = "Continue"
    $activitiesOutput = & $VENV_PY $GEN_ACTIVITIES 2>&1
    $ErrorActionPreference = $prevEAP
    Write-Host ($activitiesOutput | Out-String)
    if ($LASTEXITCODE -ne 0) {
        Write-Warn "活动数据生成失败 (exit code: $LASTEXITCODE), 其余数据已更新"
    } else {
        Write-OK "活动数据完成"
    }
}

# Step 5: 时装表 fashion.json(品阶/上新日期/图标名) —— 时装页与衣柜卡片的元数据都靠它
# 图标源图(Suits/SuitsPose/Icon)已在 Step 2.5 导出, 这里不再重复导
Write-Host ""
Write-Host "[5] 更新时装数据 (gen_fashion.py)..." -ForegroundColor Yellow
$GEN_FASHION = "$SCRIPTS_DIR\gen_fashion.py"
if (-not (Test-Path $GEN_FASHION)) {
    Write-Warn "生成器不存在: $GEN_FASHION"
} else {
    $prevEAP = $ErrorActionPreference
    $ErrorActionPreference = "Continue"
    $fashionOutput = & $VENV_PY $GEN_FASHION 2>&1
    $ErrorActionPreference = $prevEAP
    Write-Host ($fashionOutput | Out-String)
    if ($LASTEXITCODE -ne 0) {
        Write-Warn "时装数据生成失败 (exit code: $LASTEXITCODE), 其余数据已更新"
    } else {
        Write-OK "时装数据完成"
    }
}

# Step 6: 3D 衣柜资产(网格/贴图/wardrobe.json)
# 默认不跑: 冷跑 15-25 分钟且产出约 300MB, 只有游戏新增时装/套装时才需要
$wardrobeOk = $false
if ($WithWardrobe) {
    Write-Host ""
    Write-Host "[6] 更新 3D 衣柜资产..." -ForegroundColor Yellow
    $WARDROBE_ROOT = "$ROCOTOOLS_HOME\public\wardrobe"
    $GEN_WARDROBE = "$SCRIPTS_DIR\gen_wardrobe.py"
    if (-not (Test-Path $GEN_WARDROBE)) {
        Write-Warn "生成器不存在: $GEN_WARDROBE"
    } else {
        # 路径缓存必须清掉, 否则游戏新增的模型/贴图扫不到
        # (老资源的变更不靠这里:导出清单全量递给 NrcUnpack,由它按 pak mtime 决定重导)
        foreach ($cache in @("$WARDROBE_ROOT\.avatar_list.txt", "$WARDROBE_ROOT\.index.txt")) {
            if (Test-Path $cache) {
                Remove-Item -LiteralPath $cache -Force
                Write-Host "  已清缓存: $cache" -ForegroundColor Gray
            }
        }
        $prevEAP = $ErrorActionPreference
        $ErrorActionPreference = "Continue"
        $wardrobeOutput = & $VENV_PY $GEN_WARDROBE 2>&1
        $ErrorActionPreference = $prevEAP
        Write-Host ($wardrobeOutput | Out-String)
        if ($LASTEXITCODE -ne 0) {
            Write-Warn "衣柜资产生成失败 (exit code: $LASTEXITCODE), 其余数据已更新"
        } else {
            Write-OK "衣柜资产完成"
            $wardrobeOk = $true
        }
    }
}

# Step 7: 3D 精灵资产(网格/贴图/petmodels.json)
# 组合 -WithWardrobe 时放在衣柜之后: 衣柜已删并重建 .index.txt, 这里直接复用新索引
$petsOk = $false
if ($WithPets) {
    Write-Host ""
    Write-Host "[7] 更新 3D 精灵资产..." -ForegroundColor Yellow
    $PETS_ROOT = "$ROCOTOOLS_HOME\public\petmodels"
    $GEN_PETS = "$SCRIPTS_DIR\gen_petmodels.py"
    if (-not (Test-Path $GEN_PETS)) {
        Write-Warn "生成器不存在: $GEN_PETS"
    } else {
        # 索引缓存不删的话, 游戏新增的精灵永远扫不到
        $petsCache = "$PETS_ROOT\.pets_index.txt"
        if (Test-Path $petsCache) {
            Remove-Item -LiteralPath $petsCache -Force
            Write-Host "  已清缓存: $petsCache" -ForegroundColor Gray
        }
        if (-not $WithWardrobe) {
            # 没跑衣柜时它那份索引可能是旧的, 精灵脚本会优先复用它, 这里一并清掉让精灵自建
            $wardrobeIndex = "$ROCOTOOLS_HOME\public\wardrobe\.index.txt"
            if (Test-Path $wardrobeIndex) {
                Remove-Item -LiteralPath $wardrobeIndex -Force
                Write-Host "  已清旧索引: $wardrobeIndex" -ForegroundColor Gray
            }
        }
        $prevEAP = $ErrorActionPreference
        $ErrorActionPreference = "Continue"
        $petsOutput = & $VENV_PY $GEN_PETS 2>&1
        $ErrorActionPreference = $prevEAP
        Write-Host ($petsOutput | Out-String)
        if ($LASTEXITCODE -ne 0) {
            Write-Warn "精灵资产生成失败 (exit code: $LASTEXITCODE), 其余数据已更新"
        } else {
            Write-OK "精灵资产完成"
            $petsOk = $true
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
if ($wardrobeOk) {
    Write-Host "  - 3D 衣柜资产已更新 (RocoTools\public\wardrobe)" -ForegroundColor Gray
}
if ($petsOk) {
    Write-Host "  - 3D 精灵资产已更新 (RocoTools\public\petmodels)" -ForegroundColor Gray
}
Write-Host "  - 如未启动, 运行: E:\rocom-capture\start_rocotools.ps1" -ForegroundColor Gray
Write-Host "  - 然后浏览器打开: http://127.0.0.1:5173/" -ForegroundColor Gray
Write-Host ""

# V12 提示
Write-Host "提示: 当前已完全支持 V11+V12 PAK 格式 (FConfigurableCrypto)" -ForegroundColor Cyan
Write-Host "  - V11 基础包: 完全支持" -ForegroundColor Gray
Write-Host "  - V12 补丁包: 完全支持 (压缩块逐块单段 MLE, 未压缩大文件 4KB 分块)" -ForegroundColor Gray
Write-Host ""

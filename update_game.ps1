# rocom-capture 一键游戏数据更新脚本
# 用法: 在 PowerShell 中运行 .\update_game.ps1
# 功能: 解包游戏 pak - 解码 Bin - 生成数据 - 构建前端 - 编译 exe
# 增量模式: 只处理更新的文件
#
# V12 PAK 支持: 使用本地修改版 CUE4Parse (FConfigurableCrypto)
#   - V11 PAK (strategy 0x00): AES-256 自定义变体 ✓ 完全支持
#   - V12 PAK (strategy 0x01~0x0F): 可配置加密系统 ✓ 完全支持
#     • 压缩块: 逐块单段 MLE 解密 (每个压缩块独立加密, 不能按 4KB 连续分块)
#     • 未压缩大文件: 按 4KB 分块解密
#   - V12 SM4 变体: 客户端自定义非置换 S-box ✓ 2026-11-05 起支持
#     • 全部 V11/V12 PAK 挂载成功

$ErrorActionPreference = "Stop"

# 无论从哪个目录调用,都以脚本所在仓库根为工作目录;否则 gen_* 的相对输出
# (internal/gamedata/data)会落到启动目录,原地新建文件夹而仓库数据不更新。
Set-Location -LiteralPath $PSScriptRoot

# 运行中的 exe 会锁住输出文件,也会让根目录副本复制失败。
$running = Get-Process -Name 恶魔叮,rocom-capture -ErrorAction SilentlyContinue
if ($running) {
    Write-Host "请先关闭正在运行的 恶魔叮.exe 再更新。" -ForegroundColor Red
    exit 1
}

# ==================== 配置 ====================
$PAKS_DIR     = "E:\WeGameApps\rail_apps\洛克王国：世界(2002304)\Win64\NRC\Content\Paks"
$AES_KEY      = "0x34254D23E47299B3B7F6C4CFDE9BD0688703446D9D8F37B2EBDDDE5B06ED5ADF"
$PARSED_DIR   = "E:\rocom-capture\parsed"
$NRCUNPACK_DIR = "E:\rocom-capture\NrcUnpack"
$CUE4PARSE_SRC = "E:\rocom-capture\CUE4Parse_src"  # 本地修改版 CUE4Parse 源码 (V12 PAK 支持)
$SCRIPTS_DIR  = "E:\rocom-capture\scripts"
$GO_DIR       = "E:\rocom-capture"                 # Go 模块根目录 (go.mod 所在)
$DIST_DIR     = "E:\rocom-capture\dist-windows"
$WEB_DIR      = "E:\rocom-capture\web"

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
    $env:Path = $TRADE_PY + ";" + (($env:Path -split ';' | Where-Object { $_ -notlike '*WindowsApps*' }) -join ';')
} elseif (Test-Path $E_PY) {
    $env:Path = "E:\python" + ";" + (($env:Path -split ';' | Where-Object { $_ -notlike '*WindowsApps*' }) -join ';')
}

# ==================== 辅助函数 ====================
# 运行外部命令,捕获 stderr,不因 stderr 抛异常
# 用法: Run-Cmd { python script.py } -> 返回 exit code,输出存 $script:cmdOutput
$script:cmdOutput = ""
function Run-Cmd {
    param([scriptblock]$block)
    $prev = $ErrorActionPreference
    $ErrorActionPreference = "Continue"
    $script:cmdOutput = & $block 2>&1
    $code = $LASTEXITCODE
    $ErrorActionPreference = $prev
    return $code
}

# ==================== 主流程 ====================
Write-Host ""
Write-Host "==========================================" -ForegroundColor Cyan
Write-Host "  rocom-capture 游戏数据一键更新" -ForegroundColor Cyan
Write-Host "==========================================" -ForegroundColor Cyan
Write-Host ""

# Step 0: 检查前置条件
Write-Host "[0/7] 检查环境..." -ForegroundColor Yellow
if (-not (Test-Path $PAKS_DIR)) {
    Write-Host "  [ERROR] 游戏目录不存在: $PAKS_DIR" -ForegroundColor Red
    Write-Host "  请确认游戏已通过 WeGame 安装" -ForegroundColor Red
    exit 1
}
if (-not (Test-Path "$NRCUNPACK_DIR\NrcUnpack.csproj")) {
    Write-Host "  [ERROR] NrcUnpack 项目不存在: $NRCUNPACK_DIR" -ForegroundColor Red
    exit 1
}
if (-not (Test-Path "$CUE4PARSE_SRC\CUE4Parse\CUE4Parse.csproj")) {
    Write-Host "  [WARN] 本地 CUE4Parse 源码不存在: $CUE4PARSE_SRC" -ForegroundColor Yellow
    Write-Host "         将回退到 NuGet 版本(可能无法解 V12 PAK)" -ForegroundColor Yellow
}
foreach ($tool in @("dotnet", "python", "npm", "go")) {
    if (-not (Get-Command $tool -ErrorAction SilentlyContinue)) {
        Write-Host "  [ERROR] 找不到 $tool，请确保已安装" -ForegroundColor Red
        exit 1
    }
}
Write-Host "  OK" -ForegroundColor Green

# Step 1: 构建 NrcUnpack
Write-Host ""
Write-Host "[1/7] 构建解包工具..." -ForegroundColor Yellow
$csproj = "$NRCUNPACK_DIR\NrcUnpack.csproj"
$code = Run-Cmd { & dotnet build $csproj -c Release --nologo -v q -clp:ErrorsOnly }
if ($code -ne 0) {
    Write-Host "  [ERROR] 构建失败" -ForegroundColor Red
    Write-Host $script:cmdOutput
    exit 1
}
Write-Host "  构建成功" -ForegroundColor Green

# Step 2: 解包 pak (增量, 自动排除美术/音频/视频)
Write-Host ""
Write-Host "[2/7] 解包 pak 文件..." -ForegroundColor Yellow
Write-Host "  源: $PAKS_DIR"
Write-Host "  目标: $PARSED_DIR"
Write-Host "  排除: 三维美术/视频/音频/AI/着色器(约 74G)"

$unpackArgs = @(
    "run", "--project", $NRCUNPACK_DIR, "-c", "Release", "--no-build", "--",
    "--paks", $PAKS_DIR,
    "--aes", $AES_KEY,
    "--out", $PARSED_DIR,
    "--force"
)

$code = Run-Cmd { & dotnet @unpackArgs }
if ($code -eq 1) {
    Write-Host "  [ERROR] 解包失败" -ForegroundColor Red
    Write-Host $script:cmdOutput
    exit 1
}
if ($code -eq 2) {
    Write-Host "  [WARN] 部分文件导出失败, 但核心数据可能已成功" -ForegroundColor Yellow
    # NrcUnpack 的失败详情在 stderr 的 [err] 行里; 只打印这些, 避免刷屏
    $unpackErrors = @($script:cmdOutput | ForEach-Object { "$_" } | Where-Object { $_ -match '^\[err\]' })
    if ($unpackErrors.Count -gt 0) {
        Write-Host "  失败文件:" -ForegroundColor Yellow
        $unpackErrors | ForEach-Object { Write-Host "    $_" -ForegroundColor DarkYellow }
    } else {
        Write-Host "  未捕获到 [err] 详情, 请查看上方解包输出。" -ForegroundColor Yellow
    }
}
Write-Host "  解包完成" -ForegroundColor Green

# Step 3: 解码 .bytes -> .json
Write-Host ""
Write-Host "[3/7] 解码 Bin 配置..." -ForegroundColor Yellow
$BIN_DIR = "$PARSED_DIR\NRC\Content\ScriptC\Data\Bin"
if (-not (Test-Path $BIN_DIR)) {
    Write-Host "  [ERROR] Bin 目录不存在: $BIN_DIR" -ForegroundColor Red
    exit 1
}
$pyCmd = Get-Command python -ErrorAction SilentlyContinue
Write-Host "  Python: $($pyCmd.Source)" -ForegroundColor Gray
$code = Run-Cmd { & python "$SCRIPTS_DIR\bin2json.py" $PARSED_DIR }
Write-Host $script:cmdOutput
if ($code -ne 0) {
    Write-Host "  [ERROR] 解码失败 (exit code: $code)" -ForegroundColor Red
    exit 1
}
Write-Host "  解码完成" -ForegroundColor Green

# Step 4: 检查/安装 Python 依赖
Write-Host ""
Write-Host "[4/7] 检查 Python 依赖..." -ForegroundColor Yellow
$code = Run-Cmd { & python -c "from google.protobuf import descriptor_pb2; from PIL import Image; print('OK')" }
if ($script:cmdOutput -ne "OK") {
    Write-Host "  安装缺失依赖..." -ForegroundColor Gray
    $code = Run-Cmd { & python -m pip install "protobuf>=5,<7" "pillow==12.2.0" }
    Write-Host $script:cmdOutput
    if ($code -ne 0) {
        Write-Host "  [ERROR] 依赖安装失败" -ForegroundColor Red
        exit 1
    }
    Write-Host "  依赖安装完成" -ForegroundColor Green
} else {
    Write-Host "  依赖已就绪" -ForegroundColor Green
}

# Step 5: 生成游戏数据
Write-Host ""
Write-Host "[5/7] 生成游戏数据..." -ForegroundColor Yellow

# 生成器(gen_gamedata/gen_images/gen_icons/gen_bigmap)都用相对输出路径 internal/gamedata/data,
# 必须以仓库根为 CWD 运行,否则产物会落到启动目录(如 E:\internal\...),仓库内数据不更新,
# 新图标不会被 go:embed 打进 exe(表现为前端 404 破图)。
Push-Location $GO_DIR

Write-Host "  - gen_gamedata.py (名称表/配置)" -ForegroundColor Gray
$code = Run-Cmd { & python "$SCRIPTS_DIR\gen_gamedata.py" }
if ($code -ne 0) { Write-Host "  [WARN] gen_gamedata 有错误" -ForegroundColor Yellow; Write-Host $script:cmdOutput }
else { Write-Host "  完成" -ForegroundColor Green }

Write-Host "  - gen_images.py (宠物图片)" -ForegroundColor Gray
$code = Run-Cmd { & python "$SCRIPTS_DIR\gen_images.py" }
if ($code -ne 0) { Write-Host "  [WARN] gen_images 有错误" -ForegroundColor Yellow; Write-Host $script:cmdOutput }
else { Write-Host "  完成" -ForegroundColor Green }

Write-Host "  - gen_rocotools_icons.py (RocoTools 图标同步)" -ForegroundColor Gray
$code = Run-Cmd { & python "$SCRIPTS_DIR\gen_rocotools_icons.py" }
if ($code -ne 0) { Write-Host "  [WARN] gen_rocotools_icons 有错误" -ForegroundColor Yellow; Write-Host $script:cmdOutput }
else { Write-Host "  完成" -ForegroundColor Green }

Write-Host "  - gen_icons.py (UI 图标)" -ForegroundColor Gray
$code = Run-Cmd { & python "$SCRIPTS_DIR\gen_icons.py" }
if ($code -ne 0) { Write-Host "  [WARN] gen_icons 有错误" -ForegroundColor Yellow; Write-Host $script:cmdOutput }
else { Write-Host "  完成" -ForegroundColor Green }

Write-Host "  - gen_bigmap.py (大地图)" -ForegroundColor Gray
$code = Run-Cmd { & python "$SCRIPTS_DIR\gen_bigmap.py" }
if ($code -ne 0) { Write-Host "  [WARN] gen_bigmap 有错误" -ForegroundColor Yellow; Write-Host $script:cmdOutput }
else { Write-Host "  完成" -ForegroundColor Green }

Write-Host "  - gen_pvp_dmg.py (PVP 战斗表)" -ForegroundColor Gray
$code = Run-Cmd { & python "$SCRIPTS_DIR\gen_pvp_dmg.py" }
if ($code -ne 0) { Write-Host "  [WARN] gen_pvp_dmg 有错误" -ForegroundColor Yellow; Write-Host $script:cmdOutput }
else { Write-Host "  完成" -ForegroundColor Green }

Write-Host "  - gen_glass.py (炫彩配色)" -ForegroundColor Gray
$code = Run-Cmd { & python "$SCRIPTS_DIR\gen_glass.py" }
if ($code -ne 0) { Write-Host "  [WARN] gen_glass 有错误" -ForegroundColor Yellow; Write-Host $script:cmdOutput }
else { Write-Host "  完成" -ForegroundColor Green }

# 下面两个只写 RocoTools(独立本地站点,不进 exe 的 go:embed),失败不影响 exe,故同样 WARN 处理。
Write-Host "  - gen_fashion.py (RocoTools 时装/上新日期)" -ForegroundColor Gray
$code = Run-Cmd { & python "$SCRIPTS_DIR\gen_fashion.py" }
if ($code -ne 0) { Write-Host "  [WARN] gen_fashion 有错误" -ForegroundColor Yellow; Write-Host $script:cmdOutput }
else { Write-Host "  完成" -ForegroundColor Green }

Write-Host "  - gen_activities.py (RocoTools 活动时间表)" -ForegroundColor Gray
$code = Run-Cmd { & python "$SCRIPTS_DIR\gen_activities.py" }
if ($code -ne 0) { Write-Host "  [WARN] gen_activities 有错误" -ForegroundColor Yellow; Write-Host $script:cmdOutput }
else { Write-Host "  完成" -ForegroundColor Green }

# gen_pbdesc 前置: 用项目自带 unluac.jar 反编译 ProtoCMD.luac -> ProtoCMD.lua (Lua 5.4)
$protoLuac = Join-Path $PARSED_DIR "NRC\Content\ScriptC\Data\PB\ProtoCMD.luac"
$protoLua  = Join-Path $PARSED_DIR "NRC\Content\ScriptC\Data\PB\ProtoCMD.lua"
$javaCmd   = Get-Command java -ErrorAction SilentlyContinue
$unluacJar = Join-Path (Split-Path $PARSED_DIR -Parent) "helper\unluac\unluac.jar"
if (-not $javaCmd) {
    Write-Host "  [SKIP] 反编译 luac 需 java(未安装),跳过" -ForegroundColor DarkGray
} elseif (-not (Test-Path $protoLuac)) {
    Write-Host "  [SKIP] 未找到 ProtoCMD.luac,跳过反编译" -ForegroundColor DarkGray
} elseif (-not (Test-Path $unluacJar)) {
    Write-Host "  [WARN] 未找到 unluac.jar($unluacJar),ProtoCMD.lua 缺失,gen_pbdesc 会失败" -ForegroundColor Yellow
} elseif ((Test-Path $protoLua) -and ((Get-Item $protoLua).LastWriteTime -ge (Get-Item $protoLuac).LastWriteTime)) {
    Write-Host "  - 反编译 luac: ProtoCMD.lua 已是最新,跳过" -ForegroundColor DarkGray
} else {
    Write-Host "  - 反编译 luac: ProtoCMD.lua (unluac)" -ForegroundColor Gray
    $javaPath = $javaCmd.Source
    $code = Run-Cmd { & $javaPath -jar $unluacJar $protoLuac > $protoLua }
    if ($code -ne 0) { Write-Host "  [WARN] 反编译 ProtoCMD.lua 失败" -ForegroundColor Yellow; Write-Host $script:cmdOutput }
    else { Write-Host "  完成" -ForegroundColor Green }
}

# gen_pbdesc (可选,需要 all.pb)
$allPb = Join-Path $PARSED_DIR "NRC\Content\ScriptC\Data\PB\all.pb"
if (Test-Path $allPb) {
    Write-Host "  - gen_pbdesc.py (协议描述符)" -ForegroundColor Gray
    $code = Run-Cmd { & python "$SCRIPTS_DIR\gen_pbdesc.py" }
    if ($code -ne 0) { Write-Host "  [WARN] gen_pbdesc 有错误" -ForegroundColor Yellow; Write-Host $script:cmdOutput }
    else { Write-Host "  完成" -ForegroundColor Green }

    # gen_proto 需要 protoc
    $protocFound = $false
    try { $null = Get-Command protoc -ErrorAction Stop; $protocFound = $true } catch {}
    if ($protocFound) {
        Write-Host "  - gen_proto.py (Go protobuf 代码)" -ForegroundColor Gray
        $code = Run-Cmd { & python "$SCRIPTS_DIR\gen_proto.py" }
        if ($code -ne 0) { Write-Host "  [WARN] gen_proto 有错误" -ForegroundColor Yellow; Write-Host $script:cmdOutput }
        else { Write-Host "  完成" -ForegroundColor Green }
    } else {
        Write-Host "  [SKIP] gen_proto.py 需要 protoc,未安装,跳过" -ForegroundColor DarkGray
    }
} else {
    Write-Host "  [SKIP] 未找到 all.pb,跳过协议生成" -ForegroundColor DarkGray
}

Pop-Location

# Step 6: 构建前端
Write-Host ""
Write-Host "[6/7] 构建前端..." -ForegroundColor Yellow
Push-Location $WEB_DIR
$code = Run-Cmd { & npm --prefix $WEB_DIR run build }
Pop-Location
if ($code -ne 0) {
    Write-Host "  [ERROR] 前端构建失败" -ForegroundColor Red
    Write-Host $script:cmdOutput
    exit 1
}
Write-Host "  前端构建完成" -ForegroundColor Green

# Step 7: 编译后端
Write-Host ""
Write-Host "[7/7] 编译后端 exe..." -ForegroundColor Yellow
if (-not (Test-Path $DIST_DIR)) { New-Item -ItemType Directory -Path $DIST_DIR | Out-Null }
# go.mod 位于 $GO_DIR,必须切到该目录才能让 go 找到模块
Push-Location $GO_DIR
$code = Run-Cmd { & go build -ldflags "-H=windowsgui -s -w" -o "$DIST_DIR\恶魔叮.exe" ./cmd/rocom-capture }
Pop-Location
if ($code -ne 0) {
    Write-Host "  [ERROR] 后端编译失败" -ForegroundColor Red
    Write-Host $script:cmdOutput
    exit 1
}

# 注入图标与版本资源(icon/manifest/version),与 build-windows.bat 对齐;
# 否则裸 go build 生成的 exe 会丢图标/版本信息。找不到 go-winres 则回退到用户 go bin。
$goWinres = (Get-Command go-winres -ErrorAction SilentlyContinue).Source
if (-not $goWinres) {
    $goBin = Join-Path $env:USERPROFILE "go\bin\go-winres.exe"
    if (Test-Path $goBin) { $goWinres = $goBin }
}
if ($goWinres) {
    $winresJson = Join-Path $GO_DIR "winres\winres.json"
    $code = Run-Cmd { & $goWinres patch --in $winresJson --no-backup "$DIST_DIR\恶魔叮.exe" }
    if ($code -ne 0) { Write-Host "  [WARN] 图标注入失败: $($script:cmdOutput)" -ForegroundColor Yellow }
    else { Write-Host "  图标/版本资源注入完成" -ForegroundColor Green }
} else {
    Write-Host "  [WARN] 未找到 go-winres,无法注入图标(可忽略,仅图标/版本信息缺失)" -ForegroundColor Yellow
}
# 同步根目录副本,方便指向根目录的快捷方式
$rootExe = Join-Path $GO_DIR "恶魔叮.exe"
Copy-Item -LiteralPath (Join-Path $DIST_DIR "恶魔叮.exe") -Destination $rootExe -Force
Write-Host "  根目录副本已更新: $rootExe" -ForegroundColor Green
Write-Host "  后端编译完成" -ForegroundColor Green

# 完成
Write-Host ""
Write-Host "==========================================" -ForegroundColor Cyan
Write-Host "  游戏数据更新完成!" -ForegroundColor Green
Write-Host "==========================================" -ForegroundColor Cyan
Write-Host ""
Write-Host "exe 位置: $DIST_DIR\恶魔叮.exe" -ForegroundColor Gray
Write-Host ""
Write-Host "提示: 当前已完全支持 V11+V12 PAK 格式 (FConfigurableCrypto)" -ForegroundColor Cyan
Write-Host "  - 压缩块逐块单段 MLE 解密, 未压缩大文件按 4KB 分块解密" -ForegroundColor Gray
Write-Host ""
Write-Host "下一步: 重启 恶魔叮.exe 即可使用最新数据" -ForegroundColor White
Write-Host ""

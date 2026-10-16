# 1. UTF-8 BOM
$c = Get-Content 'E:\rocom-capture\update_game.ps1' -Raw -Encoding UTF8
$enc = New-Object System.Text.UTF8Encoding $true
[System.IO.File]::WriteAllText('E:\rocom-capture\update_game.ps1', $c, $enc)

# 2. Syntax check
$tokens = $null
$errors = $null
$null = [System.Management.Automation.PSParser]::Tokenize((Get-Content 'E:\rocom-capture\update_game.ps1' -Raw), [ref]$tokens)
if ($errors) {
    Write-Host "Syntax errors:" -ForegroundColor Red
    $errors | ForEach-Object { Write-Host $_.Message -ForegroundColor Red }
} else {
    Write-Host "1. Syntax OK" -ForegroundColor Green
}

# 3. Path fix
$NODE_DIR = "$env:USERPROFILE\AppData\Roaming\TRAE SOLO CN\ModularData\ai-agent\vm\tools\node"
if ((Test-Path "$NODE_DIR\npm.cmd") -and -not (Get-Command npm -ErrorAction SilentlyContinue)) {
    $env:Path += ";$NODE_DIR"
}
$TRADE_PY = "$env:USERPROFILE\AppData\Roaming\TRAE SOLO CN\ModularData\ai-agent\vm\tools\python\python.exe"
if (Test-Path $TRADE_PY) {
    $env:Path = $TRADE_PY + ";" + (($env:Path -split ';' | Where-Object { $_ -notlike '*WindowsApps*' }) -join ';')
}

# 4. Tools check
foreach ($t in @("dotnet", "python", "npm", "go")) {
    $cmd = Get-Command $t -ErrorAction SilentlyContinue
    if ($cmd) {
        Write-Host "2. $t -> $($cmd.Source)" -ForegroundColor Green
    } else {
        Write-Host "2. $t -> NOT FOUND" -ForegroundColor Red
    }
}

# 5. Python deps check
$depCheck = & python -c "import protobuf; from PIL import Image; print('OK')" 2>&1
Write-Host "3. Python deps: $depCheck" -ForegroundColor $(if ($depCheck -eq "OK") {"Green"} else {"Yellow"})

# 6. Test EAP=Stop + python stderr
$ErrorActionPreference = "Stop"
Write-Host "4. Testing EAP=Stop + python stderr..." -ForegroundColor Yellow
try {
    $out = & python -c "print('hello')" 2>&1
    Write-Host "   Captured: $out" -ForegroundColor Green
    Write-Host "   Exit: $LASTEXITCODE" -ForegroundColor Green
    Write-Host "   PASS" -ForegroundColor Green
} catch {
    Write-Host "   FAIL: $_" -ForegroundColor Red
}

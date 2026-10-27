# 编译 + 打资源 + 部署两处 exe + 启动主 exe + 探测 4939
$ErrorActionPreference = 'Stop'
Set-Location 'E:\rocom-capture'
$env:CGO_ENABLED = '0'
go build -trimpath -ldflags '-s -w -H windowsgui' -o rocom-capture-new.exe ./cmd/rocom-capture
if ($LASTEXITCODE -ne 0) { Write-Host 'BUILD-FAIL'; exit 1 }
& (Join-Path $env:USERPROFILE 'go\bin\go-winres.exe') patch --in winres\winres.json --no-backup rocom-capture-new.exe
if ($LASTEXITCODE -ne 0) { Write-Host 'WINRES-FAIL'; exit 1 }
Get-Process rocom-capture,恶魔叮 -ErrorAction SilentlyContinue | Stop-Process -Force
Start-Sleep -Seconds 3
Copy-Item 'rocom-capture-new.exe' 'E:\rocom-capture\恶魔叮.exe' -Force
Copy-Item 'rocom-capture-new.exe' 'E:\rocom-capture\dist-windows\恶魔叮.exe' -Force
Remove-Item 'E:\rocom-capture\rocom-capture.exe','E:\rocom-capture\dist-windows\rocom-capture.exe' -Force -ErrorAction SilentlyContinue
Start-Process 'E:\rocom-capture\恶魔叮.exe'
Start-Sleep -Seconds 3
try {
  $r = Invoke-WebRequest -Uri 'http://127.0.0.1:4939/' -UseBasicParsing -TimeoutSec 5
  Write-Host ("DEPLOY-OK status=" + $r.StatusCode)
} catch {
  Write-Host ("PROBE-FAIL " + $_.Exception.Message)
}

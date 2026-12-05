$ROCOTOOLS_HOME = if ($env:ROCO_TOOLS_HOME) { $env:ROCO_TOOLS_HOME } else { "E:\RocoTools" }
$pets = Get-Content "$ROCOTOOLS_HOME\src\assets\data\pets.json" -Raw -Encoding UTF8 | ConvertFrom-Json

# Find the target pets and their evolution chains
$targets = @('足尖元件', '离心舞者', '加尔', '加灵', '加益', '黑化加尔', '咬咬小子', '胡桃王子')

Write-Host "=== Target pets and their egg groups ==="
foreach ($name in $targets) {
    $matches = @($pets | Where-Object { $_.name -eq $name -and $_.pictorial_book_id })
    foreach ($p in $matches) {
        $egs = ($p.egg_groups | ForEach-Object { $_.name }) -join ", "
        Write-Host "#$($p.pictorial_book_id) $($p.name) (id=$($p.id)) -> [$egs]"
        Write-Host "  Evolution chain:"
        foreach ($e in $p.evolution_chain) {
            Write-Host "    -> pet_id=$($e.pet_id) name=$($e.name) stage=$($e.stage)"
        }
    }
}

# Also check: are there other pets in the same evolution chains?
Write-Host "`n=== Checking evolution chain members ==="
$targetIds = @(414, 415, 416, 417, 418, 419, 420, 421)
foreach ($tid in $targetIds) {
    $p = $pets | Where-Object { $_.pictorial_book_id -eq $tid } | Select-Object -First 1
    if ($p) {
        Write-Host "`n#$tid $($p.name) evolution_chain:"
        foreach ($e in $p.evolution_chain) {
            $chainPet = $pets | Where-Object { $_.id -eq $e.pet_id } | Select-Object -First 1
            $egs = ""
            if ($chainPet -and $chainPet.egg_groups) {
                $egs = ($chainPet.egg_groups | ForEach-Object { $_.name }) -join ", "
            }
            Write-Host "    id=$($e.pet_id) name=$($e.name) stage=$($e.stage) egg_groups=[$egs]"
        }
    }
}

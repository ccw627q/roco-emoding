#!/bin/bash
export PATH="$HOME/.dotnet:$PATH"
cd /mnt/e/rocom-capture/scripts/unpack

PAKS_DIR="/mnt/e/WeGameApps/rail_apps/洛克王国：世界(2002304)/Win64/NRC/Content/Paks"
OUT_DIR="/mnt/e/rocom-capture/parsed"
AES_KEY="0x34254D23E47299B3B7F6C4CFDE9BD0688703446D9D8F37B2EBDDDE5B06ED5ADF"

echo "=== List Bin files ==="
dotnet run -c Release --no-build -- \
    --paks "$PAKS_DIR" \
    --out "$OUT_DIR" \
    --aes "$AES_KEY" \
    --filter "NRC/Content/ScriptC/Data/Bin" \
    --list "NPC_REFRESH" 2>&1 | head -30

echo ""
echo "=== Export Bin + PB data ==="
dotnet run -c Release --no-build -- \
    --paks "$PAKS_DIR" \
    --out "$OUT_DIR" \
    --aes "$AES_KEY" \
    --filter "NRC/Content/ScriptC/Data/Bin" \
    --filter "NRC/Content/ScriptC/Data/PB" \
    --force 2>&1 | tail -20

echo ""
echo "=== Check exported files ==="
find "$OUT_DIR" -name "NPC_REFRESH_CONTENT_CONF*" 2>/dev/null
find "$OUT_DIR" -name "*.bytes" 2>/dev/null | wc -l
find "$OUT_DIR" -name "*.non" 2>/dev/null | wc -l
find "$OUT_DIR" -name "all.pb" 2>/dev/null

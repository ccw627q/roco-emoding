#!/bin/bash
# Install CUE4Parse and unpack Bin data

export PATH="$HOME/.dotnet:$PATH"

echo "=== dotnet version ==="
dotnet --version

echo ""
echo "=== Clone CUE4Parse ==="
mkdir -p ~/Git/gh
if [ ! -d ~/Git/gh/CUE4Parse ]; then
    git clone https://github.com/FabianFG/CUE4Parse ~/Git/gh/CUE4Parse --depth 1
else
    echo "Already exists"
fi

echo ""
echo "=== Apply NRCLua patch ==="
# The patch from rocom-capture repo
PATCH_DIR="/mnt/e/rocom-capture/scripts/unpack/patches"
if [ -f "$PATCH_DIR/nrclua-luac-header.patch" ]; then
    cd ~/Git/gh/CUE4Parse
    git apply --check "$PATCH_DIR/nrclua-luac-header.patch" 2>/dev/null && \
        git apply "$PATCH_DIR/nrclua-luac-header.patch" && \
        echo "Patch applied" || echo "Patch already applied or failed"
else
    echo "Patch file not found: $PATCH_DIR/nrclua-luac-header.patch"
fi

echo ""
echo "=== Build unpack tool ==="
cd /mnt/e/rocom-capture/scripts/unpack
export CUE4PARSE_DIR="$HOME/Git/gh/CUE4Parse"
dotnet build -c Release --nologo 2>&1 | tail -10

echo ""
echo "=== Unpack Bin data ==="
PAKS_DIR="/mnt/e/WeGameApps/rail_apps/洛克王国：世界(2002304)/Win64/NRC/Content/Paks"
OUT_DIR="/mnt/e/rocom-capture/parsed"
AES_KEY="0x34254D23E47299B3B7F6C4CFDE9BD0688703446D9D8F37B2EBDDDE5B06ED5ADF"

# Build and run with filter to only extract Bin data
dotnet run -c Release --no-build -- \
    --paks "$PAKS_DIR" \
    --out "$OUT_DIR" \
    --aes "$AES_KEY" \
    --filter "NRC/Content/ScriptC/Data/Bin" \
    --filter "NRC/Content/ScriptC/Data/PB" \
    --no-post 2>&1 | tail -30

echo ""
echo "=== Run bin2json.py ==="
cd /mnt/e/rocom-capture
python scripts/bin2json.py 2>&1 | tail -10

echo ""
echo "=== Check NPC_REFRESH_CONTENT_CONF.json ==="
ls -la "parsed/NRC/Content/ScriptC/Data/Bin/BinDataCompressed/NPC_REFRESH_CONTENT_CONF.json" 2>&1
python -c "
import json
with open('parsed/NRC/Content/ScriptC/Data/Bin/BinDataCompressed/NPC_REFRESH_CONTENT_CONF.json', 'r', encoding='utf-8') as f:
    d = json.load(f)
rows = d.get('RocoDataRows', {})
print(f'Total rows: {len(rows)}')
# Count is_bonus_shining
bonus_count = 0
for k, v in rows.items():
    if v.get('is_bonus_shining'):
        bonus_count += 1
print(f'is_bonus_shining rows: {bonus_count}')
# Show a few examples
for i, (k, v) in enumerate(rows.items()):
    if v.get('is_bonus_shining'):
        print(f'  Example: id={k}, is_bonus_shining={v.get(\"is_bonus_shining\")}')
        if i >= 2:
            break
" 2>&1

#!/usr/bin/env python3
"""从解包配置生成炫彩头像配色表。

普通炫彩: COLOR_RANDOM_CONF.ui_color_1/ui_color_2(界面发光色);
隐藏炫彩: HIDDEN_GLASS_CONF.glass_color_1/glass_color_2(RGBA 0-1)。
输出 internal/gamedata/data/glass_styles.json,供玻璃头像轮廓光读取。
"""
import json
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
BIN = ROOT / "parsed/NRC/Content/ScriptC/Data/Bin/BinDataCompressed"
OUT = ROOT / "internal/gamedata/data/glass_styles.json"


def rows(name):
    return json.loads((BIN / name).read_text(encoding="utf-8"))["RocoDataRows"]


def hex_rgba(c):
    r, g, b = (max(0.0, min(1.0, float(x))) for x in c[:3])
    return "#%02x%02x%02x" % (round(r * 255), round(g * 255), round(b * 255))


common = {}
for k, v in rows("COLOR_RANDOM_CONF.json").items():
    c1, c2 = v.get("ui_color_1"), v.get("ui_color_2")
    if not c1 or not c2:
        continue
    common[k] = {"name": v.get("name", ""), "c1": c1, "c2": c2}

hidden = {}
for k, v in rows("HIDDEN_GLASS_CONF.json").items():
    c1, c2 = v.get("glass_color_1"), v.get("glass_color_2")
    if not c1 or not c2:
        continue
    hidden[k] = {
        "name": re.sub(r"<[^>]*>", "", v.get("name", "")).strip(),
        "c1": hex_rgba(c1),
        "c2": hex_rgba(c2),
        "season": v.get("active_season") or 0,
        "pets": v.get("season_pet") or [],
    }

OUT.write_text(
    json.dumps({"common": common, "hidden": hidden}, ensure_ascii=False, indent=1) + "\n",
    encoding="utf-8",
)
print(f"wrote {OUT}: common={len(common)} hidden={len(hidden)}")

#!/usr/bin/env python3
"""从解包配置生成炫彩头像配色表。

普通炫彩: COLOR_RANDOM_CONF.ui_color_1/ui_color_2(界面发光色);
隐藏炫彩: HIDDEN_GLASS_CONF.glass_color_1/glass_color_2(RGBA 0-1)。
输出 internal/gamedata/data/glass_styles.json,供玻璃头像轮廓光读取。
"""
import json
import re
from pathlib import Path
from PIL import Image

ROOT = Path(__file__).resolve().parents[1]
CONTENT = ROOT / "parsed/NRC/Content"
BIN = CONTENT / "ScriptC/Data/Bin/BinDataCompressed"
OUT = ROOT / "internal/gamedata/data/glass_styles.json"
DAZZ_DIR = ROOT / "internal/gamedata/data/img/dazzling"


def rows(name):
    return json.loads((BIN / name).read_text(encoding="utf-8"))["RocoDataRows"]


def hex_rgba(c):
    r, g, b = (max(0.0, min(1.0, float(x))) for x in c[:3])
    return "#%02x%02x%02x" % (round(r * 255), round(g * 255), round(b * 255))


_atlas_cache = {}


def crop_paper_sprite(ref: str, trim: bool = False):
    """按 PaperSprite'/Game/...' 引用从对应图集 PNG 裁出原图。"""
    if not ref or "/Game/" not in ref:
        return None
    m = re.search(r"'/Game/([^']+)'", ref)
    if not m:
        return None
    rel = m.group(1).split(".")[0]
    js_path = CONTENT / (rel + ".json")
    if not js_path.is_file():
        return None
    data = json.loads(js_path.read_text(encoding="utf-8"))
    sp = next((o.get("Properties") for o in data if o.get("Type") == "PaperSprite"), None)
    if not sp:
        return None
    uv = sp.get("BakedSourceUV") or {}
    dim = sp.get("BakedSourceDimension") or {}
    tex_path = (sp.get("BakedSourceTexture") or {}).get("ObjectPath", "")
    if not tex_path or not dim:
        return None
    tex_rel = re.sub(r"^NRC/Content/", "", tex_path).split(".")[0]
    png_path = CONTENT / (tex_rel + ".png")
    if not png_path.is_file():
        return None
    atlas = _atlas_cache.get(png_path)
    if atlas is None:
        atlas = Image.open(png_path).convert("RGBA")
        _atlas_cache[png_path] = atlas
    x, y = int(round(uv.get("X", 0))), int(round(uv.get("Y", 0)))
    w, h = int(round(dim.get("X", 0))), int(round(dim.get("Y", 0)))
    if w <= 0 or h <= 0:
        return None
    im = atlas.crop((x, y, x + w, y + h))
    if trim:
        bbox = im.getbbox()
        if bbox:
            im = im.crop(bbox)
    return im


common = {}
for k, v in rows("COLOR_RANDOM_CONF.json").items():
    c1, c2 = v.get("ui_color_1"), v.get("ui_color_2")
    if not c1 or not c2:
        continue
    common[k] = {"name": v.get("name", ""), "c1": c1, "c2": c2}

hidden = {}
DAZZ_DIR.mkdir(parents=True, exist_ok=True)
extracted = 0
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
    # 同步裁切游戏原版赛季色卡(hidden_<id>.webp)与赛季小标(season_<id>[_yise].webp)
    for field, out_name, trim in (
        ("glass_tips_pic", f"hidden_{k}.webp", False),
        ("icon", f"season_{k}.webp", True),
        ("yise_icon", f"season_{k}_yise.webp", True),
    ):
        dst = DAZZ_DIR / out_name
        if dst.exists():
            continue
        im = crop_paper_sprite(v.get(field, ""), trim=trim)
        if im is not None:
            im.save(dst, "WEBP", quality=92, method=6)
            extracted += 1

OUT.write_text(
    json.dumps({"common": common, "hidden": hidden}, ensure_ascii=False, indent=1) + "\n",
    encoding="utf-8",
)
print(f"wrote {OUT}: common={len(common)} hidden={len(hidden)} extracted_imgs={extracted}")

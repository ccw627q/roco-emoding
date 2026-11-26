"""从解包 ACTIVITY_CONF 生成 RocoTools 活动时间表 src/assets/data/activities.json + 活动图。

字段就是活动主表的原始列(前端 ActivitySchedule.jsx 按 appear_time/disappear_time 自己算
进行中/即将开始/已结束,这里不做时间过滤,保持与配置一致;测试/下架条目也会一起导出,
它们只会落在"已结束"分组里)。

图片两类(json 的 bg/icon 字段直接就是文件名(不含扩展名),前端拼 /icons/activities/<名>.webp):
  - bg_  ← image_path(Texture2D 活动主视觉,2048x1536,43 张唯一)。缩放后转 webp。
  - ic_  ← icon(PaperSprite 80x80 列表角标,150 张唯一,像素在共享图集
         Activity.png 里,按 BakedSourceUV 裁 —— 同 gen_icons.py 的 crop_sprite)。
         少数 icon 引用是整张 Texture2D(img_icon / img_icon1),直接转码。
产物落 RocoTools/public/icons/activities/,幂等(已存在跳过,--force 重编)。

前置:scripts/unpack.sh + bin2json.py 已产出 Bin JSON 与解包 PNG。
运行(任意目录,自动锚定仓库根):
    uv run python scripts/gen_activities.py [--force]
"""
import json
import os
import re
import sys

from PIL import Image

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
PARSED = os.environ.get("ROCOM_PARSED", r"E:\rocom-capture\parsed")
NRC = os.path.join(PARSED, "NRC")
BIN_DIR = os.path.join(NRC, "Content", "ScriptC", "Data", "Bin", "BinDataCompressed")
OUT = os.path.join(ROOT, "RocoTools", "src", "assets", "data", "activities.json")
ICON_OUT = os.path.join(ROOT, "RocoTools", "public", "icons", "activities")
FORCE = "--force" in sys.argv[1:]

BG_MAX_SIDE = 960  # 主视觉只用于卡片缩略图/弹层,960 足够清晰且 43 张约 3MB
FIELDS = [
    "id", "activity_type", "activity_name", "prompt_text", "activity_txt",
    "appear_time", "disappear_time", "world_level_required", "priority",
]

# basename 回退只在活动模块目录内检索:全解包树里 img_icon 这种通用名到处都有,全树索引会选错。
ACT_DIRS = [
    "NewRoco/Modules/System/Activity/Raw",
    "NewRoco/Modules/System/Activity/Res",
]


def refs(value):
    """资产引用串 -> /Game/... 路径列表(image_path 可能用 | 分隔多张,如男女洛克两套主视觉)。"""
    return re.findall(r"/Game/[^']+", value or "")


def game_to_src(ref):
    """<ref> -> 解包文件基路径(不含扩展名)。图集 ObjectPath 写成 NRC/Content/... 也要认。"""
    m = re.search(r"(?:/Game/|NRC/Content/|/Content/|^Content/)(.+)", ref)
    rel = re.sub(r"\.[^./]*$", "", m.group(1) if m else ref)
    return os.path.join(NRC, "Content", rel)


_idx = {}


def find(path_base, ext):
    p = path_base + ext
    if os.path.exists(p):
        return p
    if ext not in _idx:
        hit = {}
        for d in ACT_DIRS:
            for root, _, files in os.walk(os.path.join(NRC, "Content", d)):
                for f in files:
                    if f.endswith(ext):
                        hit.setdefault(f, os.path.join(root, f))
        _idx[ext] = hit
    return _idx[ext].get(os.path.basename(path_base) + ext, "")


_atlas = {}


def atlas(png_path):
    """图集 PNG 懒加载缓存:150 张精灵共用 2048x2048 的 Activity.png。"""
    if png_path not in _atlas:
        _atlas[png_path] = Image.open(png_path).convert("RGBA")
    return _atlas[png_path]


def emit(ref, dst, max_side=None, quality=88):
    """把一个资产引用转成 webp。PaperSprite 按 UV 裁块,Texture2D(或没有属性 JSON 的)整张转码。
    返回失败原因或 None。"""
    base = game_to_src(ref)
    sp = None
    jf = find(base, ".json")
    if jf:
        with open(jf, encoding="utf-8") as f:
            sp = next((o for o in json.load(f) if o.get("Type") == "PaperSprite"), None)
    if sp is not None:
        P = sp["Properties"]
        uv = P.get("BakedSourceUV") or {"X": 0, "Y": 0}  # 零值在导出 JSON 里被省略
        dim = P["BakedSourceDimension"]
        op = P["BakedSourceTexture"]["ObjectPath"]  # 图集写成 NRC/Content/.../Activity.0,不是 /Game/
        r = refs(op)
        apng = find(game_to_src(r[0] if r else op), ".png")
        if not apng:
            return "缺图集"
        x, y = int(uv["X"]), int(uv["Y"])
        im = atlas(apng).crop((x, y, x + int(dim["X"]), y + int(dim["Y"])))
    else:
        png = find(base, ".png")
        if not png:
            return "缺 PNG"
        im = Image.open(png).convert("RGBA")
    if max_side and max(im.size) > max_side:
        im.thumbnail((max_side, max_side))
    im.save(dst, "WEBP", quality=quality, method=4)
    return None


def gen_images(items):
    """为导出的每一行产出主视觉(bg_)/角标(ic_),并把文件名写回该行。返回统计。"""
    os.makedirs(ICON_OUT, exist_ok=True)
    todo = {}  # 输出名 -> ref,同名只处理一次
    for a in items:
        bg, ic = refs(a.pop("_image_path")), refs(a.pop("_icon"))
        a["bg"] = "bg_" + os.path.basename(game_to_src(bg[0])) if bg else ""
        a["icon"] = "ic_" + os.path.basename(game_to_src(ic[0])) if ic else ""
        if a["bg"]:
            todo[a["bg"]] = bg[0]
        if a["icon"]:
            todo[a["icon"]] = ic[0]
    done = kept = miss = 0
    for name, ref in sorted(todo.items()):
        is_bg = name.startswith("bg_")
        dst = os.path.join(ICON_OUT, name + ".webp")
        if os.path.exists(dst) and not FORCE:
            kept += 1
            continue
        why = emit(ref, dst, BG_MAX_SIDE if is_bg else None, 80 if is_bg else 88)
        if why:
            print(f"  {name}: {why}")
            miss += 1
        else:
            done += 1
    # 源缺图(如 白发路路 主视觉美术未上线)时不要把引用留在 json 里,否则前端是碎图
    for a in items:
        for k in ("bg", "icon"):
            if a[k] and not os.path.exists(os.path.join(ICON_OUT, a[k] + ".webp")):
                a[k] = ""
    return done, kept, miss, len(todo)


def main():
    src = os.path.join(BIN_DIR, "ACTIVITY_CONF.json")
    if not os.path.exists(src):
        raise SystemExit(f"缺解码 JSON: {src}\n请先跑 scripts/unpack.sh(或 scripts/bin2json.py)解码 .bytes。")
    with open(src, encoding="utf-8") as f:
        rows = json.load(f)["RocoDataRows"]

    # 只合并「展示字段完全一样」的行: 同一活动会按回归批次登记成多行, 但多行之间通常简介文案
    # 不同(星光的祝福: 两周多 / 一个多月 / 两个多月没见 —— 那是给不同退坑时长的批次, 是有效信息,
    # 必须保留)。真正该压掉的是连名字+起止+简介+详情都一字不差、只有 id/base_id 不同的重复卡片。
    out = []
    seen = set()
    for r in rows.values():
        item = {k: r.get(k) for k in FIELDS}
        key = (item["activity_name"], item["appear_time"], item["disappear_time"],
               item["prompt_text"], item["activity_txt"])
        if key in seen:
            continue
        seen.add(key)
        item["_image_path"] = r.get("image_path")
        item["_icon"] = r.get("icon")
        out.append(item)

    done, kept, miss, uniq = gen_images(out)
    dated = sum(1 for a in out if a["appear_time"] and a["disappear_time"])
    os.makedirs(os.path.dirname(OUT), exist_ok=True)
    with open(OUT, "w", encoding="utf-8") as f:
        json.dump(out, f, ensure_ascii=False)
    print(f"activities.json: 活动 {len(out)}(原表 {len(rows)}, 去重掉 {len(rows) - len(out)}; "
          f"有起止时间 {dated}) -> {OUT}")
    print(f"活动图: 唯一 {uniq}  新转 {done}  已存在跳过 {kept}  源缺失 {miss} "
          f"(有主视觉 {sum(1 for a in out if a['bg'])} / 有角标 {sum(1 for a in out if a['icon'])}) -> {ICON_OUT}")


if __name__ == "__main__":
    main()

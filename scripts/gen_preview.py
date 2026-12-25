# -*- coding: utf-8 -*-
r"""从游戏预下载 PAK 生成恶魔叮工具箱（E:\RocoTools）独立「预下载前瞻」专区数据与 WebP 素材。

完全独立于正式数据表：
  - 清单输出：E:\RocoTools\src\assets\data\preview.json
  - 图片素材：E:\RocoTools\public\preview\{pets,suits,posters,fashion_items,skills,features,banners}\*.webp
  - 不修改 pets.json / fashion.json / wardrobe.json / petmodels.json 等任何正式数据。

用法:
  E:\emoding\.venv\Scripts\python.exe E:\emoding\scripts\gen_preview.py --paks <paks_dir> [--bin-out <decoded_bin_dir>] [--version "1.120 (S6 共绘祈愿)"]
"""
import argparse
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
from collections import defaultdict
from datetime import date
from pathlib import Path

from PIL import Image

ROOT = Path(__file__).resolve().parent.parent
TOOLS = Path(os.environ.get("ROCO_TOOLS_HOME", r"E:\RocoTools"))
OLD_PARSED = Path(os.environ.get("ROCOM_PARSED", r"E:\emoding\parsed"))
OLD_BIN = OLD_PARSED / "NRC/Content/ScriptC/Data/Bin"
UNPACK_EXE = ROOT / "NrcUnpack/bin/Release/net10.0/NrcUnpack.exe"
AES_KEY = "0x34254D23E47299B3B7F6C4CFDE9BD0688703446D9D8F37B2EBDDDE5B06ED5ADF"

TYPE_CODE_MAP = {
    "Com": "普通", "Nor": "普通", "Gra": "草", "Fir": "火", "Wat": "水",
    "Lig": "光", "Roc": "岩", "Ear": "地", "Ice": "冰", "Dra": "龙",
    "Ele": "电", "Poi": "毒", "Ins": "虫", "Wor": "虫", "Wus": "武",
    "Win": "翼", "Men": "萌", "Gho": "幽", "Dem": "恶", "Mac": "机械",
    "Ill": "幻", "Psi": "幻", "Air": "空", "Fly": "翼",
}

PART_PREFIX_MAP = {
    "01": "发型", "04": "瞳色", "05": "瞳孔", "07": "上衣/连衣",
    "08": "手饰", "09": "下装", "10": "袜子", "11": "鞋子",
    "12": "背包", "13": "帽子", "14": "玩偶服", "21": "头饰", "22": "面饰",
}


def load_rows(path: Path):
    if not path.exists():
        return {}
    d = json.loads(path.read_text(encoding="utf-8"))
    return d.get("RocoDataRows", d) if isinstance(d, dict) else d


def load_loc(path: Path):
    if not path.exists():
        return {}
    d = json.loads(path.read_text(encoding="utf-8"))
    if isinstance(d, dict) and "LocalizationStrings" in d:
        return d["LocalizationStrings"]
    return d


def run_unpack(paks_dir: Path, extra_args: list[str]) -> str:
    cmd = [str(UNPACK_EXE), "--paks", str(paks_dir), "--aes", AES_KEY, *extra_args]
    r = subprocess.run(cmd, cwd=str(ROOT), capture_output=True, text=True, encoding="utf-8", errors="replace")
    if r.returncode not in (0, 2):
        sys.exit(f"NrcUnpack 失败 (exit={r.returncode}):\n{r.stdout[-1000:]}\n{r.stderr[-1000:]}")
    return r.stdout


def existing_stems(folder: Path) -> set[str]:
    if not folder.exists():
        return set()
    return {p.stem.lower() for p in folder.iterdir() if p.is_file()}


def save_webp(src_png: Path, dst_webp: Path, max_side: int | None = None, quality: int = 84) -> tuple[int, int]:
    dst_webp.parent.mkdir(parents=True, exist_ok=True)
    with Image.open(src_png) as im:
        im = im.convert("RGBA")
        w, h = im.size
        if max_side and max(w, h) > max_side:
            scale = max_side / max(w, h)
            nw, nh = max(1, int(round(w * scale))), max(1, int(round(h * scale)))
            im = im.resize((nw, nh), Image.Resampling.LANCZOS)
            w, h = nw, nh
        im.save(dst_webp, "WEBP", quality=quality, method=4)
        return w, h


def build_pet_resolver():
    """构建从立绘/模型名到中文名/ID/形态的映射器（目标 100% 命中）。"""
    pets_list = json.loads((TOOLS / "src/assets/data/pets.json").read_text(encoding="utf-8"))
    old_pb = load_rows(OLD_BIN / "BinDataCompressed/PETBASE_CONF.json")
    old_mc = load_rows(OLD_BIN / "BinDataCompressed/MODEL_CONF.json")

    by_exact = {}      # stem.lower() -> dict
    by_dir = {}        # model_dir.lower() -> dict
    by_base = {}       # dir_without_slot.lower() -> dict
    by_family = defaultdict(list)  # e.g. 'poi_xiaohongshi' -> [(stage, info), ...]

    def reg_info(pid, name, form, types=None, book_id=0, res_stem=""):
        return {
            "petId": int(pid),
            "name": name,
            "form": form or "",
            "types": types or [],
            "bookId": int(book_id or 0),
            "existingImg": res_stem,
        }

    # Index pets.json
    pets_by_id = {}
    for p in pets_list:
        pid = int(p["id"])
        jl_res = str(p.get("JL_res") or "").split("/")[-1].split(".")[0]
        info = reg_info(pid, p.get("name", ""), p.get("form"), p.get("types"), p.get("pictorial_book_id"), jl_res)
        pets_by_id[pid] = info
        for field in ("JL_res", "JL_shiny_res"):
            v = str(p.get(field) or "")
            if not v:
                continue
            st = v.split("/")[-1].split(".")[0].lower()
            by_exact.setdefault(st, info)
            m = re.match(r"img_(.+)_(001|002|101|102)_res$", st)
            if m:
                by_base.setdefault(m.group(1), info)

    # Index MODEL_CONF -> PETBASE_CONF
    mc_dir = {}
    for mid, row in old_mc.items():
        mp = str(row.get("path", ""))
        m = re.search(r"/Pets/([^/]+)/", mp, re.I)
        if m:
            mc_dir[int(mid)] = m.group(1).lower()

    for pid_s, pb in sorted(old_pb.items(), key=lambda x: int(x[0])):
        pid = int(pid_s)
        info = pets_by_id.get(pid) or reg_info(pid, pb.get("name", ""), pb.get("form"))
        mcid = pb.get("model_conf")
        if mcid and int(mcid) in mc_dir:
            d = mc_dir[int(mcid)]
            by_dir.setdefault(d, info)
            m = re.match(r"(.+)_(001|002|101|102)$", d)
            if m:
                base = m.group(1)
                by_base.setdefault(base, info)
                fm = re.match(r"^([a-z]+_[a-z]+)(\d+)(ar|bo)?$", base)
                if fm:
                    by_family[fm.group(1)].append((int(fm.group(2)), info))
            else:
                by_base.setdefault(d, info)

    # Known sibling overrides for 2-stage / 3-stage gaps in MODEL_CONF
    extra_base_map = {
        "poi_xiaohongshi3": ("红膏女爵", 3648),
        "wus_qiangweijian1": ("蔷薇茧", 3688),
        "men_tangwanyimiao2": ("蜜糖砂翁", 3860),
    }

    def resolve(stem: str):
        """解析 img_<base>_<slot>_Res -> (base_key, slot, is_shiny, info_dict)"""
        m = re.match(r"^img_(.+)_(001|002|101|102)_Res$", stem, re.I)
        if not m:
            return stem, "001", False, {"petId": 0, "name": stem, "form": "", "types": [], "bookId": 0, "existingImg": ""}
        base_orig = m.group(1)
        slot = m.group(2)
        is_shiny = slot in ("101", "102")
        # Group normal _001 with _101, and _002 with _102
        group_suffix = "002" if slot in ("002", "102") else "001"
        group_key = f"{base_orig}_{group_suffix}"

        low_stem = stem.lower()
        low_base = base_orig.lower()

        info = None
        if low_base in extra_base_map:
            nm, pid = extra_base_map[low_base]
            info = dict(pets_by_id.get(pid) or reg_info(pid, nm, ""))
        if not info:
            info = by_exact.get(low_stem) or by_dir.get(f"{low_base}_{slot}") or by_dir.get(f"{low_base}_001") or by_base.get(low_base)
        if info:
            info = dict(info)

        # Handle Ar (regional form) / Bo (boss form) fallback by stripping suffix
        tag_form = ""
        if low_base.endswith("ar"):
            tag_form = "地区形态"
            if not info:
                stripped = low_base[:-2]
                # Try exact stage or stage-1 (e.g. Wus_HaiBao3Ar -> Wus_HaiBao2)
                info = by_base.get(stripped)
                if not info:
                    fm = re.match(r"^([a-z]+_[a-z]+)(\d+)$", stripped)
                    if fm and fm.group(1) in by_family:
                        # Take highest stage <= requested stage
                        cands = sorted(by_family[fm.group(1)], key=lambda x: x[0])
                        want = int(fm.group(2))
                        pick = [c for c in cands if c[0] <= want]
                        info = dict((pick[-1] if pick else cands[-1])[1])
                if info:
                    info = dict(info)
                    info["form"] = info["form"] or tag_form
        elif low_base.endswith("bo"):
            tag_form = "首领形态"
            if not info:
                stripped = low_base[:-2]
                for stg in ("3", "2", "1", ""):
                    if stripped + stg in by_base:
                        info = dict(by_base[stripped + stg])
                        info["form"] = tag_form
                        break
            else:
                if not info.get("form"):
                    info["form"] = tag_form

        if not info:
            info = reg_info(0, base_orig, tag_form)
        elif tag_form and not info.get("form"):
            info["form"] = tag_form

        return group_key, slot, is_shiny, info

    return resolve


def parse_pet_forms_from_loc(predl_bin: Path):
    """从 BinLocalize/dev_CN/PETBASE_CONF 增量提取新精灵/新形态简介卡片。"""
    old_l = load_loc(OLD_BIN / "BinLocalize/dev_CN/PETBASE_CONF.json")
    new_l = load_loc(predl_bin / "BinLocalize/dev_CN/PETBASE_CONF.json")
    added = [(int(k), v.strip()) for k, v in new_l.items() if k not in old_l and k.isdigit() and v.strip()]
    added.sort(key=lambda x: x[0])

    # Group contiguous (name, [form], desc) entries while filtering out system/test/boss noise
    skip_words = ("测试", "技能鸭吉吉", "模板", "占位", "专用", "玩法用", "变形用", "NPC", "剧情")
    items = []
    i = 0
    while i < len(added):
        k, s = added[i]
        # Skip orphaned long description at start
        if len(s) > 20:
            i += 1
            continue
        if any(w in s for w in skip_words):
            i += 1
            continue
        name = s
        form = ""
        desc = ""
        j = i + 1
        if j < len(added) and added[j][0] == k + 1:
            nxt = added[j][1]
            if len(nxt) <= 18 and not nxt.endswith("。") and (
                "的样子" in nxt or "形态" in nxt or "鸭" in nxt or "领主" in nxt or "试炼" in nxt or "王者" in nxt
            ):
                form = nxt
                j += 1
                if j < len(added) and added[j][0] == k + 2 and len(added[j][1]) > 15:
                    desc = added[j][1]
                    j += 1
            elif len(nxt) > 15:
                desc = nxt
                j += 1
        if desc and not any(w in (name + form) for w in skip_words):
            items.append({"name": name, "form": form, "desc": desc})
        i = max(j, i + 1)
    # Deduplicate by (name, form)
    seen = set()
    uniq = []
    for it in items:
        key = (it["name"], it["form"])
        if key not in seen:
            seen.add(key)
            uniq.append(it)
    return uniq


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--paks", required=True, help="预下载 PAK 所在目录")
    ap.add_argument("--bin-out", default="", help="已解包并解码的预下载 Bin 目录（含 BinDataCompressed 和 BinLocalize）")
    ap.add_argument("--version", default="1.120（S6 共绘祈愿）", help="版本展示标题")
    ap.add_argument("--res-version", default="1.120.1.229", help="资源版本号")
    ap.add_argument("--release-date", default="2026-12-31", help="预计上线日期")
    args = ap.parse_args()

    paks_dir = Path(args.paks)
    if not paks_dir.is_dir():
        sys.exit(f"PAK 目录不存在: {paks_dir}")

    predl_bin = Path(args.bin_out) if args.bin_out else None

    print(f"[1/5] 扫描预下载 PAK 全量索引: {paks_dir}")
    listing = run_unpack(paks_dir, ["--no-exclude", "--list"])
    predl_paths = [
        l.strip() for l in listing.splitlines()
        if l.strip() and not l.startswith("挂载 ") and not l.startswith("共 ")
    ]
    predl_set = set(predl_paths)
    print(f"  共 {len(predl_paths)} 个资产路径")

    # 读现网全量 ArtRes 索引
    wardrobe_idx = TOOLS / "public/wardrobe/.index.txt"
    old_artres = set()
    if wardrobe_idx.exists():
        for l in wardrobe_idx.read_text(encoding="utf-8", errors="replace").splitlines():
            p = l.split("\t")[0].strip()
            if p:
                old_artres.add(p.lower())

    # 现网已有资产集合
    old_pet256 = existing_stems(TOOLS / "public/icons/pets256") | existing_stems(OLD_PARSED / "NRC/Content/NewRoco/Modules/System/Common/Icon/Pet256")
    old_pet_icons_tools = {p.stem.lower(): p.name for p in (TOOLS / "public/icons/pets256").glob("*") if p.is_file()}
    old_suits = existing_stems(OLD_PARSED / "NRC/Content/NewRoco/Modules/System/Appearance/Raw/Suits")
    old_poses = existing_stems(OLD_PARSED / "NRC/Content/NewRoco/Modules/System/Appearance/Raw/SuitsPose")
    old_appear_icon = existing_stems(OLD_PARSED / "NRC/Content/NewRoco/Modules/System/Appearance/Raw/Icon")
    old_posters = existing_stems(TOOLS / "public/fashion_posters") | existing_stems(OLD_PARSED / "NRC/Content/NewRoco/Modules/System/Appearance/Raw/CostumeBg/Big")
    old_skillicon = existing_stems(TOOLS / "public/icons/skills") | existing_stems(OLD_PARSED / "NRC/Content/NewRoco/Modules/System/BattleUI/Raw/Atlas/SkillIcon")
    old_featicon = existing_stems(TOOLS / "public/icons/features") | existing_stems(OLD_PARSED / "NRC/Content/NewRoco/Modules/System/BattleUI/Raw/Atlas/FeatureIcon")

    # 统计预下载全新 3D 精灵目录 & 3D 衣柜单品系列
    old_pet_3d_dirs = set()
    old_avatar_dirs = set()
    for p in old_artres:
        m = re.match(r"nrc/content/artres/animsequence/pets/([^/]+)/", p)
        if m:
            old_pet_3d_dirs.add(m.group(1))
        m2 = re.match(r"nrc/content/artres/animsequence/human/pc/(pc[12])/avatar/([^/]+)/([^/]+)/", p)
        if m2:
            old_avatar_dirs.add((m2.group(1), m2.group(2), m2.group(3)))

    new_pet_3d_dirs = set()
    new_pet_3d_skm_dirs = set()
    for p in predl_paths:
        m = re.match(r"NRC/Content/ArtRes/AnimSequence/Pets/([^/]+)/(.+)", p, re.I)
        if m:
            d = m.group(1).lower()
            if d not in old_pet_3d_dirs:
                new_pet_3d_dirs.add(d)
                if re.search(r"/SKM_.*_Skin\.uasset$", p, re.I):
                    new_pet_3d_skm_dirs.add(d)

    new_avatar_3d_folders = set()
    new_avatar_3d_series = set()
    for p in predl_paths:
        m = re.match(r"NRC/Content/ArtRes/AnimSequence/Human/PC/(PC[12])/Avatar/([^/]+)/([^/]+)/(SKM|SM)_[^/]+\.uasset$", p, re.I)
        if m:
            key = (m.group(1).lower(), m.group(2).lower(), m.group(3).lower())
            if key not in old_avatar_dirs:
                new_avatar_3d_folders.add(key)
                fid = m.group(3)
                if len(fid) >= 6:
                    new_avatar_3d_series.add(fid[3:6])

    print(f"[2/5] 筛选新增资产（全新 3D 精灵目录 {len(new_pet_3d_dirs)} / 含网格 {len(new_pet_3d_skm_dirs)}，全新 3D 时装夹 {len(new_avatar_3d_folders)}）")

    # 收集所有待导出的 uasset 路径
    export_paths = []

    # --- A. 精灵立绘（优先导 Pet1024 缩到 384px WebP，回退 Pet256）---
    pet1024_map = {}
    pet256_map = {}
    for p in predl_paths:
        if p.startswith("NRC/Content/NewRoco/Modules/System/Common/Icon/Pet1024/") and p.endswith(".uasset"):
            pet1024_map[Path(p).stem.lower()] = p
        elif p.startswith("NRC/Content/NewRoco/Modules/System/Common/Icon/Pet256/") and p.endswith(".uasset"):
            pet256_map[Path(p).stem.lower()] = p

    new_pet_stems = sorted(k for k in pet256_map if k not in old_pet256)
    pet_export_src = {}
    for k in new_pet_stems:
        u = pet1024_map.get(k) or pet256_map[k]
        pet_export_src[k] = u
        export_paths.append(u)

    # --- B. 新时装 SuitsPose / Suits / Posters / Item Icons ---
    new_pose_paths = {}
    new_suit_paths = {}
    new_ficon_paths = {}
    new_poster_paths = {}
    for p in predl_paths:
        if not p.endswith(".uasset"):
            continue
        st = Path(p).stem
        stl = st.lower()
        if p.startswith("NRC/Content/NewRoco/Modules/System/Appearance/Raw/SuitsPose/"):
            if stl not in old_poses:
                new_pose_paths[st] = p
                export_paths.append(p)
        elif p.startswith("NRC/Content/NewRoco/Modules/System/Appearance/Raw/Suits/"):
            if stl not in old_suits:
                new_suit_paths[st] = p
                export_paths.append(p)
        elif p.startswith("NRC/Content/NewRoco/Modules/System/Appearance/Raw/Icon/"):
            if stl not in old_appear_icon:
                new_ficon_paths[st] = p
                export_paths.append(p)
        elif p.startswith("NRC/Content/NewRoco/Modules/System/Appearance/Raw/CostumeBg/"):
            # 仅收录新期次（如 13201/13202）的 Big / Activity / ActivityTitle
            m = re.search(r"/(Big|Activity|ActivityTitle)/img_FashionMall_(?:big|activity|ActivityTitle)_(\d+)\.uasset$", p, re.I)
            if m:
                kind, pid = m.group(1), m.group(2)
                if pid not in old_posters and f"img_fashionmall_big_{pid}" not in old_posters:
                    new_poster_paths[(kind, pid)] = p
                    export_paths.append(p)

    # --- C. 技能 / 特性图标 ---
    new_skill_paths = {}
    new_feat_paths = {}
    for p in predl_paths:
        if not p.endswith(".uasset"):
            continue
        st = Path(p).stem
        stl = st.lower()
        if p.startswith("NRC/Content/NewRoco/Modules/System/BattleUI/Raw/Atlas/SkillIcon/"):
            if stl not in old_skillicon:
                new_skill_paths[st] = p
                export_paths.append(p)
        elif p.startswith("NRC/Content/NewRoco/Modules/System/BattleUI/Raw/Atlas/FeatureIcon/"):
            if stl not in old_featicon:
                new_feat_paths[st] = p
                export_paths.append(p)

    # --- D. 精选活动/Boss 视觉图（LegendaryBattle + Activity/Raw/Textures + ActivityBaifalulu/img_Pet_*）---
    old_act_raw = {
        p.relative_to(OLD_PARSED).as_posix().lower()
        for p in (OLD_PARSED / "NRC/Content/NewRoco/Modules/System/Activity/Raw").rglob("*.json")
    } if (OLD_PARSED / "NRC/Content/NewRoco/Modules/System/Activity/Raw").exists() else set()
    banner_candidates = {}
    for p in predl_paths:
        if not p.endswith(".uasset"):
            continue
        if p.startswith("NRC/Content/NewRoco/Modules/System/Activity/Raw/"):
            if (p[:-7] + ".json").lower() in old_act_raw:
                continue
            rel = p[len("NRC/Content/NewRoco/Modules/System/Activity/Raw/"):-7]
            if (
                rel.startswith("LegendaryBattle/")
                or rel.startswith("Textures/")
                or re.match(r"ActivityBaifalulu/img_Pet_", rel, re.I)
                or re.match(r"ActivityNewYearLuckyBag/img_NewYearLuckyBag_Bg$", rel, re.I)
            ):
                banner_candidates[rel] = p
                export_paths.append(p)

    print(f"  待导出资产总计: {len(export_paths)} 个（精灵 {len(pet_export_src)}，时装立绘 {len(new_pose_paths)}，海报 {len(new_poster_paths)}，单品 {len(new_ficon_paths)}，技能 {len(new_skill_paths)}，特性 {len(new_feat_paths)}，活动图 {len(banner_candidates)}）")

    # 批量导出到临时目录
    raw_dir = Path(tempfile.mkdtemp(prefix="emoding_preview_raw_"))
    out_public = TOOLS / "public/preview"
    if out_public.exists():
        shutil.rmtree(out_public)
    out_public.mkdir(parents=True, exist_ok=True)

    try:
        print(f"[3/5] 批量导出源图 ({len(export_paths)} 项)...")
        with tempfile.NamedTemporaryFile("w", suffix=".txt", delete=False, encoding="utf-8") as f:
            f.write("\n".join(dict.fromkeys(export_paths)))
            pf = f.name
        try:
            out_log = run_unpack(paks_dir, ["--out", str(raw_dir), "--paths-from", pf, "--force"])
            for line in out_log.strip().splitlines()[-3:]:
                print(" ", line)
        finally:
            os.remove(pf)

        print("[4/5] 转码 WebP 并组装结构化清单...")

        def exported_png(uasset_path: str) -> Path | None:
            p = raw_dir / Path(uasset_path).with_suffix(".png")
            return p if p.exists() else None

        # --- 组装精灵列表（本体 + 异色成对归组）---
        resolve_pet = build_pet_resolver()
        pet_groups = {}
        for k in new_pet_stems:
            u = pet_export_src[k]
            orig_stem = Path(u).stem
            png = exported_png(u)
            if not png:
                continue
            rel_webp = f"pets/{orig_stem}.webp"
            save_webp(png, out_public / rel_webp, max_side=384, quality=84)

            gkey, slot, is_shiny, info = resolve_pet(orig_stem)
            tcode = gkey.split("_")[0] if "_" in gkey else ""
            tname = TYPE_CODE_MAP.get(tcode, "")
            g = pet_groups.get(gkey)
            if not g:
                # 检查 3D 模型是否存在于预下载中
                dir_cand = gkey.lower()
                has_3d = (dir_cand in new_pet_3d_skm_dirs) or (dir_cand in new_pet_3d_dirs)
                g = {
                    "key": gkey,
                    "petId": info["petId"],
                    "name": info["name"],
                    "form": info["form"],
                    "types": info["types"] or ([tname] if tname else []),
                    "bookId": info["bookId"],
                    "hasModel3D": has_3d,
                    "isRegional": "Ar_" in gkey,
                    "isBoss": "Bo_" in gkey,
                    "isShinyOnly": False,
                    "normalImg": "",
                    "existingNormalIcon": "",
                    "shinyImg": "",
                }
                pet_groups[gkey] = g
            # 补充已有正常图路径（针对仅新增异色图的旧精灵）
            if not g["existingNormalIcon"] and info.get("existingImg"):
                ex_low = info["existingImg"].lower()
                if ex_low in old_pet_icons_tools:
                    g["existingNormalIcon"] = f"icons/pets256/{old_pet_icons_tools[ex_low]}"
            if is_shiny:
                g["shinyImg"] = rel_webp
            else:
                g["normalImg"] = rel_webp

        pets_out = []
        for g in pet_groups.values():
            if not g["normalImg"] and g["shinyImg"]:
                g["isShinyOnly"] = True
            pets_out.append(g)
        pets_out.sort(key=lambda x: (
            1 if x["isShinyOnly"] else 0,
            1 if x["isBoss"] else 0,
            1 if x["isRegional"] else 0,
            x["petId"] or 999999,
            x["key"],
        ))

        # --- 组装时装海报 ---
        posters_by_id = defaultdict(dict)
        for (kind, pid), u in sorted(new_poster_paths.items()):
            png = exported_png(u)
            if not png:
                continue
            rel_webp = f"posters/{Path(u).stem}.webp"
            w, h = save_webp(png, out_public / rel_webp, max_side=1280, quality=85)
            posters_by_id[pid][kind.lower()] = {"img": rel_webp, "w": w, "h": h}

        posters_out = []
        for pid, d in sorted(posters_by_id.items()):
            if "big" not in d and "activity" not in d:
                continue
            series = pid[:3]
            gender = 1 if pid.endswith("1") else (2 if pid.endswith("2") else 0)
            posters_out.append({
                "id": pid,
                "series": series,
                "gender": gender,
                "name": f"系列 {series} 商城海报（{'男洛克' if gender == 1 else '女洛克' if gender == 2 else '通用'}）",
                "bigImg": d.get("big", {}).get("img", ""),
                "activityImg": d.get("activity", {}).get("img", ""),
            })
        poster_series_set = {p["series"] for p in posters_out}

        # --- 组装时装套装（男女成对 + 挂接单品图）---
        old_suits_conf = load_rows(OLD_BIN / "BinDataCompressed/FASHION_SUITS_CONF.json")
        known_suit_name = {}
        for s in old_suits_conf.values():
            ic = str(s.get("suits_icon", "")).split("/")[-1].split(".")[0].lower()
            if ic:
                known_suit_name[ic] = (s.get("name", ""), s.get("grade_name", ""))

        # 先把全部单品图转 WebP 并按系列分组
        ficons_by_series = defaultdict(list)
        all_ficons = {}
        for st, u in sorted(new_ficon_paths.items()):
            png = exported_png(u)
            if not png:
                continue
            rel_webp = f"fashion_items/{st}.webp"
            save_webp(png, out_public / rel_webp, max_side=160, quality=84)
            # 编号格式: <gender:1><part:2><series:3><color:2>[01]
            m = re.match(r"^([12])(\d{2})(\d{3})(\d{2})", st)
            if m:
                gender, part, ser, col = int(m.group(1)), m.group(2), m.group(3), m.group(4)
                item_obj = {
                    "id": st,
                    "gender": gender,
                    "part": PART_PREFIX_MAP.get(part, f"部位{part}"),
                    "series": ser,
                    "color": col,
                    "img": rel_webp,
                }
                ficons_by_series[ser].append(item_obj)
                all_ficons[st] = item_obj

        # 归组 SuitsPose & Suits
        suit_groups = {}
        for st, u in sorted(new_pose_paths.items()):
            png = exported_png(u)
            if not png:
                continue
            rel_webp = f"suits/{st}.webp"
            save_webp(png, out_public / rel_webp, max_side=680, quality=85)
            # suits1_136_02_pose -> gender=1, series=136, variant=02
            m = re.match(r"^suits([12])_(\d+)(?:_(\d+))?_pose$", st, re.I)
            if not m:
                continue
            gender, ser, var = int(m.group(1)), m.group(2), m.group(3) or ""
            gkey = f"{ser}_{var}" if var else ser
            g = suit_groups.setdefault(gkey, {
                "key": gkey,
                "series": ser,
                "variant": var,
                "name": "",
                "grade": "",
                "hasModel3D": ser in new_avatar_3d_series,
                "hasPoster": ser in poster_series_set,
                "malePose": "",
                "femalePose": "",
                "maleThumb": "",
                "femaleThumb": "",
                "itemCount": 0,
                "items": [],
            })
            if gender == 1:
                g["malePose"] = rel_webp
            else:
                g["femalePose"] = rel_webp
            # 查找已知中文名
            suit_stem = f"suits{gender}_{ser}" + (f"_{var}" if var else "")
            if suit_stem.lower() in known_suit_name:
                nm, gr = known_suit_name[suit_stem.lower()]
                if nm:
                    if g["name"] and nm not in g["name"]:
                        g["name"] = f"{g['name']} / {nm}"
                    else:
                        g["name"] = nm
                if gr and not g["grade"]:
                    g["grade"] = gr

        for st, u in sorted(new_suit_paths.items()):
            png = exported_png(u)
            if not png:
                continue
            rel_webp = f"suits/{st}.webp"
            save_webp(png, out_public / rel_webp, max_side=256, quality=84)
            m = re.match(r"^suits([12])_(\d+)(?:_(\d+))?$", st, re.I)
            if not m:
                continue
            gender, ser, var = int(m.group(1)), m.group(2), m.group(3) or ""
            gkey = f"{ser}_{var}" if var else ser
            if gkey in suit_groups:
                if gender == 1:
                    suit_groups[gkey]["maleThumb"] = rel_webp
                else:
                    suit_groups[gkey]["femaleThumb"] = rel_webp

        used_item_ids = set()
        suits_out = []
        for gkey, g in sorted(suit_groups.items(), key=lambda x: (x[1]["series"], x[1]["variant"])):
            ser, var = g["series"], g["variant"]
            if not g["name"]:
                g["name"] = f"系列 {ser}" + (f" · 配色 {var}" if var else "")
            # 关联该系列对应配色的单品图
            want_col = var if var else "01"
            matched_items = [it for it in ficons_by_series.get(ser, []) if it["color"] == want_col]
            if not matched_items and not var:
                matched_items = ficons_by_series.get(ser, [])
            for it in matched_items:
                used_item_ids.add(it["id"])
            g["items"] = matched_items
            g["itemCount"] = len(matched_items)
            suits_out.append(g)

        extra_items = [it for st, it in sorted(all_ficons.items()) if st not in used_item_ids]

        # --- 技能 / 特性图标 ---
        skills_out = []
        for st, u in sorted(new_skill_paths.items()):
            png = exported_png(u)
            if png:
                rel = f"skills/{st}.webp"
                save_webp(png, out_public / rel, max_side=128, quality=85)
                skills_out.append({"id": st, "img": rel})

        features_out = []
        for st, u in sorted(new_feat_paths.items()):
            png = exported_png(u)
            if png:
                rel = f"features/{st}.webp"
                save_webp(png, out_public / rel, max_side=128, quality=85)
                features_out.append({"id": st, "img": rel})

        # --- 精选活动/Boss 视觉图（过滤掉纯色/过小的装饰片）---
        banners_out = []
        for rel_k, u in sorted(banner_candidates.items()):
            png = exported_png(u)
            if not png:
                continue
            with Image.open(png) as im:
                w, h = im.size
            if max(w, h) < 256:
                continue
            if "heisebeijing" in rel_k.lower() or "bg_black" in rel_k.lower():
                continue
            safe_name = rel_k.replace("/", "_")
            rel_webp = f"banners/{safe_name}.webp"
            nw, nh = save_webp(png, out_public / rel_webp, max_side=960, quality=84)
            cat = "传说首领" if rel_k.startswith("LegendaryBattle/") else ("活动精灵" if "img_Pet_" in rel_k else "活动视觉")
            banners_out.append({"id": safe_name, "category": cat, "label": Path(rel_k).name, "img": rel_webp, "w": nw, "h": nh})

        # --- 结构化版本情报（从已解码 Bin + BinLocalize diff）---
        evolutions_out = []
        pvp_bans_out = []
        encounters_out = []
        pet_forms_text = []
        medals_out = []
        activities_text = []

        if predl_bin and predl_bin.is_dir():
            old_evo = load_rows(OLD_BIN / "BinDataCompressed/PET_EVOLUTION_CONF.json")
            new_evo = load_rows(predl_bin / "BinDataCompressed/PET_EVOLUTION_CONF.json")
            for eid in sorted(set(new_evo) - set(old_evo), key=lambda x: int(x)):
                chain = []
                for c in new_evo[eid].get("evolution_chain", []):
                    chain.append({
                        "petId": c.get("petbase_id"),
                        "name": c.get("pet_name", ""),
                        "stage": c.get("stage", 0),
                        "level": c.get("level"),
                    })
                if chain:
                    evolutions_out.append({"id": int(eid), "chain": chain})

            # PVP 排位新增禁技
            old_ban = load_rows(OLD_BIN / "BinDataCompressed/PVP_RANK_SKILL_BAN_CONF.json")
            new_ban = load_rows(predl_bin / "BinDataCompressed/PVP_RANK_SKILL_BAN_CONF.json")
            old_pb = load_rows(OLD_BIN / "BinDataCompressed/PETBASE_CONF.json")
            old_sk = load_rows(OLD_BIN / "BinDataCompressed/SKILL_CONF.json")
            ban_by_skill = defaultdict(list)
            for k, v in sorted(new_ban.items(), key=lambda x: int(x[0])):
                if k not in old_ban:
                    pid = v.get("pet_base_id")
                    pname = old_pb.get(str(pid), {}).get("name", f"#{pid}")
                    pform = old_pb.get(str(pid), {}).get("form", "")
                    for sid in (v.get("skill_id") or []):
                        ban_by_skill[int(sid)].append({"petId": pid, "name": pname, "form": pform})
                elif old_ban[k] != v:
                    pid = v.get("pet_base_id")
                    pname = old_pb.get(str(pid), {}).get("name", f"#{pid}")
                    pform = old_pb.get(str(pid), {}).get("form", "")
                    old_sids = set(old_ban[k].get("skill_id") or [])
                    for sid in (v.get("skill_id") or []):
                        if sid not in old_sids:
                            ban_by_skill[int(sid)].append({"petId": pid, "name": pname, "form": pform})
            for sid, plist in sorted(ban_by_skill.items()):
                sname = old_sk.get(str(sid), {}).get("name", f"#{sid}")
                pvp_bans_out.append({"skillId": sid, "skillName": sname, "pets": plist})

            # S6 记忆奇遇外壳（MONSTER_CONF 9007..9011）
            old_mon = load_rows(OLD_BIN / "BinDataCompressed/MONSTER_CONF.json")
            new_mon = load_rows(predl_bin / "BinDataCompressed/MONSTER_CONF.json")
            for mid in sorted(set(new_mon) - set(old_mon), key=lambda x: int(x)):
                im = int(mid)
                if 9006 <= im <= 9099:
                    encounters_out.append({"id": im, "name": new_mon[mid].get("name", "")})

            # 新形态/新宠本地化简介
            pet_forms_text = parse_pet_forms_from_loc(predl_bin)

            # S6 奖牌
            old_med = load_loc(OLD_BIN / "BinLocalize/dev_CN/MEDAL_CONF.json")
            new_med = load_loc(predl_bin / "BinLocalize/dev_CN/MEDAL_CONF.json")
            med_adds = [v.strip() for k, v in sorted(new_med.items(), key=lambda x: int(x[0]) if x[0].isdigit() else 0) if k not in old_med and v.strip()]
            medals_out = med_adds

            # 新增活动文案亮点（取标题型短句）
            old_act_loc = load_loc(OLD_BIN / "BinLocalize/dev_CN/ACTIVITY_CONF.json")
            new_act_loc = load_loc(predl_bin / "BinLocalize/dev_CN/ACTIVITY_CONF.json")
            act_adds = [(int(k), v.strip()) for k, v in new_act_loc.items() if k not in old_act_loc and k.isdigit() and v.strip()]
            act_adds.sort()
            seen_titles = set()
            for idx, (k, txt) in enumerate(act_adds):
                if 2 <= len(txt) <= 22 and "\n" not in txt and not txt.startswith(("【下架", "测试", "<")) and txt not in seen_titles:
                    # 下条若是更长说明，拼成卡片
                    desc = ""
                    if idx + 1 < len(act_adds) and act_adds[idx + 1][0] == k + 1 and len(act_adds[idx + 1][1]) > len(txt):
                        desc = re.sub(r"<[^>]+>", "", act_adds[idx + 1][1])[:120]
                    if desc:
                        seen_titles.add(txt)
                        activities_text.append({"title": txt, "desc": desc})

        # 计算产出总大小
        total_bytes = sum(p.stat().st_size for p in out_public.rglob("*") if p.is_file())

        payload = {
            "version": args.version,
            "resVersion": args.res_version,
            "releaseDate": args.release_date,
            "generatedAt": date.today().isoformat(),
            "summary": {
                "newPetArt": len(new_pet_stems),
                "newPetCards": len(pets_out),
                "newPetModels3D": len(new_pet_3d_dirs),
                "newPetModels3DWithMesh": len(new_pet_3d_skm_dirs),
                "newSuits": len(new_pose_paths),
                "newSuitGroups": len(suits_out),
                "newFashionPosters": len(posters_out),
                "newFashionModels3D": len(new_avatar_3d_folders),
                "newFashionItems": len(all_ficons),
                "newSkillIcons": len(skills_out),
                "newFeatureIcons": len(features_out),
                "newBanners": len(banners_out),
                "newEvolutions": len(evolutions_out),
                "newPvpBans": sum(len(b["pets"]) for b in pvp_bans_out),
                "assetSizeMB": round(total_bytes / 1024 / 1024, 2),
            },
            "pets": pets_out,
            "evolutions": evolutions_out,
            "petFormsText": pet_forms_text,
            "fashion": {
                "posters": posters_out,
                "suits": suits_out,
                "extraItems": extra_items,
                "models3DSeries": sorted(new_avatar_3d_series),
            },
            "icons": {
                "skills": skills_out,
                "features": features_out,
            },
            "banners": banners_out,
            "intel": {
                "encounters": encounters_out,
                "pvpBans": pvp_bans_out,
                "eggs": [
                    {"id": 9, "name": "祈愿 / 同行蛋", "note": "precious_egg_type = 9（Blessing / Peer）"},
                    {"id": 10, "name": "黑白炫彩蛋", "note": "precious_egg_type = 10（MI_UI_RandomEgg_Glassy_HB）"},
                    {"id": 11, "name": "异色祈愿蛋", "note": "precious_egg_type = 11（BlessingDifferentColors）"},
                ],
                "medals": medals_out,
                "activities": activities_text[:20],
            },
        }

        out_json = TOOLS / "src/assets/data/preview.json"
        out_json.write_text(json.dumps(payload, ensure_ascii=False, indent=2), encoding="utf-8")
        print(f"[5/5] 生成完成: {out_json}")
        print(f"  图片总大小: {payload['summary']['assetSizeMB']} MB ({out_public})")
        print("  汇总:", json.dumps(payload["summary"], ensure_ascii=False))
    finally:
        shutil.rmtree(raw_dir, ignore_errors=True)


if __name__ == "__main__":
    main()

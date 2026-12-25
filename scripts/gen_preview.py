r"""从游戏预下载 PAK 生成恶魔叮工具箱（E:\RocoTools）独立「预下载前瞻」专区数据与素材（2D WebP + 3D GLB/WebP）。

完全独立于正式数据表：
  - 清单输出：E:\RocoTools\src\assets\data\preview.json
  - 素材目录：E:\RocoTools\public\preview\{pets,suits,posters,fashion_items,skills,features,banners,pet3d,fashion3d}\
  - 不修改 pets.json / fashion.json / wardrobe.json / petmodels.json 等任何正式数据。

用法:
  E:\emoding\.venv\Scripts\python.exe E:\emoding\scripts\gen_preview.py --paks <paks_dir> [--bin-out <decoded_bin_dir>] [--no-3d]
"""
import argparse
import json
import os
import re
import shutil
import struct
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

CODE2TYPE = {
    "Cup": "上衣", "Ps": "下装", "Se": "鞋子", "So": "袜子", "Bg": "背包",
    "Ge": "手饰", "Ht": "帽子", "Hi": "头饰", "Hr": "发型", "Hg": "头套",
    "Hp": "头套", "Ms": "口罩", "Fi": "面饰", "Wh": "玩偶服",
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


def save_webp(src_png: Path, dst_webp: Path, max_side: int | None = None, quality: int = 84, preserve_alpha_rgb: bool = False) -> tuple[int, int]:
    """PNG -> WebP；3D 贴图（preserve_alpha_rgb=True）逐通道缩放避免 Pillow 11+ 预乘 alpha 抹黑透明区。"""
    dst_webp.parent.mkdir(parents=True, exist_ok=True)
    with Image.open(src_png) as im:
        im = im.convert("RGBA")
        w, h = im.size
        if max_side and max(w, h) > max_side:
            scale = max_side / max(w, h)
            nw, nh = max(1, int(round(w * scale))), max(1, int(round(h * scale)))
            if preserve_alpha_rgb:
                chans = [c.resize((nw, nh), Image.Resampling.LANCZOS) for c in im.split()]
                im = Image.merge("RGBA", chans)
            else:
                im = im.resize((nw, nh), Image.Resampling.LANCZOS)
            w, h = nw, nh
        im.save(dst_webp, "WEBP", quality=quality, method=4)
        return w, h


def glb_json(path: Path) -> dict:
    data = path.read_bytes()
    off = 12
    while off + 8 <= len(data):
        ln, ty = struct.unpack_from("<I4s", data, off)
        if ty == b"JSON":
            return json.loads(data[off + 8:off + 8 + ln])
        off += 8 + ln
    return {}


def glb_materials(path: Path) -> list[str]:
    return [m.get("name") for m in glb_json(path).get("materials", []) if m.get("name")]


def glb_bounds(path: Path):
    js = glb_json(path)
    accs = js.get("accessors", [])
    lo = [9e9, 9e9, 9e9]
    hi = [-9e9, -9e9, -9e9]
    for mesh in js.get("meshes", []):
        for prim in mesh.get("primitives", []):
            i = prim.get("attributes", {}).get("POSITION")
            acc = accs[i] if isinstance(i, int) and i < len(accs) else None
            if acc and "min" in acc and "max" in acc:
                lo = [min(lo[k], acc["min"][k]) for k in range(3)]
                hi = [max(hi[k], acc["max"][k]) for k in range(3)]
    if hi[1] <= lo[1]:
        return None, None
    return [round(lo[1], 3), round(hi[1], 3)], [round(v, 3) for v in lo + hi]


def mat_diffuse(jf: Path) -> str:
    """兼容两种材质 JSON 格式：
    1) NrcUnpack --mesh 伴随导出的 {Textures: {BaseTex: ...}}
    2) NrcUnpack 普通导出 uasset 的 [{Type: MaterialInstanceConstant, Properties: {TextureParameterValues: [...]}}]
    """
    try:
        d = json.loads(jf.read_text(encoding="utf-8", errors="replace"))
    except Exception:
        return ""
    if isinstance(d, dict):
        texs = d.get("Textures") or {}
        for key in ("BaseTex", "PM_Diffuse"):
            v = texs.get(key)
            if isinstance(v, str) and v:
                return v.split("/")[-1].split(".")[0]
        for v in texs.values():
            if isinstance(v, str):
                nm = v.split("/")[-1].split(".")[0]
                if nm.endswith("_D"):
                    return nm
    if isinstance(d, list):
        for o in d:
            if (o or {}).get("Type") != "MaterialInstanceConstant":
                continue
            props = o.get("Properties") or {}
            for tp in props.get("TextureParameterValues") or []:
                pname = (tp.get("ParameterInfo") or {}).get("Name", "")
                if pname in ("BaseTex", "PM_Diffuse", "BaseColorTex"):
                    obj_name = (tp.get("ParameterValue") or {}).get("ObjectName") or ""
                    q = re.search(r"'([^']+)'", obj_name)
                    nm = (q.group(1) if q else obj_name).split("/")[-1].split(".")[0]
                    if nm:
                        return nm
    return ""


def is_body_fx(jf: Path) -> bool:
    try:
        d = json.loads(jf.read_text(encoding="utf-8", errors="replace"))
    except Exception:
        return False
    if not isinstance(d, dict):
        return False
    if ((d.get("Parameters") or {}).get("BlendMode")) != 2:
        return False
    base = ((d.get("Textures") or {}).get("BaseTex")) or ""
    if not isinstance(base, str) or "ArtRes/AnimSequence/Pets/" not in base:
        return False
    return not os.path.basename(base).startswith("TestRes")


def build_pet_resolver():
    """构建从立绘/模型名到中文名/ID/形态的映射器（目标 100% 命中）。"""
    pets_list = json.loads((TOOLS / "src/assets/data/pets.json").read_text(encoding="utf-8"))
    old_pb = load_rows(OLD_BIN / "BinDataCompressed/PETBASE_CONF.json")
    old_mc = load_rows(OLD_BIN / "BinDataCompressed/MODEL_CONF.json")

    by_exact = {}
    by_dir = {}
    by_base = {}
    by_family = defaultdict(list)

    def reg_info(pid, name, form, types=None, book_id=0, res_stem=""):
        return {
            "petId": int(pid),
            "name": name,
            "form": form or "",
            "types": types or [],
            "bookId": int(book_id or 0),
            "existingImg": res_stem,
        }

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

    extra_base_map = {
        "poi_xiaohongshi3": ("红膏女爵", 3648),
        "wus_qiangweijian1": ("蔷薇茧", 3688),
        "men_tangwanyimiao2": ("蜜糖砂翁", 3860),
    }

    def resolve_dir(dir_name: str):
        """解析模型目录名如 Com_HHJu1_001 -> info_dict"""
        m = re.match(r"^(.+)_(001|002|101|102)$", dir_name)
        base_orig = m.group(1) if m else dir_name
        slot = m.group(2) if m else "001"
        _, _, _, info = resolve(f"img_{base_orig}_{slot}_Res")
        return info

    def resolve(stem: str):
        m = re.match(r"^img_(.+)_(001|002|101|102)_Res$", stem, re.I)
        if not m:
            return stem, "001", False, {"petId": 0, "name": stem, "form": "", "types": [], "bookId": 0, "existingImg": ""}
        base_orig = m.group(1)
        slot = m.group(2)
        is_shiny = slot in ("101", "102")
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

        tag_form = ""
        if low_base.endswith("ar"):
            tag_form = "地区形态"
            if not info:
                stripped = low_base[:-2]
                info = by_base.get(stripped)
                if not info:
                    fm = re.match(r"^([a-z]+_[a-z]+)(\d+)$", stripped)
                    if fm and fm.group(1) in by_family:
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

    return resolve, resolve_dir


def parse_pet_forms_from_loc(predl_bin: Path):
    old_l = load_loc(OLD_BIN / "BinLocalize/dev_CN/PETBASE_CONF.json")
    new_l = load_loc(predl_bin / "BinLocalize/dev_CN/PETBASE_CONF.json")
    added = [(int(k), v.strip()) for k, v in new_l.items() if k not in old_l and k.isdigit() and v.strip()]
    added.sort(key=lambda x: x[0])

    skip_words = ("测试", "技能鸭吉吉", "模板", "占位", "专用", "玩法用", "变形用", "NPC", "剧情")
    items = []
    i = 0
    while i < len(added):
        k, s = added[i]
        if len(s) > 20 or any(w in s for w in skip_words):
            i += 1
            continue
        name, form, desc = s, "", ""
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
    seen, uniq = set(), []
    for it in items:
        key = (it["name"], it["form"])
        if key not in seen:
            seen.add(key)
            uniq.append(it)
    return uniq


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--paks", required=True, help="预下载 PAK 所在目录")
    ap.add_argument("--bin-out", default="", help="已解包并解码的预下载 Bin 目录")
    ap.add_argument("--version", default="1.120（S6 共绘祈愿）", help="版本展示标题")
    ap.add_argument("--res-version", default="1.120.1.229", help="资源版本号")
    ap.add_argument("--release-date", default="2026-12-31", help="预计上线日期")
    ap.add_argument("--no-3d", action="store_true", help="跳过 3D 精灵与时装网格导出")
    args = ap.parse_args()

    paks_dir = Path(args.paks)
    if not paks_dir.is_dir():
        sys.exit(f"PAK 目录不存在: {paks_dir}")
    predl_bin = Path(args.bin_out) if args.bin_out else None
    with_3d = not args.no_3d

    print(f"[1/6] 扫描预下载 PAK 全量索引: {paks_dir}")
    listing = run_unpack(paks_dir, ["--no-exclude", "--list"])
    predl_paths = [
        l.strip() for l in listing.splitlines()
        if l.strip() and not l.startswith("挂载 ") and not l.startswith("共 ")
    ]
    print(f"  共 {len(predl_paths)} 个资产路径")

    wardrobe_idx = TOOLS / "public/wardrobe/.index.txt"
    old_artres = set()
    if wardrobe_idx.exists():
        for l in wardrobe_idx.read_text(encoding="utf-8", errors="replace").splitlines():
            p = l.split("\t")[0].strip()
            if p:
                old_artres.add(p.lower())

    old_pet256 = existing_stems(TOOLS / "public/icons/pets256") | existing_stems(OLD_PARSED / "NRC/Content/NewRoco/Modules/System/Common/Icon/Pet256")
    old_pet_icons_tools = {p.stem.lower(): p.name for p in (TOOLS / "public/icons/pets256").glob("*") if p.is_file()}
    old_suits = existing_stems(OLD_PARSED / "NRC/Content/NewRoco/Modules/System/Appearance/Raw/Suits")
    old_poses = existing_stems(OLD_PARSED / "NRC/Content/NewRoco/Modules/System/Appearance/Raw/SuitsPose")
    old_appear_icon = existing_stems(OLD_PARSED / "NRC/Content/NewRoco/Modules/System/Appearance/Raw/Icon")
    old_posters = existing_stems(TOOLS / "public/fashion_posters") | existing_stems(OLD_PARSED / "NRC/Content/NewRoco/Modules/System/Appearance/Raw/CostumeBg/Big")
    old_skillicon = existing_stems(TOOLS / "public/icons/skills") | existing_stems(OLD_PARSED / "NRC/Content/NewRoco/Modules/System/BattleUI/Raw/Atlas/SkillIcon")
    old_featicon = existing_stems(TOOLS / "public/icons/features") | existing_stems(OLD_PARSED / "NRC/Content/NewRoco/Modules/System/BattleUI/Raw/Atlas/FeatureIcon")

    old_pet_3d_dirs = set()
    old_avatar_dirs = set()
    for p in old_artres:
        m = re.match(r"nrc/content/artres/animsequence/pets/([^/]+)/", p)
        if m:
            old_pet_3d_dirs.add(m.group(1))
        m2 = re.match(r"nrc/content/artres/animsequence/human/pc/(pc[12])/avatar/([^/]+)/([^/]+)/", p)
        if m2:
            old_avatar_dirs.add((m2.group(1), m2.group(2), m2.group(3)))

    # 收集所有全新 3D 精灵 SKM_*_Skin.uasset + 同目录 _101 异色材质/贴图
    new_pet_3d_dirs = set()
    new_pet_skm_paths = {}  # dir_orig -> skm uasset path
    pet_extra_tex_paths = []
    for p in predl_paths:
        m = re.match(r"NRC/Content/ArtRes/AnimSequence/Pets/([^/]+)/(.+)", p, re.I)
        if not m:
            continue
        d_orig, sub = m.group(1), m.group(2)
        if d_orig.lower() in old_pet_3d_dirs:
            continue
        new_pet_3d_dirs.add(d_orig.lower())
        if re.match(r"^SKM_[^/]+_Skin\.uasset$", sub, re.I):
            new_pet_skm_paths[d_orig] = p
        elif with_3d and (
            re.match(r"^Mat/MI_.*_10[12]_.*\.uasset$", sub, re.I)
            or re.match(r"^Tex/T_.*_10[12]_.*_D\.uasset$", sub, re.I)
        ):
            pet_extra_tex_paths.append(p)

    # 收集所有全新 3D 衣柜单品夹（仅挑主网格 SKM_/SM_，排除 cut LOD 副本）
    new_avatar_folders = {}  # (PC1|PC2, code, fid) -> {mesh_path, mesh_name, extra_paths}
    new_avatar_3d_series = set()
    for p in predl_paths:
        m = re.match(r"NRC/Content/ArtRes/AnimSequence/Human/PC/(PC[12])/Avatar/([^/]+)/([^/]+)/(.+)\.uasset$", p, re.I)
        if not m:
            continue
        pc, code, fid, sub = m.group(1).upper(), m.group(2), m.group(3), m.group(4)
        if code not in CODE2TYPE:
            continue
        if (pc.lower(), code.lower(), fid.lower()) in old_avatar_dirs:
            continue
        key = (pc, code, fid)
        rec = new_avatar_folders.setdefault(key, {"mesh": None, "mesh_name": "", "hat_mesh": None, "hat_mesh_name": "", "mats": [], "texs": []})
        if "/" not in sub:
            if code == "Hr" and sub.lower() == f"skm_{pc}_hr_ht_{fid}".lower():
                rec["hat_mesh"] = p
                rec["hat_mesh_name"] = sub
            # 优先精确匹配 SKM_PC1_Cup_10713301 / SM_PC1_Hi_12113401（跳过 DT_* 与 _01/_02 切分变体）
            elif re.match(r"^(SKM|SM)_", sub):
                is_exact = sub.lower() in (f"skm_{pc}_{code}_{fid}".lower(), f"sm_{pc}_{code}_{fid}".lower())
                if is_exact or rec["mesh"] is None:
                    if rec["mesh"] is None or is_exact or (sub.startswith("SKM_") and rec["mesh_name"].startswith("SM_")):
                        rec["mesh"] = p
                        rec["mesh_name"] = sub
        elif sub.startswith("Mat/MI_") and not sub.endswith("_Outline") and "/Glassy/" not in sub and not sub.endswith("_Glassy"):
            rec["mats"].append(p)
        elif sub.startswith("Tex/T_") and sub.endswith("_D"):
            rec["texs"].append(p)

    new_avatar_folders = {k: v for k, v in new_avatar_folders.items() if v["mesh"]}
    for (pc, code, fid) in new_avatar_folders:
        if len(fid) >= 6:
            new_avatar_3d_series.add(fid[3:6])

    print(f"[2/6] 筛选新增资产（3D 精灵 SKM {len(new_pet_skm_paths)} 个，3D 衣柜网格 {len(new_avatar_folders)} 件，系列 {sorted(new_avatar_3d_series)}）")

    # --- 2D 导出清单 ---
    export_2d = []
    pet1024_map, pet256_map = {}, {}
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
        export_2d.append(u)

    new_pose_paths, new_suit_paths, new_ficon_paths, new_poster_paths = {}, {}, {}, {}
    new_skill_paths, new_feat_paths = {}, {}
    for p in predl_paths:
        if not p.endswith(".uasset"):
            continue
        st, stl = Path(p).stem, Path(p).stem.lower()
        if p.startswith("NRC/Content/NewRoco/Modules/System/Appearance/Raw/SuitsPose/") and stl not in old_poses:
            new_pose_paths[st] = p
            export_2d.append(p)
        elif p.startswith("NRC/Content/NewRoco/Modules/System/Appearance/Raw/Suits/") and stl not in old_suits:
            new_suit_paths[st] = p
            export_2d.append(p)
        elif p.startswith("NRC/Content/NewRoco/Modules/System/Appearance/Raw/Icon/") and stl not in old_appear_icon:
            new_ficon_paths[st] = p
            export_2d.append(p)
        elif p.startswith("NRC/Content/NewRoco/Modules/System/Appearance/Raw/CostumeBg/"):
            m = re.search(r"/(Big|Activity|ActivityTitle)/img_FashionMall_(?:big|activity|ActivityTitle)_(\d+)\.uasset$", p, re.I)
            if m:
                kind, pid = m.group(1), m.group(2)
                if pid not in old_posters and f"img_fashionmall_big_{pid}" not in old_posters:
                    new_poster_paths[(kind, pid)] = p
                    export_2d.append(p)
        elif p.startswith("NRC/Content/NewRoco/Modules/System/BattleUI/Raw/Atlas/SkillIcon/") and stl not in old_skillicon:
            new_skill_paths[st] = p
            export_2d.append(p)
        elif p.startswith("NRC/Content/NewRoco/Modules/System/BattleUI/Raw/Atlas/FeatureIcon/") and stl not in old_featicon:
            new_feat_paths[st] = p
            export_2d.append(p)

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
                export_2d.append(p)

    # 3D 衣柜全配色材质 JSON 与 _D 贴图（供多配色 136/173/047 切换）以及精灵异色贴图
    if with_3d:
        for rec in new_avatar_folders.values():
            export_2d.extend(rec["mats"])
            export_2d.extend(rec["texs"])
        export_2d.extend(pet_extra_tex_paths)

    raw_dir = Path(tempfile.mkdtemp(prefix="emoding_preview_raw_"))
    raw_3d_pet = raw_dir / "pet3d_raw"
    raw_3d_fash = raw_dir / "fash3d_raw"
    out_public = TOOLS / "public/preview"
    if out_public.exists():
        shutil.rmtree(out_public)
    out_public.mkdir(parents=True, exist_ok=True)

    try:
        # Step 3: 批量导出 2D 源图与衣柜多配色材质/贴图
        print(f"[3/6] 批量导出 2D 源图与材质贴图 ({len(set(export_2d))} 项)...")
        with tempfile.NamedTemporaryFile("w", suffix=".txt", delete=False, encoding="utf-8") as f:
            f.write("\n".join(dict.fromkeys(export_2d)))
            pf = f.name
        try:
            out_log = run_unpack(paks_dir, ["--out", str(raw_dir), "--paths-from", pf, "--force"])
            for line in out_log.strip().splitlines()[-3:]:
                print(" ", line)
        finally:
            os.remove(pf)

        # Step 4: 批量导出 3D 精灵与 3D 时装网格 (.glb + 材质 JSON + 贴图 PNG)
        pet3d_models = {}       # dir_lower -> {dir, glb, mats, bodyfx?, shinyMats?}
        fashion3d_pieces = defaultdict(lambda: {"PC1": [], "PC2": []})  # series -> PC1/PC2 -> pieces
        if with_3d:
            # 4a. 导出 84 个新精灵 3D 模型
            pet_mesh_list = list(new_pet_skm_paths.values())
            print(f"[4/6] 导出 3D 精灵模型 ({len(pet_mesh_list)} 个)...")
            raw_3d_pet.mkdir(parents=True, exist_ok=True)
            with tempfile.NamedTemporaryFile("w", suffix=".txt", delete=False, encoding="utf-8") as f:
                f.write("\n".join(pet_mesh_list))
                pf = f.name
            try:
                out_log = run_unpack(paks_dir, ["--out", str(raw_3d_pet), "--mesh", "SKM_", "--paths-from", pf])
                for line in out_log.strip().splitlines()[-3:]:
                    print(" ", line)
            finally:
                os.remove(pf)

            # 索引 pet3d_raw + raw_dir 中的全部 PNG 与材质 JSON
            pet_pngs = {}
            pet_mats_all = {}
            for search_root in (raw_3d_pet, raw_dir):
                for p in search_root.rglob("*.png"):
                    pet_pngs.setdefault(p.stem.upper(), p)
                for p in search_root.rglob("MI_*.json"):
                    pet_mats_all.setdefault(p.stem.upper(), p)

            # 摊平 glb 到 public/preview/pet3d/mesh/，转换贴图到 public/preview/pet3d/tex/
            pet3d_mesh_dir = out_public / "pet3d/mesh"
            pet3d_tex_dir = out_public / "pet3d/tex"
            pet3d_mesh_dir.mkdir(parents=True, exist_ok=True)
            pet3d_tex_dir.mkdir(parents=True, exist_ok=True)

            exported_pet_glbs = {p.stem.upper(): p for p in raw_3d_pet.rglob("*.glb")}
            pet_tex_converted = set()
            for d_orig, skm_uasset in sorted(new_pet_skm_paths.items()):
                skm_stem = Path(skm_uasset).stem
                src_glb = exported_pet_glbs.get(skm_stem.upper())
                if not src_glb:
                    continue
                dst_glb = pet3d_mesh_dir / f"{skm_stem}.glb"
                shutil.copy2(src_glb, dst_glb)

                mats_map = {}
                shiny_mats = {}
                body_fx = []
                mat_dir_local = raw_3d_pet / f"NRC/Content/ArtRes/AnimSequence/Pets/{d_orig}/Mat"
                for mname in glb_materials(dst_glb):
                    jf = mat_dir_local / f"{mname}.json"
                    if not jf.exists():
                        jf = pet_mats_all.get(mname.upper())
                    if jf and jf.exists():
                        tname = mat_diffuse(jf)
                        if tname and tname.upper() in pet_pngs:
                            if tname.upper() not in pet_tex_converted:
                                save_webp(pet_pngs[tname.upper()], pet3d_tex_dir / f"{tname}.webp", max_side=512, quality=82, preserve_alpha_rgb=True)
                                pet_tex_converted.add(tname.upper())
                            mats_map[mname] = f"pet3d/tex/{tname}.webp"
                        if re.search(r"_fx$", mname, re.I) and is_body_fx(jf):
                            body_fx.append(mname)
                    # 尝试匹配同目录 _101 异色贴图（将 _001_ 换成 _101_）
                    alt_m = re.sub(r"_001_", "_101_", mname)
                    if alt_m != mname:
                        sjf = pet_mats_all.get(alt_m.upper())
                        stname = mat_diffuse(sjf) if (sjf and sjf.exists()) else ""
                        if not stname:
                            # 直接查 T_<alt>_D
                            cand_t = re.sub(r"^MI_", "T_", alt_m) + "_D"
                            if cand_t.upper() in pet_pngs:
                                stname = pet_pngs[cand_t.upper()].stem
                        if stname and stname.upper() in pet_pngs:
                            if stname.upper() not in pet_tex_converted:
                                save_webp(pet_pngs[stname.upper()], pet3d_tex_dir / f"{stname}.webp", max_side=512, quality=82, preserve_alpha_rgb=True)
                                pet_tex_converted.add(stname.upper())
                            shiny_mats[mname] = f"pet3d/tex/{stname}.webp"

                entry3d = {
                    "dir": d_orig,
                    "glb": f"pet3d/mesh/{skm_stem}.glb",
                    "mats": mats_map,
                }
                if body_fx:
                    entry3d["bodyfx"] = body_fx
                if shiny_mats:
                    entry3d["shinyMats"] = shiny_mats
                pet3d_models[d_orig.lower()] = entry3d
            print(f"  3D 精灵成功导出: {len(pet3d_models)} 个模型, {len(pet_tex_converted)} 张 WebP 贴图")

            # 4b. 导出 74 个新时装 3D 网格（含发型戴帽变体 Hr_Ht）
            fash_mesh_list = [v["mesh"] for v in new_avatar_folders.values()] + [
                v["hat_mesh"] for v in new_avatar_folders.values() if v.get("hat_mesh")
            ]
            print(f"[4b/6] 导出 3D 时装模型 ({len(fash_mesh_list)} 件)...")
            raw_3d_fash.mkdir(parents=True, exist_ok=True)
            with tempfile.NamedTemporaryFile("w", suffix=".txt", delete=False, encoding="utf-8") as f:
                f.write("\n".join(fash_mesh_list))
                pf = f.name
            try:
                out_log = run_unpack(paks_dir, ["--out", str(raw_3d_fash), "--mesh", "SKM_", "--paths-from", pf])
                for line in out_log.strip().splitlines()[-3:]:
                    print(" ", line)
            finally:
                os.remove(pf)

            fash_pngs = {}
            fash_mats_all = {}
            for search_root in (raw_3d_fash, raw_dir):
                for p in search_root.rglob("*.png"):
                    fash_pngs.setdefault(p.stem.upper(), p)
                for p in search_root.rglob("MI_*.json"):
                    fash_mats_all.setdefault(p.stem.upper(), p)

            fash3d_mesh_dir = out_public / "fashion3d/mesh"
            fash3d_tex_dir = out_public / "fashion3d/tex"
            fash3d_mesh_dir.mkdir(parents=True, exist_ok=True)
            fash3d_tex_dir.mkdir(parents=True, exist_ok=True)

            exported_fash_glbs = {p.stem.upper(): p for p in raw_3d_fash.rglob("*.glb")}
            fash_tex_converted = set()
            fash_ok = 0
            for (pc, code, fid), rec in sorted(new_avatar_folders.items()):
                mstem = rec["mesh_name"]
                src_glb = exported_fash_glbs.get(mstem.upper())
                if not src_glb:
                    continue
                dst_glb = fash3d_mesh_dir / f"{mstem}.glb"
                shutil.copy2(src_glb, dst_glb)
                y_range, bb = glb_bounds(dst_glb)

                # 1) 收集该件所有配色 _D 贴图
                piece_tex = []
                for tp in rec["texs"]:
                    tstem = Path(tp).stem
                    spng = fash_pngs.get(tstem.upper())
                    if spng:
                        if tstem.upper() not in fash_tex_converted:
                            save_webp(spng, fash3d_tex_dir / f"{tstem}.webp", max_side=512, quality=82, preserve_alpha_rgb=True)
                            fash_tex_converted.add(tstem.upper())
                        piece_tex.append(f"fashion3d/tex/{tstem}.webp")

                # 2) 解析该夹所有 MI_*.json 的 BaseTex 映射（含原色 + _02.._05 变体）
                piece_mats = {}
                cand_mat_names = set(glb_materials(dst_glb)) | {Path(mp).stem for mp in rec["mats"]}
                for mname in sorted(cand_mat_names):
                    if not mname or mname.endswith("_Outline") or re.match(r"^MI_PC\d?_By_", mname):
                        continue
                    jf = raw_dir / f"NRC/Content/ArtRes/AnimSequence/Human/PC/{pc}/Avatar/{code}/{fid}/Mat/{mname}.json"
                    if not jf.exists():
                        jf = fash_mats_all.get(mname.upper())
                    tname = mat_diffuse(jf) if (jf and jf.exists()) else ""
                    if tname and tname.upper() in fash_pngs:
                        if tname.upper() not in fash_tex_converted:
                            save_webp(fash_pngs[tname.upper()], fash3d_tex_dir / f"{tname}.webp", max_side=512, quality=82, preserve_alpha_rgb=True)
                            fash_tex_converted.add(tname.upper())
                        piece_mats[mname] = f"fashion3d/tex/{tname}.webp"
                        if f"fashion3d/tex/{tname}.webp" not in piece_tex:
                            piece_tex.append(f"fashion3d/tex/{tname}.webp")

                # 判定连衣（y 下限 < 0.5 或 10 位编号以 01 结尾的 Cup）
                is_dress = (code == "Cup" and ((y_range and y_range[0] < 0.5) or len(fid) == 10))
                ser = fid[3:6] if len(fid) >= 6 else fid
                piece_obj = {
                    "id": fid,
                    "gender": pc,
                    "code": code,
                    "type": "连衣" if is_dress else CODE2TYPE.get(code, code),
                    "glb": f"fashion3d/mesh/{mstem}.glb",
                    "mats": piece_mats,
                    "tex": sorted(set(piece_tex)),
                    "y": y_range,
                    "bb": bb,
                }
                if rec.get("hat_mesh_name"):
                    hat_src = exported_fash_glbs.get(rec["hat_mesh_name"].upper())
                    if hat_src:
                        shutil.copy2(hat_src, fash3d_mesh_dir / f"{rec['hat_mesh_name']}.glb")
                        piece_obj["hatGlb"] = f"fashion3d/mesh/{rec['hat_mesh_name']}.glb"
                fashion3d_pieces[ser][pc].append(piece_obj)
                fash_ok += 1
            print(f"  3D 时装成功导出: {fash_ok} 件网格, {len(fash_tex_converted)} 张 WebP 贴图")

        print("[5/6] 转码 2D WebP 并组装结构化清单...")

        def exported_png(uasset_path: str) -> Path | None:
            p = raw_dir / Path(uasset_path).with_suffix(".png")
            return p if p.exists() else None

        # --- 组装精灵列表（本体 + 异色成对归组 + 挂接 3D 模型）---
        resolve_pet, resolve_dir = build_pet_resolver()
        pet_groups = {}
        matched_3d_dirs = set()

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
                m3d = pet3d_models.get(gkey.lower())
                if m3d:
                    matched_3d_dirs.add(gkey.lower())
                g = {
                    "key": gkey,
                    "petId": info["petId"],
                    "name": info["name"],
                    "form": info["form"],
                    "types": info["types"] or ([tname] if tname else []),
                    "bookId": info["bookId"],
                    "hasModel3D": bool(m3d),
                    "model3d": m3d,
                    "isRegional": "Ar_" in gkey,
                    "isBoss": "Bo_" in gkey,
                    "isShinyOnly": False,
                    "normalImg": "",
                    "existingNormalIcon": "",
                    "shinyImg": "",
                }
                pet_groups[gkey] = g
            if not g["existingNormalIcon"] and info.get("existingImg"):
                ex_low = info["existingImg"].lower()
                if ex_low in old_pet_icons_tools:
                    g["existingNormalIcon"] = f"icons/pets256/{old_pet_icons_tools[ex_low]}"
            if is_shiny:
                g["shinyImg"] = rel_webp
            else:
                g["normalImg"] = rel_webp

        # 补充仅在预下载里新增 3D 网格但未新增 Pet256 的精灵（如钻地小子/金棘伞/破梦等）
        for d_low, m3d in sorted(pet3d_models.items()):
            if d_low in matched_3d_dirs:
                continue
            d_orig = m3d["dir"]
            info = resolve_dir(d_orig)
            tcode = d_orig.split("_")[0] if "_" in d_orig else ""
            tname = TYPE_CODE_MAP.get(tcode, "")
            ex_icon = ""
            if info.get("existingImg"):
                ex_low = info["existingImg"].lower()
                if ex_low in old_pet_icons_tools:
                    ex_icon = f"icons/pets256/{old_pet_icons_tools[ex_low]}"
            pet_groups[d_orig] = {
                "key": d_orig,
                "petId": info["petId"],
                "name": info["name"],
                "form": info["form"],
                "types": info["types"] or ([tname] if tname else []),
                "bookId": info["bookId"],
                "hasModel3D": True,
                "model3d": m3d,
                "isRegional": "Ar_" in d_orig,
                "isBoss": "Bo_" in d_orig,
                "isShinyOnly": False,
                "is3DOnly": True,
                "normalImg": "",
                "existingNormalIcon": ex_icon,
                "shinyImg": "",
            }

        pets_out = []
        for g in pet_groups.values():
            if not g["normalImg"] and g["shinyImg"]:
                g["isShinyOnly"] = True
            pets_out.append(g)
        pets_out.sort(key=lambda x: (
            1 if x.get("is3DOnly") else 0,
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
                "name": f"洛洛音乐事务所 · 系列 {series} 联动海报（{'男洛克' if gender == 1 else '女洛克' if gender == 2 else '通用'}）",
                "bigImg": d.get("big", {}).get("img", ""),
                "activityImg": d.get("activity", {}).get("img", ""),
            })
        poster_series_set = {p["series"] for p in posters_out}

        # --- 组装时装套装（男女成对 + 单品图标 + 3D 试穿数据）---
        old_suits_conf = load_rows(OLD_BIN / "BinDataCompressed/FASHION_SUITS_CONF.json")
        known_suit_name = {}
        for s in old_suits_conf.values():
            ic = str(s.get("suits_icon", "")).split("/")[-1].split(".")[0].lower()
            if ic:
                known_suit_name[ic] = (s.get("name", ""), s.get("grade_name", ""))

        ficons_by_series = defaultdict(list)
        all_ficons = {}
        for st, u in sorted(new_ficon_paths.items()):
            png = exported_png(u)
            if not png:
                continue
            rel_webp = f"fashion_items/{st}.webp"
            save_webp(png, out_public / rel_webp, max_side=160, quality=84)
            m = re.match(r"^([12])(\d{2})(\d{3})(\d{2})", st)
            if m:
                gender, part, ser, col = int(m.group(1)), m.group(2), m.group(3), m.group(4)
                item_obj = {
                    "id": st, "gender": gender,
                    "part": PART_PREFIX_MAP.get(part, f"部位{part}"),
                    "series": ser, "color": col, "img": rel_webp,
                }
                ficons_by_series[ser].append(item_obj)
                all_ficons[st] = item_obj

        suit_groups = {}
        for st, u in sorted(new_pose_paths.items()):
            png = exported_png(u)
            if not png:
                continue
            rel_webp = f"suits/{st}.webp"
            save_webp(png, out_public / rel_webp, max_side=680, quality=85)
            m = re.match(r"^suits([12])_(\d+)(?:_(\d+))?_pose$", st, re.I)
            if not m:
                continue
            gender, ser, var = int(m.group(1)), m.group(2), m.group(3) or ""
            gkey = f"{ser}_{var}" if var else ser
            p3d = fashion3d_pieces.get(ser)
            has_3d = bool(p3d and (p3d["PC1"] or p3d["PC2"]))
            g = suit_groups.setdefault(gkey, {
                "key": gkey,
                "series": ser,
                "variant": var,
                "colorIdx": max(0, int(var) - 1) if var.isdigit() else 0,
                "name": "",
                "grade": "",
                "hasModel3D": has_3d,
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
            suit_stem = f"suits{gender}_{ser}" + (f"_{var}" if var else "")
            if suit_stem.lower() in known_suit_name:
                nm, gr = known_suit_name[suit_stem.lower()]
                if nm:
                    g["name"] = f"{g['name']} / {nm}" if (g["name"] and nm not in g["name"]) else nm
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

        # 洛天依联动海报可见三套名称提示
        series_hint = {
            "132": "洛洛音乐事务所 · 梦悠悠套 (132)",
            "133": "洛洛音乐事务所 · 卡瓦重套 (133)",
            "134": "洛洛音乐事务所 · 洛天依/雪灵套 (134)",
        }

        used_item_ids = set()
        suits_out = []
        for gkey, g in sorted(suit_groups.items(), key=lambda x: (x[1]["series"], x[1]["variant"])):
            ser, var = g["series"], g["variant"]
            if not g["name"]:
                base_nm = series_hint.get(ser, f"系列 {ser}")
                g["name"] = base_nm + (f" · 配色 {var}" if var else "")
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

        # --- 活动与首领视觉 ---
        banners_out = []
        for rel_k, u in sorted(banner_candidates.items()):
            png = exported_png(u)
            if not png:
                continue
            with Image.open(png) as im:
                w, h = im.size
            if max(w, h) < 256 or "heisebeijing" in rel_k.lower() or "bg_black" in rel_k.lower():
                continue
            safe_name = rel_k.replace("/", "_")
            rel_webp = f"banners/{safe_name}.webp"
            nw, nh = save_webp(png, out_public / rel_webp, max_side=960, quality=84)
            cat = "传说首领" if rel_k.startswith("LegendaryBattle/") else ("活动精灵" if "img_Pet_" in rel_k else "活动视觉")
            banners_out.append({"id": safe_name, "category": cat, "label": Path(rel_k).name, "img": rel_webp, "w": nw, "h": nh})

        # --- 结构化版本情报 ---
        evolutions_out, pvp_bans_out, encounters_out, pet_forms_text, medals_out, activities_text = [], [], [], [], [], []
        if predl_bin and predl_bin.is_dir():
            old_evo = load_rows(OLD_BIN / "BinDataCompressed/PET_EVOLUTION_CONF.json")
            new_evo = load_rows(predl_bin / "BinDataCompressed/PET_EVOLUTION_CONF.json")
            for eid in sorted(set(new_evo) - set(old_evo), key=lambda x: int(x)):
                chain = [
                    {"petId": c.get("petbase_id"), "name": c.get("pet_name", ""), "stage": c.get("stage", 0), "level": c.get("level")}
                    for c in new_evo[eid].get("evolution_chain", [])
                ]
                if chain:
                    evolutions_out.append({"id": int(eid), "chain": chain})

            old_ban = load_rows(OLD_BIN / "BinDataCompressed/PVP_RANK_SKILL_BAN_CONF.json")
            new_ban = load_rows(predl_bin / "BinDataCompressed/PVP_RANK_SKILL_BAN_CONF.json")
            old_pb = load_rows(OLD_BIN / "BinDataCompressed/PETBASE_CONF.json")
            old_sk = load_rows(OLD_BIN / "BinDataCompressed/SKILL_CONF.json")
            ban_by_skill = defaultdict(list)
            for k, v in sorted(new_ban.items(), key=lambda x: int(x[0])):
                if k not in old_ban or old_ban[k] != v:
                    pid = v.get("pet_base_id")
                    pname = old_pb.get(str(pid), {}).get("name", f"#{pid}")
                    pform = old_pb.get(str(pid), {}).get("form", "")
                    old_sids = set(old_ban.get(k, {}).get("skill_id") or [])
                    for sid in (v.get("skill_id") or []):
                        if sid not in old_sids:
                            ban_by_skill[int(sid)].append({"petId": pid, "name": pname, "form": pform})
            for sid, plist in sorted(ban_by_skill.items()):
                sname = old_sk.get(str(sid), {}).get("name", f"#{sid}")
                pvp_bans_out.append({"skillId": sid, "skillName": sname, "pets": plist})

            old_mon = load_rows(OLD_BIN / "BinDataCompressed/MONSTER_CONF.json")
            new_mon = load_rows(predl_bin / "BinDataCompressed/MONSTER_CONF.json")
            for mid in sorted(set(new_mon) - set(old_mon), key=lambda x: int(x)):
                if 9006 <= int(mid) <= 9099:
                    encounters_out.append({"id": int(mid), "name": new_mon[mid].get("name", "")})

            pet_forms_text = parse_pet_forms_from_loc(predl_bin)

            old_med = load_loc(OLD_BIN / "BinLocalize/dev_CN/MEDAL_CONF.json")
            new_med = load_loc(predl_bin / "BinLocalize/dev_CN/MEDAL_CONF.json")
            medals_out = [v.strip() for k, v in sorted(new_med.items(), key=lambda x: int(x[0]) if x[0].isdigit() else 0) if k not in old_med and v.strip()]

            old_act_loc = load_loc(OLD_BIN / "BinLocalize/dev_CN/ACTIVITY_CONF.json")
            new_act_loc = load_loc(predl_bin / "BinLocalize/dev_CN/ACTIVITY_CONF.json")
            act_adds = sorted([(int(k), v.strip()) for k, v in new_act_loc.items() if k not in old_act_loc and k.isdigit() and v.strip()])
            seen_titles = set()
            for idx, (k, txt) in enumerate(act_adds):
                if 2 <= len(txt) <= 22 and "\n" not in txt and not txt.startswith(("【下架", "测试", "<")) and txt not in seen_titles:
                    desc = ""
                    if idx + 1 < len(act_adds) and act_adds[idx + 1][0] == k + 1 and len(act_adds[idx + 1][1]) > len(txt):
                        desc = re.sub(r"<[^>]+>", "", act_adds[idx + 1][1])[:120]
                    if desc:
                        seen_titles.add(txt)
                        activities_text.append({"title": txt, "desc": desc})

        total_bytes = sum(p.stat().st_size for p in out_public.rglob("*") if p.is_file())
        pet3d_bytes = sum(p.stat().st_size for p in (out_public / "pet3d").rglob("*") if p.is_file()) if (out_public / "pet3d").exists() else 0
        fash3d_bytes = sum(p.stat().st_size for p in (out_public / "fashion3d").rglob("*") if p.is_file()) if (out_public / "fashion3d").exists() else 0

        payload = {
            "version": args.version,
            "resVersion": args.res_version,
            "releaseDate": args.release_date,
            "generatedAt": date.today().isoformat(),
            "summary": {
                "newPetArt": len(new_pet_stems),
                "newPetCards": len(pets_out),
                "newPetModels3D": len(pet3d_models),
                "newSuits": len(new_pose_paths),
                "newSuitGroups": len(suits_out),
                "newFashionPosters": len(posters_out),
                "newFashionModels3D": sum(len(v["PC1"]) + len(v["PC2"]) for v in fashion3d_pieces.values()),
                "newFashionItems": len(all_ficons),
                "newSkillIcons": len(skills_out),
                "newFeatureIcons": len(features_out),
                "newBanners": len(banners_out),
                "newEvolutions": len(evolutions_out),
                "newPvpBans": sum(len(b["pets"]) for b in pvp_bans_out),
                "assetSizeMB": round(total_bytes / 1024 / 1024, 2),
                "pet3dMB": round(pet3d_bytes / 1024 / 1024, 2),
                "fashion3dMB": round(fash3d_bytes / 1024 / 1024, 2),
            },
            "pets": pets_out,
            "evolutions": evolutions_out,
            "petFormsText": pet_forms_text,
            "fashion": {
                "posters": posters_out,
                "suits": suits_out,
                "extraItems": extra_items,
                "models3DSeries": sorted(fashion3d_pieces.keys()),
                "models3D": dict(fashion3d_pieces),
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
        print(f"[6/6] 生成完成: {out_json}")
        print(f"  总大小: {payload['summary']['assetSizeMB']} MB (3D 精灵 {payload['summary']['pet3dMB']} MB, 3D 时装 {payload['summary']['fashion3dMB']} MB)")
        print("  汇总:", json.dumps(payload["summary"], ensure_ascii=False))
    finally:
        shutil.rmtree(raw_dir, ignore_errors=True)


if __name__ == "__main__":
    main()

"""RocoTools 3D 精灵资产生成器:按图鉴 id 导出精灵蒙皮网格 + 贴图,产出 petmodels.json。

映射链(实测):
  PETBASE_CONF[id].model_conf -> MODEL_CONF[mid].path
    Blueprint'/Game/ArtRes/BP/Pets/Gra_MiaoMiao1_001/BP_...'
  -> 目录名 Gra_MiaoMiao1_001
  -> NRC/Content/ArtRes/AnimSequence/Pets/<目录>/SKM_<目录>_Skin.uasset
     同目录 Mat/MI_*.json 里 Textures.BaseTex 给出漫反射贴图名

NrcUnpack 导出网格时会顺带导出它引用的材质 JSON 与贴图 PNG(glb 内不绑图片),
前端按材质名查清单里的 mats 自己贴图——与衣柜同一套做法。

跑法(任意目录):E:\\python\\python.exe scripts/gen_petmodels.py [--force]
冷跑 724 个网格 + 约 2000 张贴图;已存在的 glb/材质 JSON/贴图按需补齐,可反复跑。
"""
import json
import os
import re
import struct
import subprocess
import sys
import tempfile

from PIL import Image

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
TOOLS = os.environ.get("ROCO_TOOLS_HOME", r"E:\RocoTools")
PAKS = r"E:\WeGameApps\rail_apps\洛克王国：世界(2002304)\Win64\NRC\Content\Paks"
AES = "0x34254D23E47299B3B7F6C4CFDE9BD0688703446D9D8F37B2EBDDDE5B06ED5ADF"
UNPACK = os.path.join(ROOT, "NrcUnpack", "bin", "Release", "net10.0", "NrcUnpack.exe")
BIN = os.path.join(ROOT, "parsed", "NRC", "Content", "ScriptC", "Data", "Bin", "BinDataCompressed")
OUT = os.path.join(TOOLS, "public", "petmodels")
MESH = os.path.join(OUT, "mesh")
TEX = os.path.join(OUT, "tex")
RAW = os.path.join(OUT, ".raw")
MANIFEST = os.path.join(TOOLS, "src", "assets", "data", "petmodels.json")
INDEX_CACHE = os.path.join(OUT, ".pets_index.txt")
WARDROBE_INDEX = os.path.join(TOOLS, "public", "wardrobe", ".index.txt")
PET_ROOT = "NRC/Content/ArtRes/AnimSequence/Pets"
TEX_SIDE = 512
FORCE = "--force" in sys.argv[1:]


def unpack(*args):
    r = subprocess.run([UNPACK, "--paks", PAKS, "--aes", AES, *args],
                       capture_output=True, text=True, encoding="utf-8", errors="replace")
    if r.returncode not in (0, 2):
        sys.exit(f"NrcUnpack 失败({r.returncode}):\n{r.stdout[-800:]}\n{r.stderr[-800:]}")
    return r.stdout


def rows(name):
    with open(os.path.join(BIN, name + ".json"), encoding="utf-8") as f:
        return json.load(f)["RocoDataRows"]


def load_index():
    """资产名 -> 全路径。优先复用衣柜生成好的全量索引,避免重复 list。"""
    src = WARDROBE_INDEX
    if not os.path.exists(src):
        if not os.path.exists(INDEX_CACHE) or FORCE:
            print("生成资产索引 ...")
            text = unpack("--no-exclude", "--list", "--filter", "NRC/Content/ArtRes")
            os.makedirs(OUT, exist_ok=True)
            with open(INDEX_CACHE, "w", encoding="utf-8") as f:
                f.write(text)
        src = INDEX_CACHE
    idx = {}
    with open(src, encoding="utf-8", errors="replace") as f:
        for line in f:
            p = line.split("\t")[0].strip()
            if p.endswith(".uasset"):
                idx.setdefault(os.path.basename(p)[:-7], p)
    return idx


def export(paths):
    if not paths:
        return
    os.makedirs(RAW, exist_ok=True)
    with tempfile.NamedTemporaryFile("w", suffix=".txt", delete=False, encoding="utf-8") as f:
        f.write("\n".join(dict.fromkeys(paths)))
        pf = f.name
    try:
        out = unpack("--out", RAW, "--mesh", "SKM_", "--paths-from", pf)
    finally:
        os.remove(pf)
    lines = [l for l in out.strip().splitlines() if l.strip()]
    print("   ", lines[-1] if lines else "(无输出)")


def glb_json(path):
    with open(path, "rb") as f:
        data = f.read()
    off = 12
    while off + 8 <= len(data):
        ln, ty = struct.unpack_from("<I4s", data, off)
        if ty == b"JSON":
            return json.loads(data[off + 8:off + 8 + ln])
        off += 8 + ln
    return {}


def glb_materials(path):
    """glb 里实际用到的材质名(前端就是按这些名字查贴图)。"""
    return [m.get("name") for m in glb_json(path).get("materials", []) if m.get("name")]


def glb_bounds(path):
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


def mat_diffuse(jf):
    """从 NrcUnpack 导出的材质 JSON 取漫反射贴图名。"""
    try:
        d = json.load(open(jf, encoding="utf-8", errors="replace"))
    except Exception:
        return ""
    texs = (d or {}).get("Textures") or {}
    for key in ("BaseTex", "PM_Diffuse"):
        v = texs.get(key)
        if isinstance(v, str) and v:
            return v.split("/")[-1].split(".")[0]
    for v in texs.values():
        if isinstance(v, str):
            nm = v.split("/")[-1].split(".")[0]
            if nm.endswith("_D"):
                return nm
    return ""


def is_body_fx(jf):
    """_Fx 里「半透明且漫反射用精灵自己的贴图」的那些是包在体外的薄膜/水体(如蝶鲨的
    水体),不是特效壳——前端默认隐藏 _Fx,只有这些要按普通网格渲染。

    用 Effects/ 噪声或 TestRes 遮罩做 BaseTex 的是纯特效,继续隐藏。
    """
    try:
        d = json.load(open(jf, encoding="utf-8", errors="replace"))
    except Exception:
        return False
    if ((d or {}).get("Parameters") or {}).get("BlendMode") != 2:
        return False
    base = ((d or {}).get("Textures") or {}).get("BaseTex") or ""
    if not isinstance(base, str) or "ArtRes/AnimSequence/Pets/" not in base:
        return False
    return not os.path.basename(base).startswith("TestRes")


# 体表薄膜默认半透明(能透过壳看见里面的脸/身体),蝶鲨一家的水体官方立绘里是实心的,
# 按模型目录单独走不透明
OPAQUE_BODYFX = {
    "Wat_DieSha1_001", "Wat_DieSha1Ar_001",
    "Wat_DieSha2_001", "Wat_DieSha2Ar_001",
    "Wat_DieSha3_001", "Wat_DieSha3Ar_001",
    "Wat_DieShaBo_001",
}


def to_webp(src, dst):
    """保留 alpha:眼睛(_Es)/嘴(_Mh)贴图是带透明底的贴花,丢 alpha 会变成整块色板。

    缩放时逐通道独立处理,避免 Pillow 对 RGBA 预乘导致透明区 RGB 被抹黑。
    """
    im = Image.open(src).convert("RGBA")
    if im.size != (TEX_SIDE, TEX_SIDE):
        chans = [c.resize((TEX_SIDE, TEX_SIDE), Image.LANCZOS) for c in im.split()]
        im = Image.merge("RGBA", chans)
    im.save(dst, "WEBP", quality=82, method=4)


def find_png(name, pngs):
    """贴图可能被导出到任意虚拟目录(共享贴图),按文件名兜底查找。"""
    p = pngs.get(name)
    return p


def main():
    os.makedirs(MESH, exist_ok=True)
    os.makedirs(TEX, exist_ok=True)

    pet = rows("PETBASE_CONF")
    model = rows("MODEL_CONF")
    idx = load_index()

    # id -> 模型目录(只保留 /Pets/ 蓝图,NPC/场景物件跳过)
    pet_dir, dir_pets = {}, {}
    for pid, r in pet.items():
        mc = r.get("model_conf")
        m = model.get(str(mc)) if mc is not None else None
        if not m:
            continue
        hit = re.search(r"/Game/ArtRes/BP/Pets/([^/]+)/", m.get("path") or "")
        if not hit:
            continue
        d = hit.group(1)
        pet_dir[str(pid)] = d
        dir_pets.setdefault(d, []).append(str(pid))
    print(f"精灵 {len(pet_dir)} 条,模型目录 {len(dir_pets)} 个")

    # 目录 -> SKM 路径 / glb / 材质 JSON
    models, missing = {}, []
    for d in sorted(dir_pets):
        skm = f"SKM_{d}_Skin"
        if skm not in idx:
            missing.append(d)
            continue
        glb = os.path.join(MESH, skm + ".glb")
        matdir = os.path.join(RAW, PET_ROOT, d, "Mat")
        models[d] = {"skm": skm, "glb": glb, "matdir": matdir, "path": idx[skm]}
    print(f"有 SKM 网格 {len(models)} 个,缺网格 {len(missing)} 个(热更内容不进包,跳过)")

    # 1) 批量导出缺失的网格(同时带出材质 JSON 与贴图 PNG)
    need = [v["path"] for v in models.values()
            if FORCE or not os.path.exists(v["glb"])
            or not os.path.isdir(v["matdir"]) or not os.listdir(v["matdir"])]
    print(f"[1/3] 网格待导 {len(need)}")
    export(need)
    # 导出器按虚拟路径落盘,摊平到 mesh/ 根
    for root, _, files in os.walk(RAW):
        for f in files:
            if f.endswith(".glb"):
                src = os.path.join(root, f)
                dst = os.path.join(MESH, f)
                if os.path.exists(dst) and not FORCE and os.path.getmtime(src) <= os.path.getmtime(dst):
                    continue
                os.replace(src, dst)

    # 2) 贴图:按材质 JSON 的 BaseTex 收集,PNG -> webp
    pngs = {}
    for root, _, files in os.walk(RAW):
        for f in files:
            if f.endswith(".png"):
                pngs.setdefault(f[:-4], os.path.join(root, f))
    print(f"    RAW 内 PNG {len(pngs)} 张")

    # 全量材质 JSON 索引:异色/Bo 形态的 glb 常直接引用基础目录的材质,本目录 Mat/ 里没有,
    # 只扫本目录会让这些材质变成无贴图的白眼睛/灰模,所以本目录找不到时全局兜底
    all_mats = {}
    for root, _, files in os.walk(RAW):
        for f in files:
            if f.startswith("MI_") and f.endswith(".json"):
                all_mats.setdefault(f[:-5].upper(), os.path.join(root, f))

    tex_done, mat_total, body_fx_total = 0, 0, 0
    for d, v in models.items():
        if not os.path.exists(v["glb"]):
            v["skip"] = True
            continue
        mats, body_fx = {}, []
        for mat in glb_materials(v["glb"]):
            jf = os.path.join(v["matdir"], mat + ".json")
            if not os.path.exists(jf):
                jf = all_mats.get(mat.upper(), "")
            if not jf:
                continue
            tname = mat_diffuse(jf)
            if not tname:
                continue
            src = find_png(tname, pngs)
            if not src:
                continue
            dst = os.path.join(TEX, tname + ".webp")
            if FORCE or not os.path.exists(dst) or os.path.getmtime(src) > os.path.getmtime(dst):
                to_webp(src, dst)
                tex_done += 1
            mats[mat] = f"tex/{tname}.webp"
            if re.search(r"_fx$", mat, re.I) and is_body_fx(jf):
                body_fx.append(mat)
        v["mats"] = mats
        v["body_fx"] = body_fx
        mat_total += len(mats)
        body_fx_total += len(body_fx)
    print(f"[2/3] 材质映射 {mat_total} 条(其中体表薄膜 {body_fx_total} 条),新转 webp {tex_done} 张")

    # 3) 清单位置/包围盒
    out = {"models": {}, "pets": {}}
    for d in sorted(models):
        v = models[d]
        if v.get("skip") or not os.path.exists(v["glb"]):
            continue
        y, bb = glb_bounds(v["glb"])
        entry = {
            "glb": f"mesh/{v['skm']}.glb",
            "mats": v.get("mats") or {},
            "y": y, "bb": bb,
        }
        if v.get("body_fx"):
            entry["bodyfx"] = v["body_fx"]
            if d in OPAQUE_BODYFX:
                entry["bodyfxOpaque"] = True
        out["models"][d] = entry
        for pid in dir_pets[d]:
            out["pets"][pid] = d
    os.makedirs(os.path.dirname(MANIFEST), exist_ok=True)
    with open(MANIFEST, "w", encoding="utf-8") as f:
        json.dump(out, f, ensure_ascii=False, separators=(",", ":"))
    print(f"[3/3] 已写 {MANIFEST}:模型 {len(out['models'])},精灵 {len(out['pets'])}")


if __name__ == "__main__":
    main()

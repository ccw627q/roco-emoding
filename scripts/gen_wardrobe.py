"""RocoTools 3D 衣柜资产生成器:从 PC pak 批量导蒙皮网格 + 逐配色贴图,产出 wardrobe.json 清单。

资产结构(实测):NRC/Content/ArtRes/AnimSequence/Human/PC/<PC1|PC2>/Avatar/<部位码>/<单品夹>/
  SKM_<tmpl>_<码>_<单品夹>.uasset      蒙皮网格(与身体共用 244 骨骼,骨名完全一致)
  Tex/T_<tmpl>_<码>_<单品夹前缀+配色1-9>_D/_ID/_M   一个夹里 9 套配色,各自带颜色的 _D
身体 SKM_PC1/SKM_PC2 自带默认校服,其各 primitive 的 material 名含部位码(MI_PC1_Cup/_Ps/...),
前端按已穿戴部位隐藏对应 primitive;身体自身材质(By/Es/Hr/Et)从 MI_* 属性 JSON 里读贴图引用
(UMaterialInstance 反序列化会抛 OverflowException,但正常导出路径写的属性 JSON 保留了崩溃前读到的引用)。

每次 NrcUnpack 启动要挂载 320 个包(~1s),所以网格/贴图都攒成大批一次导,不能逐件起进程。
增量:已存在的 glb/webp 跳过;--force 全量重导。冷跑约 15-25 分钟、约 300MB,故不挂进 update_game.ps1。
运行(任意目录):python scripts/gen_wardrobe.py [--force]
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
OUT = os.path.join(TOOLS, "public", "wardrobe")
MESH = os.path.join(OUT, "mesh")
TEX = os.path.join(OUT, "tex")
RAW = os.path.join(OUT, ".raw")
MANIFEST = os.path.join(TOOLS, "src", "assets", "data", "wardrobe.json")
LIST_CACHE = os.path.join(OUT, ".avatar_list.txt")
INDEX_CACHE = os.path.join(OUT, ".index.txt")
FORCE = "--force" in sys.argv[1:]

HUMAN = "NRC/Content/ArtRes/AnimSequence/Human/PC"
CODE2TYPE = {"Cup": "上衣", "Ps": "下装", "Se": "鞋子", "So": "袜子", "Bg": "背包",
             "Ge": "手饰", "Ht": "帽子", "Hi": "头饰", "Hr": "发型", "Hg": "头套",
             "Hp": "头套", "Ms": "口罩", "Fi": "面饰", "Wh": "玩偶服"}
TEX_SIDE = 512
RAMP = "T_AllDebugRamp"
RAMP_PATH = "NRC/Content/ArtRes/AnimSequence/Human/CommonTex/CommonRampTex/T_AllDebugRamp.uasset"
# 炫彩母材质(M_C_Object 的 GlassySwitch 分支)默认用的噪声/星星贴图,单品不覆盖时就是这两张
GLASS_NOISE = "Tex_PetGlassy_007_D"
GLASS_STAR = "Tex_PetGlassyStar_004"
# 色卡缩略图用的游戏自带素材:波浪分界遮罩 + 隐藏炫彩烘焙好的成品色卡(图集精灵,按基色认领)
SWATCH_MASK = "img_Dazzling"
TILE_ATLAS = "NRC/Content/NewRoco/Modules/System/PetUI/PetUIStatic/Textures/PetUIStatic.uasset"
TILE_DIR = "NRC/Content/NewRoco/Modules/System/PetUI/PetUIStatic/Frames/"
TILE_SPRITES = {1: "img_dazzling_Bg7_png", 2: "img_dazzling_Bg9_png", 3: "img_dazzling_Bg11_png",
                4: "img_dazzling_Bg12_png", 5: "img_dazzling_Bg13_png", 1000: "img_dazzling_Bg8_png"}
# 部分静态头饰(HEADWEAR_TYPE_CONF.HeadWearType 非 0)是绕自身中心建模的,顶点没像常规件那样
# 沿头骨局部 +X(世界向上)偏出去;直接套头骨矩阵会落在脖子。按包围盒**下沿**对齐到帽檐高度
# (局部 0.24 ≈ 世界 1.548,与卷胡等正常帽子一致),否则尖顶帽/宠物件会半个陷进脑袋。
HEAD_BRIM_X = 0.24


def mi_props(jf):
    try:
        d = json.load(open(jf, encoding="utf-8", errors="replace"))
    except Exception:
        return {}
    for o in (d if isinstance(d, list) else [d]):
        if (o or {}).get("Type") == "MaterialInstanceConstant":
            return o.get("Properties") or {}
    return {}


def tex_param(props, name):
    for t in props.get("TextureParameterValues") or []:
        if t.get("ParameterInfo", {}).get("Name") == name:
            q = re.search(r"'([^']+)'", (t.get("ParameterValue") or {}).get("ObjectName") or "")
            nm = (q.group(1) if q else "").split("/")[-1].split(".")[0]
            if nm:
                return nm
    return ""


def vec_hex(props, name):
    for v in props.get("VectorParameterValues") or []:
        if v.get("ParameterInfo", {}).get("Name") == name:
            return (v.get("ParameterValue") or {}).get("Hex") or ""
    return ""


def vec_rgb(props, name):
    """颜色参数原值(HDR,可能 >1),炫彩染料的两个基色要按原值喂给着色器。"""
    for v in props.get("VectorParameterValues") or []:
        if v.get("ParameterInfo", {}).get("Name") == name:
            pv = v.get("ParameterValue") or {}
            return [round(float(pv.get(c, 0.0)), 4) for c in ("R", "G", "B")]
    return None


def sca_val(props, name):
    for s in props.get("ScalarParameterValues") or []:
        if s.get("ParameterInfo", {}).get("Name") == name:
            return s.get("ParameterValue")
    return None


def ramp_hex(rid):
    """RampTex 第 rid 行中点颜色(行高 1px,256 行)。"""
    global _RAMP_IM
    if _RAMP_IM is None:
        p = os.path.join(TEX, RAMP + ".webp")
        if not os.path.exists(p):
            return ""
        _RAMP_IM = Image.open(p).convert("RGB")
    w, h = _RAMP_IM.size
    y = min(int(rid) * max(1, h // 256), h - 1)
    return "%02X%02X%02X" % _RAMP_IM.getpixel((w // 2, y))


_RAMP_IM = None


def unpack(*args, ok=(0,)):
    r = subprocess.run([UNPACK, "--paks", PAKS, "--aes", AES, *args],
                       capture_output=True, text=True, encoding="utf-8", errors="replace")
    if r.returncode not in ok:
        sys.exit(f"NrcUnpack 失败({r.returncode}):\n{r.stdout[-600:]}\n{r.stderr[-600:]}")
    return r.stdout


def cached(path, producer):
    if os.path.exists(path) and not FORCE:
        return open(path, encoding="utf-8", errors="replace").read()
    os.makedirs(os.path.dirname(path), exist_ok=True)
    text = producer()
    with open(path, "w", encoding="utf-8") as f:
        f.write(text)
    return text


def export(paths, out_dir, mesh=None):
    if not paths:
        return
    os.makedirs(out_dir, exist_ok=True)
    with tempfile.NamedTemporaryFile("w", suffix=".txt", delete=False, encoding="utf-8") as f:
        f.write("\n".join(dict.fromkeys(paths)))
        pf = f.name
    args = ["--out", out_dir]
    if mesh:
        args += ["--mesh", mesh]
    args += ["--paths-from", pf]
    try:
        out = unpack(*args, ok=(0, 2))
    finally:
        os.remove(pf)
    print("   ", out.strip().splitlines()[-1])


def raw_png(virtual):
    return os.path.join(RAW, virtual[:-7] + ".png")  # .uasset -> .png,保留 NRC/Content 前缀


def stale(dst, src):
    """产物是否需要重做:缺失,或源比产物新。

    只按"存在就跳过"会让游戏更新改掉老资源时静默不刷新(pak 重导后的 .raw 原图更新了,
    webp 还是旧的)。NrcUnpack 自己按产物 mtime vs pak mtime 跳过,所以导出的清单
    要全量递过去,由它决定重导哪些;这里再按 mtime 决定重编哪些。
    """
    if FORCE:
        return True
    if not os.path.exists(src):
        return False
    return not os.path.exists(dst) or os.path.getmtime(src) > os.path.getmtime(dst)


def to_webp(src, dst):
    im = Image.open(src)
    if dst.endswith("_D.webp"):
        # 服装 _D 的 base alpha 没有被游戏用到:整族要么全 255 要么大面积为 0,
        # 而 alpha=0 的区域 RGB 仍是完整画面(实测 1070250101 有 88.6% 全透明,
        # 那些像素的 RGB 均值是金色 (166,138,65),不是裁剪遮罩)。留着它有两个后果:
        # 一是 Pillow 11+ 的 resize 按 alpha 预乘,会把 RGB 一起抹成黑色
        # (实测 57,39,36 -> 4,2,2,渲染出来就是黑底彩噪);
        # 二是 three 把 map 的 alpha 乘进片元 alpha,面片直接透明、只剩黑色描边壳。
        # 所以 _D 一律丢掉 alpha;_ID/_M/Ramp 这些遮罩类仍按 RGBA 走。
        im = im.convert("RGB").resize((TEX_SIDE, TEX_SIDE), Image.LANCZOS)
    else:
        im = im.convert("RGBA").resize((TEX_SIDE, TEX_SIDE), Image.LANCZOS)
    im.save(dst, "WEBP", quality=80, method=4)


def sat_of(path):
    im = Image.open(path).convert("RGB").resize((32, 32))
    px = list(im.getdata())
    mx = sum(max(r, g, b) for r, g, b in px) / len(px)
    mn = sum(min(r, g, b) for r, g, b in px) / len(px)
    return round((mx - mn) / mx, 3) if mx else 0.0


def mask_like(path):
    """MatID/调色板包当 diffuse 用会渲染成棋盘格:特征是硬边密度高 **且** 量化色数极少。
    真 diffuse 即使带烘焙描边线稿(硬边也多)色数仍然很多,不会误判。"""
    im = Image.open(path).convert("RGB").resize((128, 128), Image.NEAREST)
    px = list(im.getdata())
    pix = im.load()
    edge = tot = 0
    for y in range(0, 128, 2):
        for x in range(0, 126, 2):
            a, b = pix[x, y], pix[x + 2, y]
            tot += 1
            if abs(a[0] - b[0]) + abs(a[1] - b[1]) + abs(a[2] - b[2]) > 180:
                edge += 1
    if (edge / tot) <= 0.18:
        return False
    q = {(r >> 5, g >> 5, b >> 5) for r, g, b in px}
    # 真遮罩包:硬边多且色数极少;解码坏掉的 mip0 占位符:硬边极多(>0.30) regardless 色数
    return len(q) <= 12 or (edge / tot) > 0.30


def mi_base(jf):
    """返回材质 BaseTex 的贴图名与包路径。"""
    try:
        d = json.load(open(jf, encoding="utf-8", errors="replace"))
    except Exception:
        return "", ""
    for o in (d if isinstance(d, list) else [d]):
        for t in ((o or {}).get("Properties") or {}).get("TextureParameterValues") or []:
            if t.get("ParameterInfo", {}).get("Name") == "BaseTex":
                pv = t.get("ParameterValue") or {}
                raw = pv.get("ObjectName") or ""
                q = re.search(r"'([^']+)'", raw)
                nm = (q.group(1) if q else raw).split("/")[-1].split(".")[0]
                if nm:
                    path = (pv.get("ObjectPath") or "").rpartition(".")[0]
                    return nm, path + ".uasset" if path else ""
    return "", ""


def crop_sprite(jf, dst):
    """PaperSprite 本身没有像素:读属性 JSON 的 BakedSourceUV/Dimension,从图集 PNG 裁一块存 webp。"""
    try:
        d = json.load(open(jf, encoding="utf-8", errors="replace"))
    except Exception:
        return False
    sp = next((o for o in (d if isinstance(d, list) else [d]) if o.get("Type") == "PaperSprite"), None)
    if not sp:
        return False
    P = sp.get("Properties") or {}
    uv = P.get("BakedSourceUV") or {"X": 0, "Y": 0}
    dim = P.get("BakedSourceDimension") or {}
    atlas = ((P.get("BakedSourceTexture") or {}).get("ObjectPath") or "").rpartition(".")[0]
    png = os.path.join(RAW, atlas + ".png")
    if not (atlas and os.path.exists(png)):
        return False
    x, y, w, h = int(uv["X"]), int(uv["Y"]), int(dim["X"]), int(dim["Y"])
    Image.open(png).convert("RGBA").crop((x, y, x + w, y + h)).save(dst, "WEBP", quality=90, method=4)
    return True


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


def glb_bounds(path):
    js = glb_json(path)
    accs = js.get("accessors", [])
    lo = [9.0, 9.0, 9.0]
    hi = [-9.0, -9.0, -9.0]
    for mesh in js.get("meshes", []):
        for prim in mesh.get("primitives", []):
            idx = prim.get("attributes", {}).get("POSITION")
            acc = accs[idx] if isinstance(idx, int) and idx < len(accs) else None
            if acc and "min" in acc and "max" in acc:
                lo = [min(lo[i], acc["min"][i]) for i in range(3)]
                hi = [max(hi[i], acc["max"][i]) for i in range(3)]
    if hi[1] <= lo[1]:
        return None, None
    return [round(lo[1], 3), round(hi[1], 3)], [round(v, 3) for v in lo + hi]


def main():
    os.makedirs(MESH, exist_ok=True)
    os.makedirs(TEX, exist_ok=True)

    listing = cached(LIST_CACHE, lambda: unpack("--no-exclude", "--list", "--filter", HUMAN))
    lines = [l.split("\t")[0] for l in listing.splitlines()]
    # 两遍:路径排序里 Mat/ 在 SKM_ 前面,单遍扫描时夹子还没登记,Mat 行会被丢掉
    best = {}
    for path in lines:
        m = re.search(r"(PC[12])/Avatar/([A-Za-z]+)/(\d+)/(SKM_[A-Za-z0-9_]+|SM_[A-Za-z0-9_]+)\.uasset", path)
        if m and m.group(2) in CODE2TYPE:
            key = (m.group(1), m.group(2), m.group(3))
            name = m.group(4)
            cur = best.get(key)
            # 优先蒙皮网格;不少头饰/帽子只有静态网格 SM_(无骨骼,前端按插槽件摆)
            if cur is None or (name.startswith("SKM_") and cur[0].startswith("SM_")):
                best[key] = (name, path)
    folders, blocks = [], {}
    for key, (name, path) in best.items():
        blocks[key] = []
        folders.append({"gender": key[0], "code": key[1], "item": key[2],
                        "skm": name, "path": path})
    folder_assets = {}
    for path in lines:
        m = re.search(r"(PC[12])/Avatar/([A-Za-z]+)/(\d+)/(.+)\.uasset", path)
        if not m:
            continue
        key = (m.group(1), m.group(2), m.group(3))
        if key in blocks and (m.group(4).startswith("Tex/") or m.group(4).startswith("Mat/")):
            blocks[key].append(path)
            folder_assets.setdefault(key, set()).add(m.group(4).split("/")[-1])
    # 换色变体:套装引用的部分编号没有自己的夹,材质/贴图以编号后缀形式放在基础夹里
    variant_index = {}
    for (g, code, fid), names in folder_assets.items():
        for b in names:
            m = re.match(r"(?:MI|T)_PC[12]_[A-Za-z]+_(\d+?)(?:_Outline|_D)?$", b)
            if m:
                variant_index.setdefault((g, m.group(1)), (code, fid))
    print(f"服装 {len(folders)} 件,变体编号 {len(variant_index)} 个")

    # 发型:SALON_ITEM_CONF 的 icon 编号 = Hr 夹里的贴图编号(T_PC1_Hr_<编号>_D),
    # 用它反查发型夹;个别配色图没进清单时,按 icon 前段 + 01 退到基础夹
    hair_tex_folder, hr_folders = {}, {(g, fid) for (g, code, fid) in folder_assets if code == "Hr"}
    for (g, code, fid), names in folder_assets.items():
        if code != "Hr":
            continue
        for b in names:
            m = re.match(r"T_PC[12]_Hr_(\d+)_D$", b)
            if m:
                hair_tex_folder.setdefault((g, m.group(1)), fid)

    def hair_folder(g, icon_id):
        # 个别贴图同名但内容不同，优先选编号对应的发型夹。
        cand = icon_id[:-2] + "01" if len(icon_id) > 2 else ""
        return cand if (g, cand) in hr_folders else hair_tex_folder.get((g, icon_id))

    index = {}
    for line in cached(INDEX_CACHE, lambda: unpack("--no-exclude", "--list",
                                                   "--filter", "NRC/Content/ArtRes")).splitlines():
        p = line.split("\t")[0].strip()
        if p.endswith(".uasset"):
            index.setdefault(os.path.basename(p)[:-7], p)
    print(f"索引 {len(index)} 个资产")
    hair_tex_alias = {}
    for (_, code, fid), paths in blocks.items():
        if code != "Hr":
            continue
        for path in paths:
            if not path.endswith("_D.uasset"):
                continue
            name = os.path.basename(path)[:-7]
            if name in index and index[name] != path:
                alias = f"hr_{fid}_{name}"
                index[alias] = path
                hair_tex_alias[path] = alias

    # 名字/类型:FASHION_ITEM_CONF.id 就是 Avatar 夹编号,switch_id 是异性变体夹
    conf = {}
    confp = os.path.join(ROOT, "parsed", "NRC", "Content", "ScriptC", "Data", "Bin",
                         "BinDataCompressed", "FASHION_ITEM_CONF.json")
    if os.path.exists(confp):
        for r in json.load(open(confp, encoding="utf-8")).get("RocoDataRows", {}).values():
            pair = (r.get("name") or "", r.get("type_name") or "")
            for k in (r.get("id"), r.get("switch_id")):
                if k and str(k) not in conf:
                    conf[str(k)] = pair
    print(f"时装配置 {len(conf)} 个编号可命名")

    # 美发沙龙:SALON_ITEM_CONF.type=1 才是发型(2 眉毛/3 眼型/4 瞳孔/5 面妆都是脸部贴图,没有网格);
    # 套装 lv_up_closet 的"发型发色"lv_item_id 指向这里的 id,icon 编号末两位是配色位
    salon = {}
    salonp = os.path.join(ROOT, "parsed", "NRC", "Content", "ScriptC", "Data", "Bin",
                          "BinDataCompressed", "SALON_ITEM_CONF.json")
    if os.path.exists(salonp):
        for r in json.load(open(salonp, encoding="utf-8")).get("RocoDataRows", {}).values():
            if r.get("id") is not None:
                salon[str(r.get("id"))] = r
    print(f"美发配置 {len(salon)} 条")

    # 头饰建模方式:HeadWearType 非 0 的静态网格绕自身中心建模,需要补局部抬升(见 HEAD_CENTER_X)
    hw_type = {}
    hwp = os.path.join(ROOT, "parsed", "NRC", "Content", "ScriptC", "Data", "Bin",
                       "BinDataCompressed", "HEADWEAR_TYPE_CONF.json")
    if os.path.exists(hwp):
        for r in json.load(open(hwp, encoding="utf-8")).get("RocoDataRows", {}).values():
            if r.get("HeadWearName"):
                hw_type[r["HeadWearName"]] = r.get("HeadWearType") or 0
    print(f"头饰建模类型 {len(hw_type)} 个")

    # 套装:FASHION_SUITS_CONF.item_id 就是 FASHION_ITEM_CONF.id(=Avatar 夹编号),按性别拼清单 id
    folder_code = {(fd["gender"], fd["item"]): fd["code"] for fd in folders}
    variant_need = {}   # (性别, 编号) -> (部位码, 基础夹编号): 借基础夹网格的换色变体
    suits = []
    suitp = os.path.join(ROOT, "parsed", "NRC", "Content", "ScriptC", "Data", "Bin",
                         "BinDataCompressed", "FASHION_SUITS_CONF.json")
    if os.path.exists(suitp):
        for r in json.load(open(suitp, encoding="utf-8")).get("RocoDataRows", {}).values():
            g = f"PC{r.get('gender')}"
            ids = []
            for i in (r.get("item_id") or []):
                key = (g, str(i))
                if key not in folder_code and key in variant_index:
                    code, fid = variant_index[key]
                    folder_code[key] = code
                    variant_need[key] = (code, fid)
                if key in folder_code:
                    ids.append(f"{g}_{folder_code[key]}_{i}")
            if len(ids) >= 2:
                suits.append({"id": r.get("id"), "name": r.get("name") or f"套装{r.get('id')}",
                              "gender": g, "items": ids,
                              "total": len(r.get("item_id") or []),
                              "original_id": r.get("suits_original_id"),
                              "lv": r.get("lv_up_closet") or []})
    print(f"套装 {len(suits)} 套(至少 2 件有网格),变体件 {len(variant_need)} 个")

    # 1) 网格:一次批量导全部缺失的 SKM(含两具身体)
    need = [fd["path"] for fd in folders
            if FORCE or not os.path.exists(os.path.join(MESH, fd["skm"] + ".glb"))]
    need += [index[g] for g in ("SKM_PC1", "SKM_PC2")
             if g in index and (FORCE or not os.path.exists(os.path.join(MESH, g + ".glb")))]
    print(f"[1/4] 网格待导 {len(need)}")
    export(need, MESH, mesh="SKM_")
    # 导出器按虚拟路径落盘,摊平到 mesh/ 根
    for root, _, files in os.walk(MESH):
        if root == MESH:
            continue
        for f in files:
            if f.endswith(".glb"):
                os.replace(os.path.join(root, f), os.path.join(MESH, f))

    # 1.5) 服装材质 JSON:MI 的 BaseTex 才是权威 diffuse(夹里还有 _Im_ 内衬等约定匹配不到的贴图)
    # 同样全量递过去,由 NrcUnpack 按 mtime 跳过未变项
    mi_all = [p for fd in folders for p in blocks[(fd["gender"], fd["code"], fd["item"])]
              if "/Mat/MI_" in p or "/Mat/Glassy/MI_" in p]
    print(f"[1.5] 服装材质 JSON 待导 {len(mi_all)}")
    export(mi_all, RAW)

    # 2) 身体材质 JSON(读贴图引用用)
    body_mats = {}
    mi_virtual = {}
    for g in ("PC1", "PC2"):
        glb = os.path.join(MESH, f"SKM_{g}.glb")
        if os.path.exists(glb):
            body_mats[g] = [m.get("name", "") for m in glb_json(glb).get("materials", [])]
    mi = []
    for mats in body_mats.values():
        for m in mats:
            if m in index:
                mi.append(index[m])
                mi_virtual[m] = index[m]
    print(f"[2/4] 身体材质 JSON 待导 {len(mi)}")
    export(mi, RAW)

    # 3) 贴图名单:每件的全部配色 _D + 身体材质解析出的 _D
    want = {}  # 索引名 -> TEX 里文件名
    # 炫彩母材质的默认噪声/星星贴图,全时装共用一张
    for n, dstn in ((GLASS_NOISE, "glass_noise"), (GLASS_STAR, "glass_star"),
                    (SWATCH_MASK, "glass_swatch_mask")):
        if n in index:
            want[n] = dstn
    # 染料(色卡)= 宠物炫彩样式:隐藏炫彩自带噪声/星星贴图和参数,普通炫彩只有颜色对
    # (噪声/星星走母材质默认);有 fashion_glass_id 的用时装染料那套参数覆盖。
    # 衣服能不能用某个色卡取决于宠物有没有这个炫彩,所以隐藏炫彩带上 season_pet。
    bin_dir = os.path.join(ROOT, "parsed", "NRC", "Content", "ScriptC", "Data", "Bin",
                           "BinDataCompressed")

    def conf_rows(name):
        p = os.path.join(bin_dir, name + ".json")
        return json.load(open(p, encoding="utf-8")).get("RocoDataRows", {}) if os.path.exists(p) else {}

    def rgb3(vals):
        return [round(float(x), 4) for x in (vals or [])[:3]]

    def tname(path):
        return os.path.basename(path).split(".")[0]

    fashion = {}
    for r in conf_rows("FASHION_GLASS_CONF").values():
        fashion[r.get("id")] = (
            {p.get("fashion_tex_param_name"): p.get("fashion_tex_param_path") or ""
             for p in r.get("fashion_tex_param") or []},
            {p.get("fashion_color_param_name"): p.get("fashion_color_param_value") or []
             for p in r.get("fashion_color_param") or []},
            {p.get("fashion_param_name"): p.get("fashion_param_value")
             for p in r.get("fashion_param") or [] if p.get("fashion_param_value") is not None},
        )
    dyes = []
    for r in conf_rows("HIDDEN_GLASS_CONF").values():
        tp = {p.get("tex_param_name"): p.get("tex_param_path") or "" for p in r.get("tex_param") or []}
        cp = {p.get("color_param_name"): p.get("color_param_value") or [] for p in r.get("color_param") or []}
        np_ = {p.get("num_param_name"): p.get("num_param_value")
               for p in r.get("num_param") or [] if p.get("num_param_value") is not None}
        if r.get("fashion_glass_id") in fashion:
            ftp, fcp, fnp = fashion[r["fashion_glass_id"]]
            tp.update(ftp)
            cp.update(fcp)
            np_.update(fnp)
        noise, star = tname(tp.get("MainTex", "")), tname(tp.get("StarStickTex", ""))
        if noise not in index or star not in index:
            continue
        want[noise] = f"dye{r.get('id')}_noise"
        want[star] = f"dye{r.get('id')}_star"
        dyes.append({
            "key": f"h{r.get('id')}", "id": r.get("id"), "kind": "hidden",
            "name": re.sub(r"<[^>]*>", "", r.get("name") or "").strip(),
            "pets": r.get("season_pet") or [],
            "c1": rgb3(cp.get("RedChannel")), "c2": rgb3(cp.get("GreenChannel")),
            "stars": [rgb3(cp.get(f"StickRandomColor0{i}")) for i in range(1, 5)
                      if cp.get(f"StickRandomColor0{i}")],
            # 噪声/星星的平铺、流动速度、强度、保留多少原贴图细节:各样式一套(没写值的走母材质默认)
            "tiling": float(np_.get("MainTexTiling", 1.0)),
            "flowX": float(np_.get("MainTexFlowSpeedX", 0.0)),
            "flowY": float(np_.get("MainTexFlowSpeedY", 0.0)),
            "starTiling": float(np_.get("StarTiling", 2.0)),
            "starIntensity": float(np_.get("StarIntensity", 1.0)),
            "detail": float(np_.get("BaseColorDetail", 0.0)),
            "noise": f"tex/dye{r.get('id')}_noise.webp", "star": f"tex/dye{r.get('id')}_star.webp",
        })
    for r in conf_rows("COLOR_RANDOM_CONF").values():
        if not r.get("mat_color_1") or not r.get("mat_color_2"):
            continue
        dyes.append({
            "key": f"c{r.get('id')}", "id": r.get("id"), "kind": "common",
            "name": r.get("name") or "", "pets": [],
            "c1": rgb3(r.get("mat_color_1")), "c2": rgb3(r.get("mat_color_2")), "stars": [],
            "tiling": 1.0, "flowX": 0.1, "flowY": 0.1, "starTiling": 2.0, "starIntensity": 1.0,
            "detail": 0.0, "noise": "", "star": "",   # 空的表示走母材质默认贴图
        })
    # 套装 ↔ 羁绊宠物:衣服能用哪些隐藏炫彩,取决于羁绊宠物有没有
    bonds = {}
    for r in conf_rows("FASHION_BOND_CONF").values():
        for sid in r.get("suits_id") or []:
            bonds.setdefault(str(sid), []).extend(r.get("petbase_id") or [])
    print(f"染料 {len(dyes)} 套(隐藏 {sum(1 for d in dyes if d['kind'] == 'hidden')},"
          f"普通 {sum(1 for d in dyes if d['kind'] == 'common')}),羁绊套装 {len(bonds)} 套")
    body_pick = {}  # (gender, material) -> 索引名
    body_fm = {}    # (gender, material) -> FaceTex/阴影遮罩索引名
    body_face = {}  # (gender, material) -> 该脸材质的 diffuse 索引名
    for fd in folders:
        key = (fd["gender"], fd["code"], fd["item"])
        mats, ncw, layers, glassy = {}, 1, [], {}
        for p in blocks[key]:
            b = os.path.basename(p)[:-7]
            if not b.startswith("MI_"):
                continue
            # 炫彩变体:多带一张 GlassyMask(标出炫彩像素),不能当普通材质进 mats。
            # 基色 RedChannel/GreenChannel 有些单品不覆盖(继承母材质),那种只能配合染料用,照样要收
            if b.endswith("_Glassy"):
                gp = mi_props(os.path.join(RAW, p[:-7] + ".json"))
                mask = tex_param(gp, "GlassyMask")
                if mask in index:
                    g = {"mask": mask}
                    for key, pname in (("c1", "RedChannel"), ("c2", "GreenChannel")):
                        v = vec_rgb(gp, pname)
                        if v:
                            g[key] = v
                    glassy[b[:-len("_Glassy")]] = g
                    want[mask] = mask
                continue
            base, base_path = mi_base(os.path.join(RAW, p[:-7] + ".json"))
            base = hair_tex_alias.get(base_path, base)
            if not base or base not in index:
                continue
            mats[b] = base
            want[base] = base
            # MatID 分区上色:游戏用 RampMergeToBaseColor 按 MatID 把 ColorID/Ramp 行颜色并进 base
            props = mi_props(os.path.join(RAW, p[:-7] + ".json"))
            tid = tex_param(props, "MatID")
            if tid in index:
                colors = {}
                for r in range(1, 6):
                    hexv = vec_hex(props, f"ColorID{r + 1}")
                    if not hexv:
                        rid = sca_val(props, f"RampID{r + 1}")
                        hexv = ramp_hex(rid) if rid is not None else ""
                    if hexv:
                        colors[r] = hexv
                if colors:
                    layers.append((b, tid, colors))
                    want[tid] = tid
                    want.setdefault(RAMP, RAMP)
            # 配色位 = 去掉 _Im/_Outline 后缀后的末位数字(单品夹 id 末位恒为 1)
            stem = re.sub(r"_(Im|Outline)$", "", b)
            if stem[-1].isdigit():
                ncw = max(ncw, int(stem[-1]))
        fd["mats"], fd["ncw"], fd["layers"], fd["glassy"] = mats, ncw, layers, glassy
        if not mats:  # 材质 JSON 全缺时退回夹内约定
            for p in blocks[key]:
                if p.endswith("_D.uasset"):
                    name = hair_tex_alias.get(p, os.path.basename(p)[:-7])
                    want[name] = name
    for g, mats in body_mats.items():
        for m in mats:
            virt = mi_virtual.get(m) or index.get(m)
            jf = os.path.join(RAW, virt[:-7] + ".json") if virt else ""
            if not (m and os.path.exists(jf)):
                continue
            refs = [x for x in dict.fromkeys(re.findall(
                r"T_[A-Za-z0-9_]+", open(jf, encoding="utf-8", errors="replace").read())) if x in index]
            for r0 in refs:
                for cand in (r0 + "_D", r0, r0 + "_ID"):
                    if cand in index:
                        want[cand] = f"body_{g}_{cand}"
                        body_pick[(g, m)] = cand
                        break
                else:
                    continue
                break
            # 脸部阴影遮罩:FaceTex(FM) 的暗部对应眼窝/鼻影/嘴,卡通材质不带这些层次
            if "_Et_" in m:
                fm = tex_param(mi_props(jf), "FaceTex")
                if fm in index:
                    want[fm] = f"body_{g}_{fm}"
                    body_fm[(g, m)] = fm
                    body_face[(g, m)] = body_pick.get((g, m))
    # 清单全量递给 NrcUnpack:它按"产物 mtime < pak mtime"跳过未变项,
    # 我们再按 .raw 原图 mtime 决定重编哪些 webp(只挑缺失的导会漏掉老资源的变更)
    todo = [index[n] for n in want if n in index]
    print(f"[3/4] 贴图待导 {len(todo)}(唯一 {len(want)},未变项由 NrcUnpack 按 mtime 跳过)")
    export(todo, RAW)

    # 4) 本地转 webp + 写清单
    for n, dstn in want.items():
        dst = os.path.join(TEX, dstn + ".webp")
        if n in index and stale(dst, raw_png(index[n])):
            to_webp(raw_png(index[n]), dst)
    # 眼睛等贴图男女共用同一张,want 只能记一个目标名,这里按 (性别,材质) 再补一遍
    for (g, m), n in body_pick.items():
        dst = os.path.join(TEX, f"body_{g}_{n}.webp")
        if n in index and stale(dst, raw_png(index[n])):
            to_webp(raw_png(index[n]), dst)
    # 4.1) 脸部阴影:FaceTex(FM) 暗部(眼窝/鼻影/嘴)轻微压暗脸贴图,补回卡通材质丢掉的面部层次;
    # 从原始 png 重新合成,重复运行不会越来越黑
    for (g, m), fm in body_fm.items():
        n = body_face.get((g, m))
        src = raw_png(index[n]) if n in index else ""
        fmp = os.path.join(TEX, f"body_{g}_{fm}.webp")
        if not (src and os.path.exists(src) and os.path.exists(fmp)):
            continue
        im = Image.open(src).convert("RGB").resize((TEX_SIDE, TEX_SIDE), Image.LANCZOS)
        fmim = Image.open(fmp).convert("L").resize(im.size, Image.LANCZOS)
        px, fpx = im.load(), fmim.load()
        w, h = im.size
        for y in range(h):
            for x in range(w):
                l = fpx[x, y] / 255.0
                if l < 0.55:
                    k = 0.82 + 0.18 * (l / 0.55)   # 最暗处压 18%,0.55 以上保持原色
                    r, gg, b = px[x, y]
                    px[x, y] = (int(r * k), int(gg * k), int(b * k))
        im.save(os.path.join(TEX, f"body_{g}_{n}.webp"), "WEBP", quality=80, method=4)
    # 3.5) MatID 分区上色:region0 保留 base,region n 用 ColorID/Ramp 行颜色替换
    # 默认关:avatar 族 ColorID 根默认全白,合成会把正常 diffuse 的区域刷白(白块回归);
    # 显式写色的件才可能受益,需要时 WARDROBE_MATID=1 手动开。
    comp = 0
    if os.environ.get("WARDROBE_MATID") == "1":
        for fd in folders:
            for mi, tid, colors in fd.get("layers", []):
                base = fd["mats"].get(mi)
                idp = os.path.join(TEX, tid + ".webp")
                if not (base and os.path.exists(os.path.join(TEX, base + ".webp")) and os.path.exists(idp)):
                    continue
                b = Image.open(os.path.join(TEX, base + ".webp")).convert("RGB")
                idim = Image.open(idp).convert("RGB").resize(b.size, Image.NEAREST)
                bch = idim.split()[2]
                for r, hexv in colors.items():
                    mask = bch.point(lambda v, r=r: 255 if v == r else 0)
                    if mask.getextrema() == (0, 0):
                        continue
                    col = Image.new("RGB", b.size, tuple(int(hexv[i:i + 2], 16) for i in (0, 2, 4)))
                    b = Image.composite(col, b, mask)
                dst = os.path.join(TEX, base + "_C.webp")
                b.save(dst, "WEBP", quality=88, method=4)
                fd["mats"][mi] = base + "_C"
                comp += 1
    print(f"[3.5] MatID 分区合成 {comp} 个材质")

    items = []
    base_items = {}
    for fd in folders:
        glb = os.path.join(MESH, fd["skm"] + ".glb")
        if not os.path.exists(glb):
            continue
        paths = blocks[(fd["gender"], fd["code"], fd["item"])]
        names = list(dict.fromkeys(hair_tex_alias.get(p, os.path.basename(p)[:-7])
                                  for p in sorted(paths, key=os.path.basename) if p.endswith("_D.uasset")))
        tex, sat, masked = [], [], []
        for n in names:
            p = os.path.join(TEX, n + ".webp")
            if os.path.exists(p):
                tex.append(f"tex/{n}.webp")
                sat.append(sat_of(p))
                if mask_like(p):
                    masked.append(f"tex/{n}.webp")
        if masked:  # 遮罩包/坏解码不能当 diffuse,从权威映射里也剔掉(含合成后的 _C 名),前端渲染成中性灰
            mk = set(masked)
            fd["mats"] = {k: v for k, v in fd.get("mats", {}).items()
                          if f"tex/{v[:-2] if v.endswith('_C') else v}.webp" not in mk}
        nm, tn = conf.get(fd["item"], ("", ""))
        mi = f"MI_{fd['gender']}_{fd['code']}_{fd['item']}"
        base = fd["mats"].get(mi, "").removesuffix("_C")
        original_tex = f"tex/{base}.webp"
        # 低饱和度的原色可能本来就是白色，只有找不到编号对应材质时才按饱和度回退。
        default = tex.index(original_tex) if original_tex in tex else (
            0 if sat and sat[0] > 0.05 else max(range(len(sat)), key=sat.__getitem__, default=0))
        yb, bb = glb_bounds(glb)
        item = {
            "id": f"{fd['gender']}_{fd['code']}_{fd['item']}",
            "name": nm or f"{CODE2TYPE[fd['code']]} {fd['item']}",
            "gender": fd["gender"], "code": fd["code"],
            "type": tn or CODE2TYPE[fd["code"]],
            "glb": f"mesh/{fd['skm']}.glb", "y": yb, "bb": bb,
            "tex": tex, "sat": sat, "masked": masked,
            "mats": {mi: f"tex/{n}.webp" for mi, n in fd.get("mats", {}).items()
                     if os.path.exists(os.path.join(TEX, n + ".webp"))},
            "ncw": fd.get("ncw", 1),
            "default": default,
        }
        if fd["skm"].startswith("SM_"):
            item["static"] = True   # 静态网格(无骨骼),前端按插槽件摆放
        gl = {}
        for mi, g in (fd.get("glassy") or {}).items():
            if not os.path.exists(os.path.join(TEX, g["mask"] + ".webp")):
                continue
            e = {"mask": f"tex/{g['mask']}.webp"}
            for k in ("c1", "c2"):   # 单品没覆盖基色的不带,前端配合染料用
                if g.get(k):
                    e[k] = g[k]
            gl[mi] = e
        if gl:
            item["glassy"] = gl   # 材质名 -> 炫彩遮罩(+可选的两个基色)
        # 绕自身中心建模的件(HEADWEAR_TYPE_CONF.HeadWearType 非 0):把包围盒下沿抬到帽檐高度。
        # 不只 SM_:朔夜伊芙的头饰是 SKM_ 但同样没有共享骨架(自带 Bone_TouShi_* 骨链),
        # 前端走的是同一条头骨矩阵路径,不补就挂在脖子上。表里 SKM 侧非 0 的只有这 2 条。
        if hw_type.get(fd["skm"], 0) and bb:
            item["hx"] = round(HEAD_BRIM_X - bb[0], 3)
        base_items[(fd["gender"], fd["item"])] = item
        if fd["code"] == "Hr":
            continue   # 发型夹只当模板,按套装引用的沙龙发型单独建件(名字/默认配色来自配置)
        items.append(item)
    # 换色变体件:复用基础夹的 glb/贴图,默认配色取编号里的配色位
    # (8 位编号看末位;10 位编号看倒数第 4~3 位,如 1070020101 -> 1070020201)
    seen = {it["id"] for it in items}

    # 套装发型:把 lv_up_closet 的"发型发色"(type 11 -> SALON_ITEM_CONF)落到 Hr 夹;
    # 同一发型夹 + 配色位复用一件,默认配色取 icon 末两位(游戏里该印象指定的发色)
    def salon_for(g, sid):
        r = salon.get(str(sid))
        for _ in range(3):
            if not r:
                return None
            if f"PC{r.get('gender')}" == g:
                return r
            r = salon.get(str(r.get("switch_id")))
        return None

    hair_items, hair_by_key = {}, {}
    nhr = 0
    for s in suits:
        g = s["gender"]
        for e in s["lv"]:
            if e.get("lv_item_type") != 11:
                continue
            sr = salon_for(g, e.get("lv_item_id"))
            if not sr or sr.get("type") != 1:
                continue
            q = re.search(r"Icon/(\d+)", str(sr.get("icon") or ""))
            fid = hair_folder(g, q.group(1)) if q else None
            src = base_items.get((g, fid)) if fid else None
            if not src:
                continue
            cw = max(0, min(int(q.group(1)[-2:]) - 1, len(src["tex"]) - 1))
            hid = hair_by_key.get((g, fid, cw))
            if not hid:
                hid = f"{g}_Hr_{sr.get('id')}"
                if hid not in seen:
                    hi = dict(src)
                    hi["id"], hi["name"], hi["type"], hi["default"] = (
                        hid, sr.get("name") or src["name"], "发型", cw)
                    items.append(hi)
                    seen.add(hid)
                    nhr += 1
                hair_by_key[(g, fid, cw)] = hid
            hair_items[(g, str(sr.get("id")))] = hid
            hair_items[(g, str(e.get("lv_item_id")))] = hid
    print(f"套装发型 {nhr} 件")

    nv = 0
    for (g, iid), (code, fid) in sorted(variant_need.items()):
        src = base_items.get((g, fid))
        if not src:
            continue
        vid = f"{g}_{code}_{iid}"
        if vid in seen:
            continue
        nm2, tn2 = conf.get(iid, ("", ""))
        vi = dict(src)
        vi["id"] = vid
        vi["name"] = nm2 or src["name"]
        vi["type"] = tn2 or src["type"]
        cw = int(iid[-4:-2]) if len(iid) >= 10 else int(iid[-1])
        vi["default"] = max(0, min(cw - 1, len(vi["tex"]) - 1)) if vi["tex"] else 0
        items.append(vi)
        seen.add(vid)
        nv += 1
    print(f"变体件 {nv} 个")
    # 套装补挂同名饰品:游戏套装表没把面饰/口罩这些配饰算进 item_id(如霹雳迪迪的眼镜),
    # 但它们名字里带同一套装名,按名字补进对应套装;异色套装沿用基础套装的同名配饰
    extra_by = {}
    for it in items:
        nm = it.get("name") or ""
        if "-" not in nm:
            continue
        extra_by.setdefault((nm.split("-", 1)[1], it["gender"]), []).append(it["id"])
    nadd = 0
    code_of = {it["id"]: it["code"] for it in items}
    by_id = {it["id"]: it for it in items}
    # 先按配置 lv_up_closet 精确补:发型(type 11)和面饰/口罩等(type 10,FASHION_ITEM_CONF.id 就是夹编号);
    # 发型放最前,套装同时带头套/玩偶服时让后者覆盖发型(equipSuit 按清单顺序应用互斥)
    ncfg = 0
    for s in suits:
        g = s["gender"]
        used = {code_of.get(i) for i in s["items"]}
        hairs, extras = [], []
        for e in s["lv"]:
            t = e.get("lv_item_type")
            if t == 11:
                hid = hair_items.get((g, str(e.get("lv_item_id"))))
                if hid and "Hr" not in used:
                    hairs.append(hid)
                    used.add("Hr")
            elif t == 10:
                iid = str(e.get("lv_item_id"))
                key = (g, iid)
                if key not in folder_code:
                    continue
                aid = f"{g}_{folder_code[key]}_{iid}"
                it = by_id.get(aid)
                if it and it["code"] not in used:
                    extras.append(aid)
                    used.add(it["code"])
        if hairs or extras:
            s["items"] = hairs + s["items"] + extras
            s["total"] = len(s["items"])
            ncfg += len(hairs) + len(extras)
    print(f"套装配置补挂 {ncfg} 件(发型/面饰)")
    # 发型先穿，后穿的头套仍按装备互斥规则覆盖它。
    suit_parts = {(s["gender"], s["id"]): {code_of.get(i): i for i in s["items"]} for s in suits}
    nhi = nfi = 0
    for s in suits:
        original = suit_parts.get((s["gender"], s.pop("original_id")), {})
        hid = original.get("Hr")
        if hid and hid not in s["items"]:
            s["items"] = [hid] + [i for i in s["items"] if code_of.get(i) != "Hr"]
            s["total"] = len(s["items"])
            nhi += 1
        fid = original.get("Fi")
        if fid and "Fi" not in suit_parts[(s["gender"], s["id"])]:
            s["items"].append(fid)
            s["total"] = len(s["items"])
            nfi += 1
    print(f"异色套装沿用原版发型 {nhi} 套、面饰 {nfi} 套")
    for s in suits:
        key = s["name"][2:] if s["name"].startswith("异色") else s["name"]
        used = {code_of.get(i) for i in s["items"]}
        # 每个部位只补一件:异色套装借基础同名配饰时,不会把基础套装的整套件再塞一遍
        add = [i for i in extra_by.get((key, s["gender"]), []) if code_of.get(i) not in used]
        if add:
            s["items"].extend(add)
            s["total"] = len(s["items"])
            nadd += len(add)
    print(f"套装补挂同名饰品 {nadd} 件")
    for s in suits:
        s.pop("lv")
    body = {}
    for g, mats in body_mats.items():
        textures = {}
        for m in mats:
            n = body_pick.get((g, m))
            if n and os.path.exists(os.path.join(TEX, f"body_{g}_{n}.webp")):
                textures[m] = f"tex/body_{g}_{n}.webp"
        body[g] = {"glb": f"mesh/SKM_{g}.glb", "textures": textures}
        print(f"身体 {g}: 材质 {len(mats)},贴图 {len(textures)}")
    glass = {}
    for key, dstn in (("noise", "glass_noise"), ("star", "glass_star")):
        if os.path.exists(os.path.join(TEX, dstn + ".webp")):
            glass[key] = f"tex/{dstn}.webp"
    for d in dyes:
        for key, dstn in (("noise", f"dye{d['id']}_noise"), ("star", f"dye{d['id']}_star")):
            if os.path.exists(os.path.join(TEX, dstn + ".webp")):
                d[key] = f"tex/{dstn}.webp"
        if not d["noise"] or not d["star"]:   # 普通炫彩没有自己的贴图,走母材质默认
            d["noise"], d["star"] = glass.get("noise", ""), glass.get("star", "")
    # 隐藏炫彩的成品色卡:图集精灵按 BakedSourceUV 裁出来,直接给前端当色卡图用
    export([TILE_ATLAS] + [TILE_DIR + n + ".uasset" for n in TILE_SPRITES.values()], RAW)
    for d in dyes:
        n = TILE_SPRITES.get(d["id"]) if d["kind"] == "hidden" else None
        if not n:
            continue
        dst = os.path.join(TEX, f"dye{d['id']}_tile.webp")
        if crop_sprite(os.path.join(RAW, TILE_DIR + n + ".json"), dst):
            d["tile"] = f"tex/dye{d['id']}_tile.webp"
    if os.path.exists(os.path.join(TEX, "glass_swatch_mask.webp")):
        glass["mask"] = "tex/glass_swatch_mask.webp"
    print(f"炫彩: 单品 {sum(1 for it in items if it.get('glassy'))} 件,共用贴图 {list(glass)},染料 {len(dyes)} 套")
    with open(MANIFEST, "w", encoding="utf-8") as f:
        json.dump({"items": items, "body": body, "suits": suits, "glass": glass, "dyes": dyes,
                   "bonds": bonds,
                   "slots": [{"code": c, "type": t} for c, t in CODE2TYPE.items()]},
                  f, ensure_ascii=False)
    print(f"[4/4] -> {MANIFEST}({len(items)} 件)")


if __name__ == "__main__":
    main()

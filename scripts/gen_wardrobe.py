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
PAKS = r"E:\WeGameApps\rail_apps\洛克王国：世界(2002304)\Win64\NRC\Content\Paks"
AES = "0x34254D23E47299B3B7F6C4CFDE9BD0688703446D9D8F37B2EBDDDE5B06ED5ADF"
UNPACK = os.path.join(ROOT, "NrcUnpack", "bin", "Release", "net10.0", "NrcUnpack.exe")
OUT = os.path.join(ROOT, "RocoTools", "public", "wardrobe")
MESH = os.path.join(OUT, "mesh")
TEX = os.path.join(OUT, "tex")
RAW = os.path.join(OUT, ".raw")
MANIFEST = os.path.join(ROOT, "RocoTools", "src", "assets", "data", "wardrobe.json")
LIST_CACHE = os.path.join(OUT, ".avatar_list.txt")
INDEX_CACHE = os.path.join(OUT, ".index.txt")
FORCE = "--force" in sys.argv[1:]

HUMAN = "NRC/Content/ArtRes/AnimSequence/Human/PC"
CODE2TYPE = {"Cup": "上衣", "Ps": "下装", "Se": "鞋子", "So": "袜子", "Bg": "背包",
             "Ge": "手饰", "Ht": "帽子", "Hi": "头饰", "Hg": "头套", "Hp": "头套",
             "Ms": "口罩", "Fi": "面饰", "Wh": "玩偶服"}
TEX_SIDE = 512
RAMP = "T_AllDebugRamp"
RAMP_PATH = "NRC/Content/ArtRes/AnimSequence/Human/CommonTex/CommonRampTex/T_AllDebugRamp.uasset"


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


def to_webp(src, dst):
    Image.open(src).convert("RGBA").resize((TEX_SIDE, TEX_SIDE), Image.LANCZOS).save(
        dst, "WEBP", quality=80, method=4)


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
    """MI 属性 JSON 里 TextureParameterValues 的 BaseTex = 权威 diffuse 贴图名。"""
    try:
        d = json.load(open(jf, encoding="utf-8", errors="replace"))
    except Exception:
        return ""
    for o in (d if isinstance(d, list) else [d]):
        for t in ((o or {}).get("Properties") or {}).get("TextureParameterValues") or []:
            if t.get("ParameterInfo", {}).get("Name") == "BaseTex":
                pv = t.get("ParameterValue") or {}
                raw = pv.get("ObjectName") or ""
                q = re.search(r"'([^']+)'", raw)          # Texture2D'/Game/.../T_x.T_x' 形式
                nm = (q.group(1) if q else raw).split("/")[-1].split(".")[0]
                if nm:
                    return nm
    return ""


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
    folders, blocks = [], {}
    lines = [l.split("\t")[0] for l in listing.splitlines()]
    # 两遍:路径排序里 Mat/ 在 SKM_ 前面,单遍扫描时夹子还没登记,Mat 行会被丢掉
    for path in lines:
        m = re.search(r"(PC[12])/Avatar/([A-Za-z]+)/(\d+)/(SKM_[A-Za-z0-9_]+)\.uasset", path)
        if m and m.group(2) in CODE2TYPE:
            key = (m.group(1), m.group(2), m.group(3))
            if key not in blocks:
                blocks[key] = []
                folders.append({"gender": key[0], "code": key[1], "item": key[2],
                                "skm": m.group(4), "path": path})
    for path in lines:
        m = re.search(r"(PC[12])/Avatar/([A-Za-z]+)/(\d+)/(.+)\.uasset", path)
        if not m:
            continue
        key = (m.group(1), m.group(2), m.group(3))
        if key in blocks and (m.group(4).startswith("Tex/") or m.group(4).startswith("Mat/")):
            blocks[key].append(path)
    print(f"服装 {len(folders)} 件")

    index = {}
    for line in cached(INDEX_CACHE, lambda: unpack("--no-exclude", "--list",
                                                   "--filter", "NRC/Content/ArtRes")).splitlines():
        p = line.split("\t")[0].strip()
        if p.endswith(".uasset"):
            index.setdefault(os.path.basename(p)[:-7], p)
    print(f"索引 {len(index)} 个资产")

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

    # 套装:FASHION_SUITS_CONF.item_id 就是 FASHION_ITEM_CONF.id(=Avatar 夹编号),按性别拼清单 id
    folder_code = {(fd["gender"], fd["item"]): fd["code"] for fd in folders}
    suits = []
    suitp = os.path.join(ROOT, "parsed", "NRC", "Content", "ScriptC", "Data", "Bin",
                         "BinDataCompressed", "FASHION_SUITS_CONF.json")
    if os.path.exists(suitp):
        for r in json.load(open(suitp, encoding="utf-8")).get("RocoDataRows", {}).values():
            g = f"PC{r.get('gender')}"
            ids = [f"{g}_{folder_code[(g, str(i))]}_{i}"
                   for i in (r.get("item_id") or []) if (g, str(i)) in folder_code]
            if len(ids) >= 2:
                suits.append({"id": r.get("id"), "name": r.get("name") or f"套装{r.get('id')}",
                              "gender": g, "items": ids,
                              "total": len(r.get("item_id") or [])})
    print(f"套装 {len(suits)} 套(至少 2 件有网格)")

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
    mi_all = [p for fd in folders for p in blocks[(fd["gender"], fd["code"], fd["item"])]
              if "/Mat/MI_" in p and (FORCE or not os.path.exists(os.path.join(RAW, p[:-7] + ".json")))]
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
            if m in index and (FORCE or not os.path.exists(os.path.join(RAW, index[m][:-7] + ".json"))):
                mi.append(index[m])
                mi_virtual[m] = index[m]
    print(f"[2/4] 身体材质 JSON 待导 {len(mi)}")
    export(mi, RAW)

    # 3) 贴图名单:每件的全部配色 _D + 身体材质解析出的 _D
    want = {}  # 索引名 -> TEX 里文件名
    body_pick = {}  # (gender, material) -> 索引名
    for fd in folders:
        key = (fd["gender"], fd["code"], fd["item"])
        mats, ncw, layers = {}, 1, []
        for p in blocks[key]:
            b = os.path.basename(p)[:-7]
            if not b.startswith("MI_"):
                continue
            base = mi_base(os.path.join(RAW, p[:-7] + ".json"))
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
        fd["mats"], fd["ncw"], fd["layers"] = mats, ncw, layers
        if not mats:  # 材质 JSON 全缺时退回夹内约定
            for p in blocks[key]:
                b = os.path.basename(p)
                if b.endswith("_D.uasset"):
                    want[b[:-7]] = b[:-7]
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
    todo = [index[n] for n in want
            if n in index and (FORCE or not os.path.exists(os.path.join(TEX, want[n] + ".webp")))]
    print(f"[3/4] 贴图待导 {len(todo)}(唯一 {len(want)})")
    export(todo, RAW)

    # 4) 本地转 webp + 写清单
    for n, dstn in want.items():
        dst = os.path.join(TEX, dstn + ".webp")
        if n in index and not os.path.exists(dst):
            png = raw_png(index[n])
            if os.path.exists(png):
                to_webp(png, dst)
    # 眼睛等贴图男女共用同一张,want 只能记一个目标名,这里按 (性别,材质) 再补一遍
    for (g, m), n in body_pick.items():
        dst = os.path.join(TEX, f"body_{g}_{n}.webp")
        if n in index and not os.path.exists(dst):
            png = raw_png(index[n])
            if os.path.exists(png):
                to_webp(png, dst)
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
    for fd in folders:
        glb = os.path.join(MESH, fd["skm"] + ".glb")
        if not os.path.exists(glb):
            continue
        names = sorted({os.path.basename(p)[:-7]
                        for p in blocks[(fd["gender"], fd["code"], fd["item"])]
                        if os.path.basename(p).endswith("_D.uasset")})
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
        yb, bb = glb_bounds(glb)
        items.append({
            "id": f"{fd['gender']}_{fd['code']}_{fd['item']}",
            "name": nm or f"{CODE2TYPE[fd['code']]} {fd['item']}",
            "gender": fd["gender"], "code": fd["code"],
            "type": tn or CODE2TYPE[fd["code"]],
            "glb": f"mesh/{fd['skm']}.glb", "y": yb, "bb": bb,
            "tex": tex, "sat": sat, "masked": masked,
            "mats": {mi: f"tex/{n}.webp" for mi, n in fd.get("mats", {}).items()
                     if os.path.exists(os.path.join(TEX, n + ".webp"))},
            "ncw": fd.get("ncw", 1),
            # 默认配色用 1 号(游戏内默认);1 号是白模时才退到最艳那套
            "default": 0 if sat and sat[0] > 0.05 else (max(range(len(sat)), key=lambda i: sat[i]) if sat else 0),
        })
    body = {}
    for g, mats in body_mats.items():
        textures = {}
        for m in mats:
            n = body_pick.get((g, m))
            if n and os.path.exists(os.path.join(TEX, f"body_{g}_{n}.webp")):
                textures[m] = f"tex/body_{g}_{n}.webp"
        body[g] = {"glb": f"mesh/SKM_{g}.glb", "textures": textures}
        print(f"身体 {g}: 材质 {len(mats)},贴图 {len(textures)}")
    with open(MANIFEST, "w", encoding="utf-8") as f:
        json.dump({"items": items, "body": body, "suits": suits,
                   "slots": [{"code": c, "type": t} for c, t in CODE2TYPE.items()]},
                  f, ensure_ascii=False)
    print(f"[4/4] -> {MANIFEST}({len(items)} 件)")


if __name__ == "__main__":
    main()

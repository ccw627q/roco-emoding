"""把主工程 embed 的宠物 webp 同步成 RocoTools 的 png 图标(独立静态资源,仓库内无其它脚本产出)。

RocoTools 自带 src/assets/data/pets.json,其 JL_res(全身大图)与 JL_small_res(小头像)按
**原始解包文件名**(老宠 `JL_xxx`、新宠 `img_xxx_001_Res`)引用贴图;RocoTools 前端
icons.js 拼成 `icons/pets256/<名>.png` 与 `icons/pets/<名>.png`。游戏更新新增精灵后,
这套 png 不会自动跟上(命名也从 JL_* 变成 img_*_Res),于是新精灵卡片空白。

本脚本按 pets.json 的名字,从主工程已 embed 的 webp 转 png 补进 RocoTools/public/icons:
  - pets256/<名>.png  ← img/Pet256/<名>.webp(回退 Pet1024/<名>、去 JL_ 前缀)
  - pets/<名>.png     ← img/HeadIcon/<petbase_id>.webp(小头像按 id 取)
webp 转码确定性,默认跳过已存在;--force 强制重编。

前置:先跑 scripts/gen_images.py 让主工程 img/ 有对应 webp。
运行(任意目录均可,自动锚定仓库根;需 pillow):
    uv run python scripts/gen_rocotools_icons.py [--force]
"""
import json
import os
import sys
from collections import OrderedDict

from PIL import Image

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
FORCE = "--force" in sys.argv[1:]
IMG = os.path.join(ROOT, "internal", "gamedata", "data", "img")
PETS_JSON = os.path.join(ROOT, "RocoTools", "src", "assets", "data", "pets.json")
OUT = os.path.join(ROOT, "RocoTools", "public", "icons")


def texname(ref: str) -> str:
    """Texture2D'/Game/.../Pet256/JL_miaomiao.JL_miaomiao' 或裸名 -> 原始文件名(不含扩展)。"""
    if not ref:
        return ""
    seg = ref.split("/")[-1]
    return seg.split(".")[0]


def strip_jl(name: str) -> str:
    return name[3:] if name.startswith("JL_") else name


def src256(name: str) -> str:
    """全身大图源:Pet256 优先,再 Pet1024;兼容去 JL_ 前缀的主工程命名。"""
    for cand in (
        os.path.join(IMG, "Pet256", name + ".webp"),
        os.path.join(IMG, "Pet1024", name + ".webp"),
        os.path.join(IMG, "Pet256", strip_jl(name) + ".webp"),
        os.path.join(IMG, "Pet1024", strip_jl(name) + ".webp"),
    ):
        if os.path.exists(cand):
            return cand
    return ""


def convert(src: str, dst: str) -> None:
    Image.open(src).convert("RGBA").save(dst, "PNG")


def main() -> None:
    if not os.path.exists(PETS_JSON):
        sys.exit(f"缺 RocoTools 数据: {PETS_JSON}")
    if not os.path.isdir(IMG):
        sys.exit(f"缺主工程图片目录: {IMG}\n请先跑 scripts/gen_images.py。")
    with open(PETS_JSON, encoding="utf-8") as f:
        pets = json.load(f)

    big = OrderedDict()    # 大图名 -> 首个引用它的 pet(去重保序)
    small = OrderedDict()  # 小图名 -> petbase_id
    for p in pets:
        b = texname(p.get("JL_res"))
        if b:
            big.setdefault(b, p["id"])
        s = texname(p.get("JL_small_res"))
        if s:
            small.setdefault(s, p["id"])

    os.makedirs(os.path.join(OUT, "pets256"), exist_ok=True)
    os.makedirs(os.path.join(OUT, "pets"), exist_ok=True)

    def run(items, group, resolver):
        added = kept = miss = 0
        missing = []
        for name, key in items.items():
            dst = os.path.join(OUT, group, name + ".png")
            if os.path.exists(dst) and not FORCE:
                kept += 1
                continue
            src = resolver(name, key)
            if not src:
                miss += 1
                missing.append(name)
                continue
            convert(src, dst)
            added += 1
        print(f"  {group:8} 新增 {added:3}  已存在 {kept:3}  缺源 {miss:3}  (唯一 {len(items)})")
        if missing:
            print("    缺源示例:", ",".join(missing[:12]))

    run(big, "pets256", lambda n, _id: src256(n))
    run(small, "pets", lambda n, pid: os.path.join(IMG, "HeadIcon", str(pid) + ".webp")
        if os.path.exists(os.path.join(IMG, "HeadIcon", str(pid) + ".webp")) else "")
    print(f"-> {OUT}(--force 可强制重编)")


if __name__ == "__main__":
    main()

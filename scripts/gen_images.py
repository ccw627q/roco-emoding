"""把解包出的宠物图标 PNG 转成 webp,落到 internal/gamedata/data/img/(编译期 embed)。

只转**索引(names.json 的 images)实际引用到**且**源里存在**的文件:
- 已上线宠物才有美术资源;未上线条目(如占位的圣草帝魔)源里没有 PNG,自动跳过。
- 仅收录 embed 选定的尺寸:HeadIcon(小头像)/ BigHeadIcon256(大头像)/ Pet256(全身缩略);
  35MB 的 Pet1024 全身大图暂不 embed(详见 docs/data.md),需要时把它加进 DIRS 即可。

webp 转码是确定性的(同一 libwebp 版本下同源字节一致),故**默认跳过已存在的 webp**:
常规重跑零改动,游戏更新只为新增宠编码,避免 libwebp 版本漂移时全量 diff(见 docs/data.md)。
要强制重编(如换了 quality)用 --force。pillow 版本经 pyproject 钉死以稳住 libwebp。

前置:scripts/unpack.sh 全量解包(纹理已导出为 PNG)。
默认源目录见下方 SRC(可用环境变量 ROCOM_PARSED 覆盖解包根)。运行(需 uv 管理的 pillow):
    uv run python scripts/gen_images.py [PNG源根目录] [--force]
"""
import json
import os
import sys

from PIL import Image

FORCE = "--force" in sys.argv[1:]
_pos = [a for a in sys.argv[1:] if not a.startswith("-")]
# 默认取解包目录的 Common/Icon 根;PNG 与游戏内 uasset 同名同目录,只是扩展名不同。
PARSED = os.environ.get("ROCOM_PARSED", r"E:\emoding\parsed")
SRC = _pos[0] if _pos else os.path.join(
    PARSED, "NRC", "Content", "NewRoco", "Modules", "System", "Common", "Icon")
NAMES = "internal/gamedata/data/names.json"
OUT = "internal/gamedata/data/img"
QUALITY = 90  # webp 有损质量;UI 图标够用且体积远小于 PNG

# embed 选定的尺寸:索引字段 -> (源/目标子目录, 文件名前缀)。
# 异色变体 sh/sb/sps 与普通版同目录(文件名形如 3010_1 / JL_emoding_yise),仅有专属异色图的宠物才有。
DIRS = {
    "h": ("HeadIcon", ""),
    "b": ("BigHeadIcon256", ""),
    "ps": ("Pet256", "JL_"),
    "sh": ("HeadIcon", ""),
    "sb": ("BigHeadIcon256", ""),
    "sps": ("Pet256", "JL_"),
}


def main():
    with open(NAMES, encoding="utf-8") as f:
        images = json.load(f)["images"]

    # 索引引用到的唯一文件:{(子目录, 文件名)}
    # ps/sps 老宠物 JL_res 为 JL_xxx(names.json 已剥 JL_ 前缀,故加回),
    # 新宠物资源名为 img_xxx(本身不带 JL_,加前缀反而找不到) → 加前缀不存在时回退原样。
    need = set()
    for e in images.values():
        for field, (sub, prefix) in DIRS.items():
            if field not in e:
                continue
            if prefix:
                cand = prefix + e[field]
                raw = os.path.join(SRC, sub, e[field] + ".png")
                if not os.path.exists(os.path.join(SRC, sub, cand + ".png")) and os.path.exists(raw):
                    need.add((sub, e[field]))
                    continue
                need.add((sub, cand))
            else:
                need.add((sub, e[field]))

    # 玩家内置头像(名片可换,CARD_ICON_CONF):数字 id 复用宠物 HeadIcon,
    # img_*/grassmagician_*/img_heying_* 等特殊贴图与宠物头像同目录,一并转 webp。
    ci = os.path.join(PARSED, "NRC", "Content", "ScriptC", "Data", "Bin",
                      "BinDataCompressed", "CARD_ICON_CONF.json")
    if os.path.exists(ci):
        with open(ci, encoding="utf-8") as f:
            for r in json.load(f)["RocoDataRows"].values():
                p = r.get("icon_resource_path") or ""
                if p:
                    need.add(("HeadIcon", p))

    if not os.path.isdir(SRC):
        sys.exit(f"源目录不存在: {SRC}\n请先跑 scripts/unpack.sh 解包,或传源目录/设 ROCOM_PARSED。")

    done = {sub: 0 for sub, _ in DIRS.values()}   # 本次新转
    kept = {sub: 0 for sub, _ in DIRS.values()}   # 已存在,跳过(默认;--force 重编)
    miss = {sub: 0 for sub, _ in DIRS.values()}   # 源缺失(多为未上线)
    for sub, name in sorted(need):
        dst = os.path.join(OUT, sub, name + ".webp")
        if os.path.exists(dst) and not FORCE:
            kept[sub] += 1
            continue
        src = os.path.join(SRC, sub, name + ".png")
        if not os.path.exists(src) and sub == "HeadIcon":
            # 部分活动/限定名片头像(如 img_1032/img_1036/img_1041/img_heying_2)不在 HeadIcon,
            # 而放在同级 Item190 / BagItem 目录,按清晰度优先回退查找。
            for fb in ("Item190", "BagItem"):
                cand = os.path.join(SRC, fb, name + ".png")
                if os.path.exists(cand):
                    src = cand
                    break
        if not os.path.exists(src):
            miss[sub] += 1
            continue
        os.makedirs(os.path.dirname(dst), exist_ok=True)
        with Image.open(src) as im:
            im.save(dst, "WEBP", quality=QUALITY, method=4)
        done[sub] += 1

    for sub in done:
        print(f"  {sub}: 新转 {done[sub]}  已存在跳过 {kept[sub]}  源缺失/未上线 {miss[sub]}")
    print(f"-> {OUT}  本次新增 {sum(done.values())},已有 {sum(kept.values())}（--force 可强制重编）")
    if sum(done.values()) + sum(kept.values()) == 0:
        sys.exit("未产出任何 webp:确认源目录是 PNG 导出(不是 .uasset)。")


if __name__ == "__main__":
    main()

"""从解包 FASHION_*_CONF 生成 RocoTools 时装数据 src/assets/data/fashion.json。

数据源(解包 Bin):
  - FASHION_SUITS_CONF  套装:id/name/gender/grade_name/suit_grade/flavor_text/item_id/display_suit
  - FASHION_ITEM_CONF   单品:id/name/type_name/gender/suits_id/item_quality/display_item
  - FASHION_TAB_CONF    分类页签:id/icon/rank_value(use_FashionLabelType)
只收 display 为真的展示项(隐藏/占位/未上线不导出)。图标是 Appearance 贴图,当前未导出,
故本 json 不带图标(前端按名展示);需要图标时另做 Appearance/Raw 抽取。

前置:scripts/unpack.sh + bin2json.py 已产出 Bin JSON。
运行(任意目录,自动锚定仓库根):
    uv run python scripts/gen_fashion.py
"""
import json
import os
import re

from PIL import Image

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
PARSED = os.environ.get("ROCOM_PARSED", r"E:\rocom-capture\parsed")
BIN_DIR = os.path.join(PARSED, "NRC", "Content", "ScriptC", "Data", "Bin", "BinDataCompressed")
APPEAR = os.path.join(PARSED, "NRC", "Content", "NewRoco", "Modules", "System", "Appearance", "Raw")
OUT = os.path.join(ROOT, "RocoTools", "src", "assets", "data", "fashion.json")
ICON_OUT = os.path.join(ROOT, "RocoTools", "public", "icons", "fashion")
FORCE = "--force" in __import__("sys").argv[1:]


def rows(table):
    with open(os.path.join(BIN_DIR, table + ".json"), encoding="utf-8") as f:
        return json.load(f)["RocoDataRows"]


def texname(ref):
    if not isinstance(ref, str):
        return ""
    return ref.split("/")[-1].split(".")[0]


def copy_icon(src_dir, name, dst_name, max_side):
    """把 Appearance/Raw/<src_dir>/<name>.png 缩放为 fashion/<dst_name>.png(幂等,--force 重编)。"""
    if not name:
        return False
    dst = os.path.join(ICON_OUT, dst_name + ".png")
    if os.path.exists(dst) and not FORCE:
        return True
    src = os.path.join(APPEAR, src_dir, name + ".png")
    if not os.path.exists(src):
        return False
    im = Image.open(src).convert("RGBA")
    im.thumbnail((max_side, max_side))
    im.save(dst, "PNG", optimize=True)
    return True


def truthy(v):
    return v in (True, 1, "1")


def suit_dates(suits, suit_rows, orig):
    """套装上新日期:FASHION_SUITS_CONF 本身没有日期列,用 NORMAL_SHOP_CONF.enable_time 反查。

    两条命中路径:货架 item_id == 套装 id,或 == 礼包 id(FASHION_PACKAGE_CONF,套装 package_id)。
    前者必须校验 goods_name 含套装名——奖励类货架的 item_id 是小数字(如 洛克贝=1),
    会和早期套装 id 撞号,不校验就会给套装挂上集市兑奖的日期。
    复刻/补购会有多个窗口,取最早一次 = 首次上新。
    异色套装(suits_original_id 指向本色套装)自己不单独上架,继承本色日期。
    """
    pkg_ids = {int(k) for k in rows("FASHION_PACKAGE_CONF")}
    best = {}

    def take(suit_id, start):
        day = start[:10]
        cur = best.get(suit_id)
        if cur is None or day < cur:
            best[suit_id] = day

    for r in rows("NORMAL_SHOP_CONF").values():
        start = r.get("enable_time")
        if not start:
            continue
        iid = r.get("item_id")
        s = suits.get(iid)
        if s and s["name"] and s["name"] in (r.get("goods_name") or ""):
            take(iid, start)
        elif iid in pkg_ids:
            pid = suit_rows.get(iid)
            if pid:
                for sid in pid:
                    take(sid, start)
    for sid, base in orig.items():
        if sid not in best and base in best:
            best[sid] = best[base]
    return best


def main():
    suits_out = []
    item_count = {}
    for r in rows("FASHION_ITEM_CONF").values():
        sid = str(r.get("suits_id") or "")
        item_count[sid] = item_count.get(sid, 0) + 1

    by_id = {}
    suit_rows = {}  # package_id -> [套装 id]
    for r in rows("FASHION_SUITS_CONF").values():
        if not truthy(r.get("display_suit", 1)):
            continue
        by_id[r["id"]] = r
        pid = r.get("package_id")
        if pid:
            suit_rows.setdefault(pid, []).append(r["id"])

    for r in by_id.values():
        suits_out.append({
            "id": r["id"],
            "name": r.get("name", ""),
            "gender": r.get("gender", 0),
            "grade": r.get("grade_name", ""),
            "suit_grade": r.get("suit_grade", 0),
            "flavor": r.get("flavor_text", ""),
            "icon": texname(r.get("suits_icon")),
            "big": texname(r.get("suits_icon_big")),
            "item_count": item_count.get(str(r["id"]), 0),
            "date": "",
        })

    orig = {r["id"]: r["suits_original_id"] for r in by_id.values() if r.get("suits_original_id")}
    dates = suit_dates({r["id"]: r for r in suits_out}, suit_rows, orig)
    for s in suits_out:
        s["date"] = dates.get(s["id"], "")
    print(f"上新日期:命中 {sum(1 for s in suits_out if s['date'])}/{len(suits_out)}")

    items_out = []
    types = {}
    for r in rows("FASHION_ITEM_CONF").values():
        if not truthy(r.get("display_item", 1)):
            continue
        t = r.get("type_name", "")
        types[t] = types.get(t, 0) + 1
        items_out.append({
            "id": r["id"],
            "name": r.get("name", ""),
            "type": t,
            "gender": r.get("gender", 0),
            "suits_id": str(r.get("suits_id", "")),
            "quality": r.get("item_quality", 0),
            "icon": texname(r.get("icon")),
        })

    tabs = []
    for r in rows("FASHION_TAB_CONF").values():
        tabs.append({"id": r["id"], "icon": texname(r.get("icon")), "rank": r.get("rank_value", 0)})

    grades = []
    for s in suits_out:
        if s["grade"] and s["grade"] not in grades:
            grades.append(s["grade"])

    os.makedirs(ICON_OUT, exist_ok=True)
    s_ok = s_miss = i_ok = i_miss = b_ok = 0
    for s in suits_out:
        if copy_icon("Suits", s["icon"], "suit_" + s["icon"], 200):
            s_ok += 1
        else:
            s_miss += 1
        if s["big"] and copy_icon("SuitsPose", s["big"], "big_" + s["big"], 360):
            b_ok += 1
    for it in items_out:
        if copy_icon("Icon", it["icon"], it["icon"], 128):
            i_ok += 1
        else:
            i_miss += 1
    print(f"图标: 套装 {s_ok}(缺 {s_miss}) 立绘 {b_ok} 单品 {i_ok}(缺 {i_miss}) -> {ICON_OUT}")

    data = {
        # 最新上新在前;无日期的(活动/赠送获取,货架里没有窗口)按 id 倒序接在后面。
        # 同一天里本色套装排在异色前面,再按 id 倒序。
        "suits": sorted(suits_out, key=lambda x: (x["date"], 0 if x["id"] in orig else 1, x["id"]), reverse=True),
        "items": items_out,
        "tabs": sorted(tabs, key=lambda x: x["rank"]),
        "types": [{"name": k, "count": v} for k, v in sorted(types.items(), key=lambda kv: -kv[1])],
        "grades": grades,
    }
    os.makedirs(os.path.dirname(OUT), exist_ok=True)
    with open(OUT, "w", encoding="utf-8") as f:
        json.dump(data, f, ensure_ascii=False, separators=(",", ":"))
    print(f"fashion.json: 套装 {len(suits_out)}  单品 {len(items_out)}  分类 {len(tabs)}  类型 {len(types)} -> {OUT}")


if __name__ == "__main__":
    main()

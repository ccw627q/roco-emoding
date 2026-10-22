#!/usr/bin/env python3
"""离线补全 candymo 计算器公开数据到本地表(只拉一次并缓存,运行时不依赖网络)。

数据源(站点前端自带的 public key):
  /api/v1/skills/all
  /api/v1/combat/petbase
  /api/v1/combat/passive_damage_modifiers/{featureId}
  /api/v1/combat/buff_damage_modifiers/{buffId}   (仅 --buff-report)

产出:
  internal/gamedata/data/petbase_battle.json
    - fe: 特性每次入场的自身属性 buff [[buffId, 层数], ...](专注力等)
    - ff: 特性固有先手 buff(顺风等,已有则保留)
  internal/gamedata/data/skill_buff_levels.json
    - 技能 -> [[buffId, 层数, 目标类型], ...],层数来自 skill_result.buff_group_level
  tools/tmp/candymo_report.json
    - 本次补全/跳过的条目,便于人工核对

缓存目录: tools/tmp/candymo/ (仓库已忽略 /tools/)。
在 scripts/gen_pvp_dmg.py 之后运行;本脚本会清理并重建 fe,ff 只增不减。
用法:
  py scripts/enrich_candymo.py                 # 用缓存,缺则拉取
  py scripts/enrich_candymo.py --refresh       # 强制重拉
  py scripts/enrich_candymo.py --buff-report   # 额外逐 buff 拉 modifier 做差异报告
"""

import argparse
import json
import re
import time
import urllib.error
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
DATA = ROOT / "internal" / "gamedata" / "data"
CACHE = ROOT / "tools" / "tmp" / "candymo"
REPORT = ROOT / "tools" / "tmp" / "candymo_report.json"

API = "https://api.candymo.com/api/v1"
HEADERS = {
    "X-API-Key": "roco-app-public-v1",
    "User-Agent": "rocom-capture-enrich/1.0",
}

STAT_KINDS = {"phyAtk", "magAtk", "phyDef", "magDef", "spd"}
ENTRY_WORDS = ("入场", "登场")
# 只有「入场首回合/首次/下一次」这类一次性特性才静态补入 fe;
# 「入场时获得…永久/每次…」由服务器 buff 持续下发,不能按一次性处理。
ONE_SHOT_WORDS = ("首回合", "首次", "第一回合", "首个回合", "下一次")
FIRST_WORDS = ("先于", "先手", "先出手")
TAG_RE = re.compile(r"<[^>]+>")


def plain(s):
    return TAG_RE.sub("", s or "").strip()


def fetch(path, refresh=False):
    CACHE.mkdir(parents=True, exist_ok=True)
    file = CACHE / (path.replace("/", "_") + ".json")
    if file.exists() and not refresh:
        return json.loads(file.read_text(encoding="utf-8"))
    req = urllib.request.Request(API + "/" + path, headers=HEADERS)
    last = None
    for attempt in range(4):
        try:
            with urllib.request.urlopen(req, timeout=30) as r:
                raw = r.read()
            data = json.loads(raw.decode("utf-8"))
            file.write_bytes(raw)
            time.sleep(0.06)  # 轻量限速,避免一次生成打爆公开接口
            return data
        except (urllib.error.URLError, TimeoutError, json.JSONDecodeError) as e:
            last = e
            time.sleep(0.4 * (attempt + 1))
    raise RuntimeError(f"fetch {path} failed: {last}")


def load_local(name):
    p = DATA / name
    return json.loads(p.read_text(encoding="utf-8"))


def save_local(name, obj):
    p = DATA / name
    text = json.dumps(obj, ensure_ascii=False, separators=(",", ":"))
    old = p.read_text(encoding="utf-8") if p.exists() else ""
    if text != old:
        p.write_text(text, encoding="utf-8")
        return True
    return False


def local_buff_has_field(buff, stat_kind, op):
    # 本地 buff_battle.json 的乘区字段:a/m=双攻,pu/mu/pd/md=双防,su/sf=速度,
    # pp/pf=威力。属性等级降低用 ad/mad 存负值。
    field = {
        ("phyAtk", "add"): "a",
        ("phyAtk", "sub"): "ad",
        ("magAtk", "add"): "m",
        ("magAtk", "sub"): "mad",
        ("phyDef", "add"): "pu",
        ("phyDef", "sub"): "pd",
        ("magDef", "add"): "mu",
        ("magDef", "sub"): "md",
        ("spd", "add"): "su",
    }.get((stat_kind, op))
    return field, bool(field and buff.get(field))


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--refresh", action="store_true")
    ap.add_argument("--buff-report", action="store_true")
    ap.add_argument("--apply-buffs", action="store_true",
                    help="把无过滤/无条件差异里的简单属性乘区补进 buff_battle.json")
    args = ap.parse_args()

    skills = fetch("skills/all", args.refresh)["RocoDataRows"]
    petbase = fetch("combat/petbase", args.refresh)["RocoDataRows"]
    # 先缓存公式常量与变威力规则,便于人工核对(本脚本暂不写入运行时表)。
    fetch("combat/attr_global", args.refresh)
    fetch("combat/var-power-rules", args.refresh)

    pb = load_local("petbase_battle.json")
    buffs = load_local("buff_battle.json")
    report = {"entry": [], "skipped": [], "missing_buff": [], "buff_diffs": [], "buff_conditional": []}
    # fe 由本脚本重新生成;先清掉上次生成的结果,避免旧规则残留(ff 只增不减)。
    for row in pb.values():
        row.pop("fe", None)

    # 1) 技能自带 buff 层数:skill_result.buff_group_level(跌落 20010030=5,专注力 20010014=10)
    skill_levels = {}
    for sid, s in skills.items():
        rows = []
        for r in s.get("skill_result") or []:
            if not r:
                continue
            bid = r.get("effect_id")
            lvl = r.get("buff_group_level")
            if str(bid) in buffs and lvl:
                rows.append([bid, int(lvl), int(r.get("result_target_type") or 1)])
        if rows:
            skill_levels[str(sid)] = rows
    save_local("skill_buff_levels.json", skill_levels)
    report["skill_buff_levels"] = len(skill_levels)

    # 2) 特性入场/先手 buff:以 petbase.pet_feature -> passive_damage_modifiers 为准,
    #    层数优先取特性技能自身 skill_result.buff_group_level。
    feat_cache = {}
    for base, row in pb.items():
        site = petbase.get(str(base))
        if not site:
            continue
        feat = site.get("pet_feature")
        if not feat:
            continue
        feat_skill = skills.get(str(feat)) or {}
        desc = plain(feat_skill.get("desc"))
        is_entry = any(w in desc for w in ENTRY_WORDS)
        is_one_shot = is_entry and any(w in desc for w in ONE_SHOT_WORDS)
        is_first = any(w in desc for w in FIRST_WORDS)
        if is_entry and not is_one_shot and not is_first:
            report["skipped"].append({"base": base, "feature": feat,
                                      "why": "persistent entry (server buff)", "desc": desc[:80]})
            continue
        if not (is_one_shot or is_first):
            continue
        if feat not in feat_cache:
            feat_cache[feat] = fetch(f"combat/passive_damage_modifiers/{feat}", args.refresh)
        mods = feat_cache[feat].get("modifiers") or []
        feat_levels = {r[0]: r[1] for r in skill_levels.get(str(feat), [])}
        fe, ff = [], []
        for m in mods:
            bid = m.get("buffId")
            if not bid or str(bid) not in buffs:
                report["missing_buff"].append({"base": base, "feature": feat, "buff": bid})
                continue
            kind = m.get("kind")
            cond = m.get("conditionLabel") or ""
            # 先手威力类(顺风):补 ff,Go 侧只在先手时计入。
            if kind == "power" and (is_first or any(w in cond for w in FIRST_WORDS)):
                if not m.get("elementFilter") and not m.get("energyCondOp"):
                    ff.append(int(bid))
                else:
                    report["skipped"].append({"base": base, "feature": feat, "buff": bid,
                                              "why": "power filter/energy", "cond": cond})
                continue
            if not is_one_shot or kind != "stat" or m.get("statKind") not in STAT_KINDS:
                continue
            if m.get("elementFilter") or m.get("damageKindFilter") or m.get("energyCondOp"):
                report["skipped"].append({"base": base, "feature": feat, "buff": bid,
                                          "why": "stat filter/energy", "cond": cond})
                continue
            if m.get("mode") != "percent":
                report["skipped"].append({"base": base, "feature": feat, "buff": bid,
                                          "why": "flat mode", "cond": cond})
                continue
            field, ok = local_buff_has_field(buffs[str(bid)], m.get("statKind"), m.get("op") or "add")
            if not ok:
                report["skipped"].append({"base": base, "feature": feat, "buff": bid,
                                          "why": f"local buff missing {field}", "cond": cond})
                continue
            stack = int(feat_levels.get(bid) or m.get("defaultLayers") or m.get("maxLayers") or 1)
            fe.append([int(bid), max(1, stack)])
        if fe:
            # 去重,保留首次顺序(同 buff 不重复叠层)。
            seen, uniq = set(), []
            for item in fe:
                if item[0] in seen:
                    continue
                seen.add(item[0])
                uniq.append(item)
            row["fe"] = uniq
            report["entry"].append({"base": base, "name": site.get("name"), "feature": feat,
                                    "feature_name": feat_skill.get("name"), "fe": uniq})
        if ff:
            merged = list(dict.fromkeys(list(row.get("ff") or []) + ff))
            row["ff"] = merged
            report["entry"].append({"base": base, "name": site.get("name"), "feature": feat,
                                    "feature_name": feat_skill.get("name"), "ff": merged})

    save_local("petbase_battle.json", pb)

    # 3) 可选:buff modifier 差异报告(不自动改 buff_battle,先人工确认)。
    if args.buff_report:
        for bid in buffs:
            try:
                data = fetch(f"combat/buff_damage_modifiers/{bid}", args.refresh)
            except RuntimeError as e:
                report["buff_diffs"].append({"buff": bid, "error": str(e)})
                continue
            simple = []
            for m in data.get("modifiers") or []:
                cond = m.get("conditionLabel") or ""
                conditional = bool(m.get("elementFilter") or m.get("damageKindFilter")
                                   or m.get("energyCondOp") or cond not in ("", "始终生效"))
                if conditional:
                    report["buff_conditional"].append({
                        "buff": bid, "kind": m.get("kind"), "statKind": m.get("statKind"),
                        "op": m.get("op"), "value": m.get("value"), "cond": cond,
                        "elementFilter": m.get("elementFilter"),
                        "damageKindFilter": m.get("damageKindFilter"),
                        "energyCondOp": m.get("energyCondOp"),
                        "energyCondValue": m.get("energyCondValue"),
                    })
                    continue
                if m.get("kind") not in ("stat", "power") or m.get("mode") != "percent":
                    continue
                if m.get("kind") == "power":
                    field = "pp"
                    ok = bool(buffs[str(bid)].get(field))
                else:
                    if m.get("statKind") not in STAT_KINDS:
                        continue
                    field, ok = local_buff_has_field(buffs[str(bid)], m.get("statKind"), m.get("op") or "add")
                if not field or ok:
                    continue
                item = {"field": field, "statKind": m.get("statKind"), "op": m.get("op"),
                        "value": m.get("value"), "layers": m.get("defaultLayers"), "cond": cond}
                simple.append(item)
                if args.apply_buffs:
                    v = int(round(float(m.get("value") or 0) * 100))
                    if field == "su" and (m.get("op") or "add") == "sub":
                        v = -v
                    buffs[str(bid)][field] = v
            if simple:
                report["buff_diffs"].append({"buff": bid, "missing": simple})

    if args.apply_buffs:
        if save_local("buff_battle.json", buffs):
            report["buff_applied"] = sum(len(x.get("missing") or []) for x in report["buff_diffs"])
    REPORT.parent.mkdir(parents=True, exist_ok=True)
    REPORT.write_text(json.dumps(report, ensure_ascii=False, indent=1), encoding="utf-8")
    print(json.dumps({
        "entry_count": len(report["entry"]),
        "skill_buff_levels": len(skill_levels),
        "skipped": len(report["skipped"]),
        "missing_buff": len(report["missing_buff"]),
        "buff_diffs": len(report["buff_diffs"]),
        "report": str(REPORT),
    }, ensure_ascii=False, indent=1))


if __name__ == "__main__":
    main()

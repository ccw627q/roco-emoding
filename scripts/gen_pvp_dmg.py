# 导出 PVP 伤害预估所需三张表(源:解包 BinDataCompressed):
#   skill_battle.json   技能id -> {p:基础威力(dam_para[0]), d:伤害类型(2物攻/3魔攻), t:系别(skill_dam_type)}
#   type_data.json      {names: 系别id->短名, restraint: {攻系: {守系: 倍率}}}
#                       TYPE_DICTIONARY 行=攻击系别,type_restraintX: 1→×2, -1→×0.5, 缺省×1
#   petbase_battle.json petbase_id -> {u:系别列表, hp/pa/sa/pd/sd/sp:种族值}
#   buff_battle.json     buff_id(BUFF_CONF id,战场上战斗消息下发的 buff_id 同此)→ 各乘区贡献:
#     a/m:攻击方物攻/魔攻提升万分比  pu/mu:防守方物防/魔防提升万分比(攻防等级分母)
#     pd/md:防守方物防/魔防降低万分比(攻防等级分子)  pp:本次技能威力万分比(有效威力层)
#     pf:固定加威力(有效威力层)  dr:受到伤害降低万分比(最终乘区)  n:buff 中文名
#     ep/ea:限定系别的技能威力%/固定加威力(元素id→万分比/固定值,按层数累计)
# 语义来自 BUFFBASE_CONF.buffbase_order:
#   1 属性等级提升(param[0] 属性码 29物攻/30魔攻/31物防/32魔防/33物攻降/34魔攻降/35物防降/36魔防降,param[2] 万分比)
#   21 本次技能威力%(param[3])  23 威力(param[4]=1 百分比 > 万分比,=2 固定值 > param[5])
#   11 减伤(param[4] 负数取正)  (连击/条件伤害/异常等按页面说明暂不并入)
# 用法: E:\python\python.exe scripts/gen_pvp_dmg.py
import json, os

SRC = r"E:\rocom-capture\parsed\NRC\Content\ScriptC\Data\Bin\BinDataCompressed"
OUT = r"E:\rocom-capture\internal\gamedata\data"


def rows(name):
    with open(os.path.join(SRC, name), encoding="utf-8") as f:
        return json.load(f)["RocoDataRows"]


def main():
    # 1) 技能战斗参数
    # gm 增长模式:1=每次入场+N 2=每次使用后+N 3=每回合结束+N
    #             4=每用1次其他ge系技能威力翻倍 5=每击败敌方1次翻倍 6=每用1次其他ge系技能+N
    # ga=增长值 ge=触发系别id(TYPE_DICTIONARY)
    import re
    gpat = re.compile(r"威力永久\+(\d+)")
    other_pat = re.compile(r"每(?:使用1次|次使用)其他(.+?)系技能")
    tnames = {}  # 系别名 -> id
    for r in rows("TYPE_DICTIONARY.json").values():
        atk = r.get("id")
        if atk and atk <= 90:
            nm = r.get("short_name") or r.get("type_name") or ""
            if nm:
                tnames.setdefault(nm, atk)
    # 连击段数:EFFECT_CONF effect_order=32 的 effect_param[0][0] 即连击数,
    # 技能的 skill_result[].effect_id 指向它(乱打 1032005=5连、音波弹 1032001=1连)。
    eff_hits = {}
    for e in rows("EFFECT_CONF.json").values():
        if e.get("effect_order") == 32:
            ep = (e.get("effect_param") or [{}])[0]
            p0 = ep.get("params") or []
            if e.get("id") and p0:
                eff_hits[e.get("id")] = p0[0]
    skills = {}
    # 魔能爆:damage_rule=36 + energy_rule=1,dam_para[1..11] 是 0~10 能量的威力
    # (450000/10000=45 … 2100000/10000=210)。PVE/PVP 两版数值不同(PVP 为 5% 缩放),
    # 取威力最高的一版,避免误用 PVP 缩放值;战斗里按当前能量查表。
    mana_tables = {}
    for e in rows("SKILL_CONF.json").values():
        if e.get("damage_rule") != 36 or e.get("energy_rule") != 1:
            continue
        nm = (e.get("name") or "").strip()
        dp = e.get("dam_para") or []
        vals = [round(v / 10000) for v in dp[1:12]]
        if nm and len(vals) == 11 and (nm not in mana_tables or vals[0] > mana_tables[nm][0]):
            mana_tables[nm] = vals
    for e in rows("SKILL_CONF.json").values():
        sid = e.get("id")
        dp = e.get("dam_para") or []
        if not sid:
            continue
        rec = {
            "p": dp[0] if dp else 0,
            "d": e.get("damage_type", 0),
            "t": e.get("skill_dam_type", 0),
        }
        nm = (e.get("name") or "").strip()
        if nm in mana_tables:
            rec["ep"] = mana_tables[nm]
        if rec["p"] > 0:
            for sr in (e.get("skill_result") or []):
                h = eff_hits.get(sr.get("effect_id"))
                if h and h > 1:
                    rec["h"] = h
                    break
        desc = re.sub(r"<[^>]+>", "", e.get("desc") or "")
        m = gpat.search(desc)
        mo = other_pat.search(desc)
        if rec["p"] > 0:  # 只给直接伤害技能建模(其余条件类不建模,宁缺毋滥)
            if mo and tnames.get(mo.group(1)) is not None:
                if m:
                    rec["gm"], rec["ga"], rec["ge"] = 6, int(m.group(1)), tnames[mo.group(1)]
                elif "翻倍" in desc:
                    rec["gm"], rec["ge"] = 4, tnames[mo.group(1)]
            elif m and "每次入场" in desc:
                rec["gm"], rec["ga"] = 1, int(m.group(1))
            elif m and "每次使用后" in desc:
                rec["gm"], rec["ga"] = 2, int(m.group(1))
            elif m and "回合结束时" in desc:
                rec["gm"], rec["ga"] = 3, int(m.group(1))
            elif "翻倍" in desc and "击败" in desc:
                rec["gm"] = 5
        skills[str(sid)] = rec
    dump("skill_battle.json", skills)

    # 1b) 技能描述(SKILL_CONF.desc,PVP 悬浮提示用)。
    # 去掉 <desc_id=..>/<span ..>/</> 等富文本占位标签,只留可读文案。
    descs = {}
    for e in rows("SKILL_CONF.json").values():
        sid = e.get("id")
        d = re.sub(r"<[^>]+>", "", e.get("desc") or "").strip()
        if sid and d:
            descs[str(sid)] = d
    dump("skill_desc.json", descs)

    # 2) 系别名与克制表
    names, restraint = {}, {}
    for r in rows("TYPE_DICTIONARY.json").values():
        atk = r.get("id")
        if not atk or atk > 90:
            continue
        names[str(atk)] = r.get("short_name") or r.get("type_name") or ""
        rel = {}
        for k, v in r.items():
            if k.startswith("type_restraint"):
                d = int(k[len("type_restraint"):])
                if v == 1:
                    rel[str(d)] = 2
                elif v == -1:
                    rel[str(d)] = 0.5
        if rel:
            restraint[str(atk)] = rel
    dump("type_data.json", {"names": names, "restraint": restraint})

    # 3) 种族值与系别(防御兜底估算用)
    pb = {}
    for r in rows("PETBASE_CONF.json").values():
        pid = r.get("id")
        if not pid:
            continue
        pb[str(pid)] = {
            "u": r.get("unit_type") or [],
            "hp": r.get("hp_max_race", 0), "pa": r.get("phy_attack_race", 0),
            "sa": r.get("spe_attack_race", 0), "pd": r.get("phy_defence_race", 0),
            "sd": r.get("spe_defence_race", 0), "sp": r.get("speed_race", 0),
        }
    dump("petbase_battle.json", pb)

    # 4) buff 效果表:BUFF_CONF id -> 各乘区贡献(战场上战斗消息下发的 buff_id 即 BUFF_CONF id)
    # 特性判定:名字出现在 SKILL_CONF type=2(被动/特性技能)里,且不同时是主动技能名。
    # 例:爆燃/图书守卫者/淬炼火/悲悯/旧玩具 → 特性;物攻等级提升/减速印记 → 普通状态。
    feature_names, active_names = set(), set()
    for s in rows("SKILL_CONF.json").values():
        nm = (s.get("name") or "").strip()
        if not nm:
            continue
        if s.get("type") == 2:
            feature_names.add(nm)
        elif s.get("type") == 1:
            active_names.add(nm)
    feature_names -= active_names
    bbmap = {str(e.get("id")): e for e in rows("BUFFBASE_CONF.json").values() if e.get("id")}
    buffs = {}
    for e in rows("BUFF_CONF.json").values():
        bid = e.get("id")
        if not bid:
            continue
        eff = {}
        for base in (e.get("buff_base_ids") or []):
            b = bbmap.get(str(base))
            if not b:
                continue
            order = b.get("buffbase_order")
            ps = [(p.get("params") or []) for p in (b.get("buffbase_param") or [])]

            def val(i):
                return ps[i][0] if i < len(ps) and ps[i] else 0

            if order == 1:  # 属性等级:29/30 攻防等级提升、33/34 攻等级降低(跌落自用,公式分母)、
                # 35/36 防等级降低(公式分子)参与伤害;6 速度→su 仅供徽章展示(公式不用)。
                # 2-5(直接百分比增减)语义未验证,不进公式(误加曾致伤害预估虚高)。
                key = {29: "a", 30: "m", 31: "pu", 32: "mu", 33: "ad", 34: "mad", 35: "pd", 36: "md", 6: "su"}.get(val(0))
                if key:
                    eff[key] = eff.get(key, 0) + val(2)
            elif order == 21:  # 本次技能威力%
                eff["pp"] = eff.get("pp", 0) + val(3)
            elif order == 23:  # 威力:mode1 百分比 / mode2 固定值;param[0]=限定系别(0=全部)
                elem, mode, v = val(0), val(4), val(5)
                if mode == 1:
                    if elem:
                        ep = eff.setdefault("ep", {})
                        ep[str(elem)] = ep.get(str(elem), 0) + v
                    else:
                        eff["pp"] = eff.get("pp", 0) + v
                elif mode == 2:
                    if elem:
                        ea = eff.setdefault("ea", {})
                        ea[str(elem)] = ea.get(str(elem), 0) + v
                    else:
                        eff["pf"] = eff.get("pf", 0) + v
            elif order == 11:  # 受到的伤害降低
                v = val(4)
                if v < 0:
                    eff["dr"] = max(eff.get("dr", 0), -v)
            elif order == 45 and base != 2045004:  # 连击数:params[2]=1 百分比(暴风眼+100/无差别过滤-50) params[3]=1 固定(过滤类) 否则加值(连击+1)。
                # 超导(2045004) 配置文本写"连击-1",实际是技能能耗-2(用户确认),不建模。
                v = val(0)
                if val(2) == 1:
                    eff["cp"] = eff.get("cp", 0) + v
                elif val(3) == 1:
                    eff["cf"] = max(eff.get("cf", 0), v)
                else:
                    eff["ca"] = eff.get("ca", 0) + v
            elif order == 92:  # 在场时所有精灵连击数固定为 N(无差别过滤=2/深陷泥沼=3/强制过滤=1),固定值取 desc 文本
                mm = re.search(r"连击数固定为(\d+)", re.sub(r"<[^>]+>", "", e.get("desc") or ""))
                if mm:
                    eff["cf"] = max(eff.get("cf", 0), int(mm.group(1)))
        if eff:
            nm = (e.get("name") or "").strip()
            if nm:
                eff["n"] = nm  # buff 中文名(PVP 界面徽章用)
                if nm in feature_names:
                    eff["t"] = True  # 特性/被动技能 buff:前端单独展示,不再拆成力增/魔增
            desc = re.sub(r"<[^>]+>", "", e.get("desc") or "").strip()
            if desc:
                eff["d"] = desc
            buffs[str(bid)] = eff
    dump("buff_battle.json", buffs)

    # 5) 道具 id -> 中文名(PVP 玩家携带道具展示用;通用道具表优先,战斗道具表补充)
    items = {}
    for tbl in ("BAG_ITEM_CONF", "BATTLE_ITEM_CONF"):
        for e in rows(tbl + ".json").values():
            iid, nm = e.get("id"), (e.get("name") or "").strip()
            if iid and nm:
                items.setdefault(str(iid), nm)
    dump("item_names.json", items)


def dump(name, obj):
    p = os.path.join(OUT, name)
    with open(p, "w", encoding="utf-8") as f:
        json.dump(obj, f, ensure_ascii=False, separators=(",", ":"))
    print(name, len(obj), "entries")


if __name__ == "__main__":
    main()

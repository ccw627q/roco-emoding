# 导出 PVP 伤害预估所需三张表(源:解包 BinDataCompressed):
#   skill_battle.json   技能id -> {p:基础威力(dam_para[0]), d:伤害类型(2物攻/3魔攻), t:系别(skill_dam_type)}
#     h:连击段数; fz:每段冻结; bu:每段灼烧; po:每段中毒; pa:每段寄生
#        (状态层数来自 skill_buff_levels.json,多段技能在 Go 侧按段累加)
#     pr:skill_priority(5=常规, >5 先制, <5 后制); fp:先手时本次技能威力%(扇风+50)
#     fh:先手时连击段数(疾风刺 1→3)
#     ec:技能能耗; xp:使用后能量耗尽时固定加威力(触底强击+120)
#     pe:每有1点当前能量固定加威力(甜蜜陷阱+10)
#     ecmp/eev/cdm:敌方能量条件(1<= / 2==,阈值,最终伤害倍率百分比;穿膛500=5倍)
#     epp:敌方每有1点能量的技能威力万分比(坟场搏击-1000=-10%/点)
#     st/tb:变威力技能(闪击/鸣沙陷阱)的属性下标(4物防/6速度)与 30 点一档的威力加成表
#     hsp/hpw/ht:每失去 hsp/10000 生命,威力 ±hpw;ht 0=自己 1=敌方(damage_rule 10)
#     bp:迸发(order93)加威力,只在入场后的首次行动生效(电弧+40/天旋地转+30/引雷+20)
#     tr:传动层数;fx:位置固定(主轴/锁芯,不参与传动交换)
#     bq:技能自身带迸发(任意形态):首次行动触发算一次「生效过的迸发」(雷暴全队累计用)
#     bc:雷暴类迸发,获得所有生效过的迸发,每触发 1 次加威力(7110240: +10/次;能耗+1 不建模)
#     ct/cb/ck/cpow:条件加威力(damage_rule 29;ct 0自己 1/2敌方;cb 指定 buff;ck 2减益 26印记)
#     mp:对混血精灵最终伤害%(色散 +50)
#   type_data.json      {names: 系别id->短名, restraint: {攻系: {守系: 倍率}}}
#                       TYPE_DICTIONARY 行=攻击系别,type_restraintX: 1→×2, -1→×0.5, 缺省×1
#   petbase_battle.json petbase_id -> {u:系别列表, hp/pa/sa/pd/sd/sp:种族值, em:能量上限}
#   buff_battle.json     buff_id(BUFF_CONF id,战场上战斗消息下发的 buff_id 同此)→ 各乘区贡献:
#     g:BUFF_CONF.type=1 增益(变形活画按敌方增益层数加威力/速度)
#     a/m:攻击方物攻/魔攻提升万分比  pu/mu:防守方物防/魔防提升万分比(攻防等级分母)
#     su:速度百分比(万分比)  sf:速度固定点数(BUFFBASE order1 速度码 6;减速印记 -10/层)
#     pd/md:防守方物防/魔防降低万分比(攻防等级分子)  pp:本次技能威力万分比(有效威力层)
#     pf:固定加威力(有效威力层)  dr:受到伤害降低万分比(最终乘区)  n:buff 中文名
#     ep/ea:限定系别的技能威力%/固定加威力(元素id→万分比/固定值,按层数累计)
#     f:仅先手时生效(顺风/破空/扇风类「若先于敌方攻击」buff)
#     bq:攻击技能获得迸发(任意形态,含生物电 能耗-2 等;雷暴计数用)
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
    # 迸发(order93):入场后的首次行动,技能额外加威力。先在技能表里解析技能自带的迸发;
    # 被动授予的迸发(order93,不限技能)放到 buff 表里按 buff 处理。
    buff_conf_all = {e.get("id"): e for e in rows("BUFF_CONF.json").values() if e.get("id")}
    bb_all = {e.get("id"): e for e in rows("BUFFBASE_CONF.json").values() if e.get("id")}
    weather_ids = {"晴天": 1, "阴天": 2, "雨天": 3, "小雨": 3, "大雨": 4,
                   "暴风雪": 5, "沙尘暴": 6, "沙暴": 6, "雾天": 7,
                   "小雪": 9, "雷鸣": 14, "永夜": 15}

    def weather_id_of(text):
        for name, wid in weather_ids.items():
            if name in text:
                return wid
        return 0

    skills = {}
    # 技能自带状态层数:enrich_candymo 从 BUFF_CONF 的 buff_group_level 提取。
    # 引燃 [20070020,10] / 毒针 [20070010,1] / 孢子 [20050010,3] 等;
    # 多段技能这里是每段层数(易燃物质 2 层 × 2 段)。
    status_levels = {}
    lv_path = os.path.join(OUT, "skill_buff_levels.json")
    if os.path.exists(lv_path):
        with open(lv_path, encoding="utf-8") as f:
            status_levels = json.load(f)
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
        # 状态层数(每段):灼烧/中毒/寄生/冻结。打喷嚏等特殊技能在下面仍会兜底。
        for row in (status_levels.get(str(sid)) or []):
            if not row or len(row) < 2:
                continue
            bid, lvl = row[0], row[1]
            try:
                lvl = int(lvl)
            except (TypeError, ValueError):
                continue
            if lvl <= 0:
                continue
            if bid == 20070020:
                rec["bu"] = rec.get("bu", 0) + lvl
            elif bid == 20070010:
                rec["po"] = rec.get("po", 0) + lvl
            elif bid == 20050010:
                rec["pa"] = rec.get("pa", 0) + lvl
            elif bid == 20580010 and not rec.get("fz"):
                rec["fz"] = lvl
        if rec["p"] > 0:
            for sr in (e.get("skill_result") or []):
                h = eff_hits.get(sr.get("effect_id"))
                if h and h > 1:
                    rec["h"] = h
                    break
        # 打喷嚏(dam_para=0 的状态型多段技能):3/2 连击各施加 1 层冻结。
        # 段数用于冻结斩杀线预估,伤害仍不建模;加个雪球在 Go 侧按圣代甜甜 pet_feature 判断。
        if nm == "打喷嚏":
            for sr in (e.get("skill_result") or []):
                h = eff_hits.get(sr.get("effect_id"))
                if h and h > 1:
                    rec["h"] = h
                    break
            if any(sr.get("effect_id") == 20580010 for sr in (e.get("skill_result") or [])):
                rec["fz"] = 1
        desc = re.sub(r"<[^>]+>", "", e.get("desc") or "")
        # 多维击打(7190260):敌方每有 1 层星陨印记,本次技能连击数 +1(幻系不引爆,只加段)。
        if "每有1层星陨印记" in desc and "连击数+1" in desc:
            rec["xh"] = True
        # 机械系「技能位」机制(BUFFBASE order117):技能位于指定号位时附加一组标记;
        # 标记 order108 的效果类型 param[0]:1=威力 2=能耗 3=连击 4=先手,param[3]=数值。
        # 齿轮扭矩等 order106:每回合技能位变化时永久叠加标记(威力 +15/次)。
        slot_pow, slot_cost, slot_hits, slot_prio = [0] * 4, [0] * 4, [0] * 4, [0] * 4
        pos_change_power = 0
        for sr in (e.get("skill_result") or []):
            b = buff_conf_all.get(sr.get("effect_id"))
            if not b:
                continue
            for base_id in (b.get("buff_base_ids") or []):
                base = bb_all.get(base_id)
                if not base:
                    continue
                ps = [(p.get("params") or []) for p in (base.get("buffbase_param") or [])]
                order = base.get("buffbase_order")
                if order not in (106, 117):
                    continue
                if order == 117:
                    if len(ps) < 2 or not ps[0] or not ps[1]:
                        continue
                    slot = ps[0][0]
                    if not 1 <= slot <= 4:
                        continue
                    marks = ps[1]
                else:
                    marks = ps[0] if ps else []
                for mid in marks:
                    mb = buff_conf_all.get(mid)
                    if not mb:
                        continue
                    for mbase_id in (mb.get("buff_base_ids") or []):
                        mbase = bb_all.get(mbase_id)
                        if not mbase or mbase.get("buffbase_order") != 108:
                            continue
                        mps = [(p.get("params") or []) for p in (mbase.get("buffbase_param") or [])]
                        if len(mps) < 4 or not mps[0] or not mps[3]:
                            continue
                        typ, val = mps[0][0], mps[3][0]
                        if order == 106:
                            if typ == 1:
                                pos_change_power += val
                        elif typ == 1:
                            slot_pow[slot - 1] += val
                        elif typ == 2:
                            slot_cost[slot - 1] += val
                        elif typ == 3:
                            slot_hits[slot - 1] += val
                        elif typ == 4:
                            slot_prio[slot - 1] += val
        trm = re.search(r"传动(\d+)", desc)
        if trm:
            rec["tr"] = int(trm.group(1))
        if "此技能位置不会改变" in desc:
            rec["fx"] = True  # 主轴/锁芯:位置固定,传动结算时不移动
        if "选择" in desc and "额外传动" in desc:
            rec["chc"] = True  # 轮班:号位威力+65 或 额外传动,伤害按前者估算
        # 基础能耗:所有技能都要(PVP 悬浮提示显示「消耗能量」,并对比服务器当前能耗)。
        ec = (e.get("energy_cost") or [0])[0]
        if ec:
            rec["ec"] = ec
        # 选择技能(描述含「选择：」):黑加尔「一意孤行」会额外释放1次相同效果,
        # 伤害按完整两次结算(含状态类选择技能,状态技能也要计入特性冷却)。
        if "选择：" in desc:
            rec["fc"] = True
        # 机械系两侧技能:damage_rule 24 damage_rule 参数=[基础威力, 1和/0差, 百分比]。
        # 钢钻 [0,1,33]=两邻位威力和×33%;六自由度 [30,0,25]=基础30+两邻位差×25%。
        if e.get("damage_rule") == 24 and len(dp) >= 3 and dp[2] > 0:
            rec["adm"] = 1 if dp[1] == 1 else 2
            rec["adp"] = dp[2]
            # 数据是百分比写法(33/25),实际规则是 ÷3 / ÷4;保留 adp 供说明。
            rec["adv"] = 3 if dp[2] in (33, 34) else 4 if dp[2] == 25 else max(1, round(100 / dp[2]))
        # 减压阀/轴承支撑:主动自身被动、两侧技能被动(描述里是唯一来源,效果链为 order64/120)。
        for key, pat in (("op", r"本技能被动永久额外([+-]?\d+)威力"),
                         ("oc", r"本技能被动永久额外([+-]?\d+)能耗"),
                         ("np", r"两侧技能威力([+-]?\d+)"),
                         ("nc", r"两侧技能能耗([+-]?\d+)")):
            pm = re.search(pat, desc)
            if pm:
                rec[key] = int(pm.group(1))
        wm = re.search(r"天气为(.+?)时[，,].*?本次技能威力\+(\d+)(%)?", desc)
        if wm:
            wid = weather_id_of(wm.group(1))
            if wid:
                rec["w"] = wid
                if wm.group(3):
                    rec["wpp"] = int(wm.group(2))
                else:
                    rec["wp"] = int(wm.group(2))
        if re.search(r"蓄力[，,]", desc) and "无需蓄力" not in desc and "可以在蓄力状态下使用" not in desc:
            rec["ch"] = True  # 需蓄力一回合,下回合释放
        lsp = re.search(r"若上回合使用状态技能[，,].*?本次技能威力\+(\d+)", desc)
        if lsp:
            rec["lsp"] = int(lsp.group(1))  # 见招拆招:上回合状态技能
        oth = re.search(r"每使用过1个其他系别技能[，,].*?本技能威力永久\+(\d+)", desc)
        if oth:
            rec["gm"] = 7  # 过曝:每使用过1个其他系别技能
            rec["ga"] = int(oth.group(1))
        resp = re.search(r"每应对成功1次[，,].*?本技能威力永久\+(\d+)", desc)
        if resp:
            rec["gm"] = 8  # 能量刃:每应对成功1次
            rec["ga"] = int(resp.group(1))
        na = re.search(r"若自己上回合未使用攻击技能[，,].*?本技能威力永久\+(\d+)", desc)
        if na:
            rec["gm"] = 9  # 绵里藏针:上回合未使用攻击技能,威力永久+N(可累计)
            rec["ga"] = int(na.group(1))
        pcp = re.search(r"本技能能耗每-1[，,]威力\+(\d+)", desc)
        if pcp:
            rec["pcp"] = int(pcp.group(1))  # 涌泉:每 -1 能耗加威力
        m = gpat.search(desc)
        mo = other_pat.search(desc)
        if rec["p"] > 0:  # 只给直接伤害技能建模(其余条件类不建模,宁缺毋滥)
            # 轮班等「选择：1号位威力+65或额外传动」的技能没有 order117 链,
            # 从描述兜底解析号位威力(按伤害向的 +65 选项估算;额外传动不影响伤害)。
            if not any(slot_pow):
                for sm in re.finditer(r"本技能位于(\d+)号位时威力\+(\d+)", desc):
                    slot_pow[int(sm.group(1)) - 1] += int(sm.group(2))
            if any(slot_pow):
                rec["sp"] = slot_pow
            if any(slot_cost):
                rec["sc"] = slot_cost
            if any(slot_hits):
                rec["sh"] = slot_hits
            if any(slot_prio):
                rec["sq"] = slot_prio
            if pos_change_power:
                rec["gp"] = pos_change_power
            # 技能自带迸发(order93):天旋地转+30/电弧+40/引雷+20;被动授予的另在 buff 表处理。
            bp = 0
            for sr in (e.get("skill_result") or []):
                b = buff_conf_all.get(sr.get("effect_id"))
                if not b:
                    continue
                for base_id in (b.get("buff_base_ids") or []):
                    base = bb_all.get(base_id)
                    if not base or base.get("buffbase_order") != 93:
                        continue
                    ps = [(p.get("params") or []) for p in (base.get("buffbase_param") or [])]
                    v = lambda i: ps[i][0] if i < len(ps) and ps[i] else 0
                    if v(4) == 1 and v(5) and v(3) in (0, sid):
                        bp += v(5)
                    # 技能自身带迸发(任意形态:加威力/减能耗/使用次数+1/复制):
                    # 首次行动触发即算一次「生效过的迸发」,供雷暴(7110240)累计。
                    if v(3) == sid and v(4):
                        rec["bq"] = True
            if bp:
                rec["bp"] = bp
            # 雷暴(7110240):迸发「获得所有生效过的迸发,每获得1种…威力+10」——
            # 按全队已触发的迸发次数累加(队友触发的也算,能耗+1 不建模)。
            mb = re.search(r"获得所有生效过的迸发.*?威力\+(\d+)", desc)
            if mb:
                rec["bc"] = int(mb.group(1))
            # 色散:对混血精灵(非本系血脉/首领/污染等)造成伤害+50%,按最终伤害乘区。
            mm = re.search(r"对混血精灵造成伤害\+(\d+)%", desc)
            if mm:
                rec["mp"] = int(mm.group(1))
            # 透镜实验(7060260):敌方对位当前携带光系技能时本次威力+N(只看对位那一只)。
            lg = re.search(r"敌方携带光系技能时威力\+(\d+)", desc)
            if lg:
                rec["lg"] = int(lg.group(1))
            # 自己生命大于X%时本次威力+N:筛管奔流(damage_rule 37,80%+75)/撒花(选择分支,80%+50)。
            hg = re.search(r"自己生命大于(\d+)%时[，,]?(?:本次技能)?威力\+(\d+)", desc)
            if hg:
                rec["hga"], rec["hgp"] = int(hg.group(1)), int(hg.group(2))
            elif e.get("damage_rule") == 37 and len(dp) >= 7 and dp[4] and dp[6]:
                rec["hga"], rec["hgp"] = dp[4], dp[6]
            # 先手条件:优先级决定行动顺序,同优先级再比速度(PVP 界面按双方当前速度判)。
            pr = e.get("skill_priority") or 5
            if pr != 5:
                rec["pr"] = pr  # 5=常规省略,Go 侧按 5 处理
            fp = re.search(r"若先于敌方攻击，本次技能威力\+(\d+)%", desc)
            if fp:
                rec["fp"] = int(fp.group(1))
            fh = re.search(r"若先于敌方攻击，.*?改为(\d+)连击", desc)
            if fh:
                rec["fh"] = int(fh.group(1))
            # 当前能量相关:触底强击「使用后能量耗尽 +120」、甜蜜陷阱「每有1能量 +10」。
            xp = re.search(r"使用后若能量耗尽，本次技能威力\+(\d+)", desc)
            if xp:
                rec["xp"] = int(xp.group(1))
            pe = re.search(r"每有1能量，本次技能威力\+(\d+)", desc)
            if pe:
                rec["pe"] = int(pe.group(1))
            # 敌方能量条件:穿膛(<=2 造成5倍)、背袭(=0 造成20倍)。
            ee = re.search(r"若敌方能量(小于等于|等于)(\d+)，造成(\d+)倍伤害", desc)
            if ee:
                rec["ecmp"] = 1 if ee.group(1) == "小于等于" else 2
                rec["eev"] = int(ee.group(2))
                rec["cdm"] = int(ee.group(3)) * 100
            # 敌方每有1点能量,本次技能威力±N%(坟场搏击 -10%/点)。
            ep = re.search(r"敌方每有1能量，本次技能威力(-?\d+)%", desc)
            if ep:
                rec["epp"] = int(ep.group(1)) * 100
            # 变威力:闪击(速度)/鸣沙陷阱(物防),差值每 30 点一档,dam_para[3:] 为加威力表。
            # 只取 dam_para[2]==0 的标准正向档位;地3(速度越慢越高)、侵蚀龙卷等待验证的变体不并入。
            if e.get("damage_rule") == 38 and "比敌方越高" in desc and len(dp) >= 13 and dp[2] == 0:
                stat, table = dp[1], dp[3:13]
                if stat in (4, 6) and len(table) == 10:
                    rec["st"] = stat
                    rec["tb"] = table
            # 按已损失生命分档增减威力(damage_rule 10):彗星/垂死反击/燃尽/血契。
            # dam_para=[基础威力, 每档万分比, 每档威力增减, 0自己/1敌方]。
            if e.get("damage_rule") == 10 and len(dp) >= 4:
                rec["hsp"], rec["hpw"], rec["ht"] = dp[1], dp[2], dp[3]
            # 条件加威力(damage_rule 29):破罐破摔/急中生智(自己减益)、
            # 拆礼物/极寒领域/星痕(敌方萌化/冻结/印记)。
            # dam_para=[基础威力, 目标, 条件(buff id 或 2减益/26印记), _, 加威力]。
            if e.get("damage_rule") == 29 and len(dp) >= 5:
                rec["ct"] = dp[1]
                cond = dp[2]
                if cond >= 100000:
                    rec["cb"] = cond
                else:
                    rec["ck"] = cond
                rec["cpow"] = dp[4]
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
            "em": r.get("max_energy", 0),
        }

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
    # 特性描述里的天气条件(冰雪魂魄「暴风雪时冰系威力+100%」等),挂到同名特性 buff 上。
    feature_weather = {}
    for sk in rows("SKILL_CONF.json").values():
        if sk.get("type") != 2 or sk.get("target_type") != 9:
            continue
        d = re.sub(r"<[^>]+>", "", sk.get("desc") or "")
        m = re.search(r"天气为(.+?)时", d)
        wid = weather_id_of(m.group(1)) if m else 0
        if wid and sk.get("name"):
            feature_weather[(sk.get("name") or "").strip()] = wid
    # 「先于敌方攻击」类效果:被动的顺风/破空、主动扇风的临时 buff、风起印记等都只在先手时生效。
    # 从技能 skill_result 反查对应 BUFF_CONF id,再补扫 buff 自身描述(如「如果攻击先出手」),
    # 标记后伤害预估才按双方速度决定是否计入。
    buff_conf = {e.get("id"): e for e in rows("BUFF_CONF.json").values() if e.get("id")}
    buff_ids = set(buff_conf)
    effect_conf = {e.get("id"): e for e in rows("EFFECT_CONF.json").values() if e.get("id")}

    def buff_ids_in_effect(eid):
        """特性被动技能的 skill_result 可能挂 EFFECT_CONF,真正的自身 buff 在该效果的 params 里。"""
        ids = set()
        if eid in buff_conf:
            ids.add(eid)
        eff = effect_conf.get(eid)
        if eff:
            for para in (eff.get("effect_param") or []):
                for value in (para.get("params") or []):
                    if value in buff_conf:
                        ids.add(value)
        return ids

    first_buff_ids, first_buff_desc = set(), {}
    first_words = ("先于", "先手攻击", "先出手", "先手造成")
    skip_words = ("获得先手", "先手+", "先手-", "先手效果")

    def is_first_desc(s):
        return any(w in s for w in first_words) and not any(w in s for w in skip_words)

    for s in rows("SKILL_CONF.json").values():
        d = re.sub(r"<[^>]+>", "", s.get("desc") or "")
        if not is_first_desc(d):
            continue
        for sr in (s.get("skill_result") or []):
            eid = sr.get("effect_id")
            if eid in buff_ids:
                first_buff_ids.add(eid)
                first_buff_desc.setdefault(eid, d.strip())
    for e in rows("BUFF_CONF.json").values():
        bid = e.get("id")
        d = re.sub(r"<[^>]+>", "", e.get("desc") or "")
        if bid in buff_ids and is_first_desc(d):
            first_buff_ids.add(bid)
            first_buff_desc.setdefault(bid, d.strip())
    # 敌方施加的 buff(如冰钻给对面的冰钻层数 20340060)即使与特性同名,也不能算自身特性。
    # effect_order=4 是施加 buff:param[0]=3 敌方 / 1 自身。
    enemy_buff_ids = set()
    for e in rows("EFFECT_CONF.json").values():
        if e.get("effect_order") != 4:
            continue
        ps = [(p.get("params") or []) for p in (e.get("effect_param") or [])]
        if len(ps) >= 2 and ps[0] and ps[0][0] != 1 and ps[1] and ps[1][0] in buff_ids:
            enemy_buff_ids.add(ps[1][0])
    # 被动自身直接下发的同名 buff(如冰钻 20630190):即使没有数值效果,也要作为特性展示。
    direct_traits = {}
    for s in rows("SKILL_CONF.json").values():
        if s.get("type") != 2 or s.get("target_type") != 9:
            continue
        nm = (s.get("name") or "").strip()
        if not nm:
            continue
        d = re.sub(r"<[^>]+>", "", s.get("desc") or "").strip()
        for sr in (s.get("skill_result") or []):
            for eid in buff_ids_in_effect(sr.get("effect_id")):
                b = buff_conf.get(eid)
                if b and (b.get("name") or "").strip() == nm:
                    direct_traits[eid] = d
    # 特性固有先手 buff:pet_feature 指向的被动技能 target_type=9(自身),其 skill_result
    # 里的先手 buff 即使服务器尚未下发,也应按先手条件静态计入(顺风/破空;咔咔冲刺的连击
    # 效果 order43 暂未建模)。同 ID/同名去重在 Go 侧做。
    feature_first = {}
    for s in rows("SKILL_CONF.json").values():
        if s.get("type") != 2 or s.get("target_type") != 9:
            continue
        d = re.sub(r"<[^>]+>", "", s.get("desc") or "")
        if not is_first_desc(d):
            continue
        ids = [sr.get("effect_id") for sr in (s.get("skill_result") or [])
               if sr.get("effect_id") in first_buff_ids]
        if ids:
            feature_first[s.get("id")] = ids
    for r in rows("PETBASE_CONF.json").values():
        pid, feat = r.get("id"), r.get("pet_feature")
        ids = feature_first.get(feat)
        if pid and ids and str(pid) in pb:
            pb[str(pid)]["ff"] = ids
    # 特性每次入场下发的自身属性 buff(如音速犬专注力 +10%×10):
    # pet_feature 被动技能(type=2,target_type=9)描述含「入场/登场」,其 skill_result
    # 中的属性 buff 按 BUFF_CONF.add_max 层数静态补入;服务器快照已带同效果时 Go 侧去重。
    # 只取有属性/威力乘区的 buff(order93 迸发另由 burstPending 处理)。
    bbmap0 = {str(e.get("id")): e for e in rows("BUFFBASE_CONF.json").values() if e.get("id")}
    stat_codes = {6, 29, 30, 31, 32, 33, 34, 35, 36}

    def entry_stack(eid):
        b = buff_conf.get(eid)
        if not b:
            return 0
        for base in (b.get("buff_base_ids") or []):
            bb = bbmap0.get(str(base))
            if not bb or bb.get("buffbase_order") != 1:  # 只认属性等级(order1),order93 迸发的固定参数位会误命中 6
                continue
            ps = ((bb.get("buffbase_param") or [{}])[0].get("params") or [])
            if ps and ps[0] in stat_codes:
                return max(1, int(b.get("add_max") or 1))
        return 0

    feature_entry = {}
    for s in rows("SKILL_CONF.json").values():
        if s.get("type") != 2 or s.get("target_type") != 9:
            continue
        d = re.sub(r"<[^>]+>", "", s.get("desc") or "")
        if "入场" not in d and "登场" not in d:
            continue
        # 只有「入场首回合/首次/下一次」这类一次性特性才静态补入 fe;
        # 「入场时获得…永久/每次」由服务器 buff 持续下发,不能按一回合处理。
        if not any(w in d for w in ("首回合", "首次", "第一回合", "首个回合", "下一次")):
            continue
        ids = []
        for sr in (s.get("skill_result") or []):
            stk = entry_stack(sr.get("effect_id"))
            if stk:
                ids.append([sr.get("effect_id"), stk])
        if ids:
            feature_entry[s.get("id")] = ids
    for r in rows("PETBASE_CONF.json").values():
        pid, feat = r.get("id"), r.get("pet_feature")
        ids = feature_entry.get(feat)
        if pid and ids and str(pid) in pb:
            pb[str(pid)]["fe"] = ids
    # 特性技能中文名:前端用「同名 buff = 自身特性」兜底,避免 buff_id 被敌方效果引用时误判成普通增减益。
    feature_skill_names = {
        s.get("id"): (s.get("name") or "").strip()
        for s in rows("SKILL_CONF.json").values() if s.get("type") == 2
    }
    for r in rows("PETBASE_CONF.json").values():
        pid, feat = r.get("id"), r.get("pet_feature")
        nm = feature_skill_names.get(feat)
        if pid and nm and str(pid) in pb:
            pb[str(pid)]["fn"] = nm
    dump("petbase_battle.json", pb)
    bbmap = {str(e.get("id")): e for e in rows("BUFFBASE_CONF.json").values() if e.get("id")}
    # 特性被动技能的 effect_id 常常是无名内部 buff(目空 20230910、夺目 20230911 等),
    # 数据表没有 name/desc,前端只能从乘区猜出错误的「普通系威力+25%」。
    # 这里按「该 effect_id 只被一个特性引用」补上特性名/描述,让徽章显示真实特性。
    feature_effect_meta = {}
    feature_ids = {r.get("pet_feature") for r in rows("PETBASE_CONF.json").values() if r.get("pet_feature")}
    feature_skills = [s for s in rows("SKILL_CONF.json").values() if s.get("id") in feature_ids]
    # 第一轮:特性技能直接挂的 buff 优先(目空 200075 -> 20230910);
    # 第二轮才展开复合效果,且不覆盖第一轮,避免「夺目」通过通用效果间接引用时抢走名字。
    for s in feature_skills:
        nm = (s.get("name") or "").strip()
        if not nm:
            continue
        d = re.sub(r"<[^>]+>", "", s.get("desc") or "").strip()
        for sr in (s.get("skill_result") or []):
            eid = sr.get("effect_id")
            if eid in buff_conf:
                feature_effect_meta.setdefault(eid, (nm, d))
    for s in feature_skills:
        nm = (s.get("name") or "").strip()
        if not nm:
            continue
        d = re.sub(r"<[^>]+>", "", s.get("desc") or "").strip()
        for sr in (s.get("skill_result") or []):
            for eid in buff_ids_in_effect(sr.get("effect_id")):
                feature_effect_meta.setdefault(eid, (nm, d))
    # 其余被动技能也补名,但只填空缺,不能覆盖上面 pet_feature 的直接归属
    # (夺目通过通用效果间接引用 20230910 时不能把「目空」改名)。
    for s in rows("SKILL_CONF.json").values():
        if s.get("type") != 2 or s.get("target_type") != 9:
            continue
        nm = (s.get("name") or "").strip()
        if not nm:
            continue
        d = re.sub(r"<[^>]+>", "", s.get("desc") or "").strip()
        for sr in (s.get("skill_result") or []):
            for eid in buff_ids_in_effect(sr.get("effect_id")):
                feature_effect_meta.setdefault(eid, (nm, d))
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
                # 35/36 防等级降低(公式分子)参与伤害;6 速度→su 百分比/sf 固定值(仅速度判定用)。
                # 速度码 6 有两种量纲:>=100 为万分比(500=5%),<100 为固定点数(减速印记 -10)。
                # 2-5(直接百分比增减)语义未验证,不进公式(误加曾致伤害预估虚高)。
                code, val2 = val(0), val(2)
                key = {29: "a", 30: "m", 31: "pu", 32: "mu", 33: "ad", 34: "mad", 35: "pd", 36: "md"}.get(code)
                if key:
                    eff[key] = eff.get(key, 0) + val2
                elif code == 6:
                    skey = "su" if abs(val2) >= 100 else "sf"
                    eff[skey] = eff.get(skey, 0) + val2
            elif order == 21:  # 本次技能威力%
                eff["pp"] = eff.get("pp", 0) + val(3)
            elif order == 23:  # 威力:mode1 百分比 / mode2 固定值;param[0]=限定系别(可为多系列表,0/空=全部)
                elems = [x for x in (ps[0] if ps else []) if isinstance(x, int) and 1 <= x <= 21 and x != 0]
                mode, v = val(4), val(5)
                if mode == 1:
                    if elems:
                        ep = eff.setdefault("ep", {})
                        for elem in elems:
                            ep[str(elem)] = ep.get(str(elem), 0) + v
                    else:
                        eff["pp"] = eff.get("pp", 0) + v
                elif mode == 2:
                    if elems:
                        ea = eff.setdefault("ea", {})
                        for elem in elems:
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
            elif order == 93:  # 迸发:被动授予攻击技能“入场首次行动”加威力(p3=0 不限技能)
                elem, skill_id, mode, v = val(0), val(3), val(4), val(5)
                if skill_id == 0:
                    # 任意形态的「攻击技能获得迸发」(含生物电 能耗-2 / 超负荷 敌方能耗+1 等),
                    # 触发时算一次生效过的迸发(雷暴累计用)。
                    eff["bq"] = True
                    if mode == 1 and v:
                        eff["bp"] = eff.get("bp", 0) + v
                        if elem:
                            eff["be"] = elem
            elif order == 64:
                # 指定技能固定加威力(超级糖果 20640890:+60;mode7/type1/value=param[4])。
                # 其他 mode(能耗/连击/百分比/条件 buff)暂不建模,避免误加威力。
                mode, kind, v = val(0), val(2), val(4)
                skills = ps[1] if len(ps) > 1 else []
                if mode == 7 and kind == 1 and isinstance(v, int) and v:
                    spw = eff.setdefault("spw", {})
                    for sid in skills:
                        if isinstance(sid, int) and sid > 0:
                            spw[str(sid)] = spw.get(str(sid), 0) + v
        nm = (e.get("name") or "").strip()
        if not nm and bid in feature_effect_meta:
            nm = feature_effect_meta[bid][0]
        direct = bid in direct_traits
        btype = e.get("type")
        is_debuff, is_mark = btype == 2, btype == 4
        is_gain = btype == 1  # 「增益」:增加属性/威力/连击、降能耗、吸血、过载等(不含印记/特性/其他)
        if is_gain:
            eff["g"] = True
        # 龙系蓄力状态(order88;20880010 物攻侧/20880020 魔攻侧):没有名称和数值,单独入表供 UI 展示。
        is_charge = bid in {20880010, 20880020}
        if is_charge:
            eff["n"] = "蓄力"
            eff["d"] = "精灵蓄力中,下回合释放蓄力技能"
            eff["ch"] = True
        if not eff and not direct and not is_debuff and not is_mark and not is_charge:
            continue  # 无伤害/属性贡献、也不是自身特性/减益/印记的不入表
        if nm:
            eff["n"] = nm  # buff 中文名(PVP 界面徽章用)
            wcond = feature_weather.get(nm)
            if wcond and nm in feature_names:
                eff["w"] = wcond  # 天气条件:不匹配时不生效
                eff["t"] = True
            # 同名敌方层数(冰钻 20340060)不算特性;被动自身直接 buff(冰钻 20630190)算。
            if direct or (nm in feature_names and bid not in enemy_buff_ids):
                eff["t"] = True  # 特性/被动技能 buff:前端单独展示,不再拆成力增/魔增
        if is_debuff:
            eff["db"] = True  # BUFF_CONF.type=2:减益(萌化/冻结/中毒等)
        if is_mark:
            eff["mk"] = True  # BUFF_CONF.type=4:印记/标记
        if bid in first_buff_ids:
            # 只标记真正带伤害贡献的 buff(属性/威力/减伤),纯说明性 buff 不参与。
            if any(eff.get(k) for k in ("a", "m", "ad", "mad", "pu", "mu", "pd", "md",
                                        "pp", "pf", "ep", "ea", "dr", "ca", "cp", "cf")):
                eff["f"] = True  # 仅先手时生效(顺风/破空/风起印记等)
        desc = re.sub(r"<[^>]+>", "", e.get("desc") or "").strip()
        if not desc:
            desc = first_buff_desc.get(bid, "")
        if not desc and direct:
            desc = direct_traits.get(bid, "")
        if not desc and bid in feature_effect_meta:
            desc = feature_effect_meta[bid][1]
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

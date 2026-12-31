"""提取宠物展示需要的 id->中文名 精简表，输出到 internal/gamedata/data/names.json。

数据全部来自本机解包目录(scripts/unpack.sh 从游戏 pak 导出,默认 E:/emoding/parsed):
- 名称表: ScriptC/Data/Bin 下游戏自有二进制配置,读 scripts/bin2json.py 解出的
          BinDataCompressed/*.json(unpack.sh 已自动解码;`.bytes`+`.non`+dev_CN 本地化):
  - 种类:   MONSTER_CONF + PET_CONF      id -> name
  - 性格:   AUDIO_NATURE_CONF            nature_id -> name
  - 奖牌:   MEDAL_CONF                   id -> {name, desc}
  - 系别/天分/标记/特长: PET_FILTER_CONF 的 filter_enum_value -> filter_desc / PET_TALENT_CONF
- 枚举/opcode: 游戏描述符 all.pb(ZoneSvrCmd、SkillDamType 等),经 scripts/pbdesc.py 读取。

opcode/枚举与字段号(internal/pb)同出 all.pb(见 gen_proto.py),与 internal/pb 天然同版本。
运行(需 uv 管理的 protobuf 依赖):  uv run python scripts/gen_gamedata.py
更新到新版本游戏:重跑 scripts/unpack.sh 刷新解包目录再跑本脚本(原因见 docs/data.md)。
"""
import json
import os
import re
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import pbdesc      # 读 all.pb 描述符(依赖 protobuf,uv 管理)

# 名称表:解包目录的游戏二进制配置(ScriptC/Data/Bin);opcode/枚举:游戏描述符 all.pb。
PARSED = os.environ.get("ROCOM_PARSED", r"E:\emoding\parsed")
BIN_DIR = os.path.join(PARSED, "NRC", "Content", "ScriptC", "Data", "Bin")
ALL_PB = os.path.join(PARSED, "NRC", "Content", "ScriptC", "Data", "PB", "all.pb")
OUT = "internal/gamedata/data"

_FDS = pbdesc.load(ALL_PB)  # 描述符只读一次,enum_dim/opcodes 共用


def rows(table):
    """读一张表已解码的 JSON(scripts/bin2json.py 产出,紧邻 .bytes)为 {id字符串: 行}。"""
    base = table[:-5] if table.endswith(".json") else table
    path = os.path.join(BIN_DIR, "BinDataCompressed", base + ".json")
    if not os.path.exists(path):
        sys.exit(f"缺解码 JSON: {path}\n请先跑 scripts/unpack.sh(或 scripts/bin2json.py)解码 .bytes。")
    with open(path, encoding="utf-8") as f:
        return json.load(f)["RocoDataRows"]


def texkey(ref):
    """从 UE 资产引用 <Cls>'/Game/.../Dir/NAME.NAME' 抠出原始文件名 NAME(PaperSprite/Texture2D 皆可)。"""
    if not isinstance(ref, str):
        return None
    m = re.search(r"/Game/.*/([^/.']+)\.", ref)
    return m.group(1) if m else None


# PET_FILTER 按 enum 名分组: {enum_name: {value_name: desc}};并记录带图标的值 -> 图标原始文件名。
filter_groups = {}
filter_iconed = {}  # {enum_name: {value_name: icon_文件名}}——用于筛选图标索引(只收录有图标者)
for r in rows("PET_FILTER_CONF.json").values():
    en = r.get("filter_enum_name")
    if en:
        filter_groups.setdefault(en, {})[r.get("filter_enum_value")] = r.get("filter_desc")
        if texkey(r.get("filter_icon")):
            filter_iconed.setdefault(en, {})[r.get("filter_enum_value")] = texkey(r.get("filter_icon"))


def enum_dim(enum_name):
    """组合 all.pb 枚举(名->int)与 filter(名->中文)得到 {int: 中文}。"""
    name2int = pbdesc.enum(_FDS, enum_name)
    out = {}
    for vname, desc in filter_groups.get(enum_name, {}).items():
        if vname in name2int:
            out[str(name2int[vname])] = desc
    return out


def enum_icon(enum_name):
    """带图标的枚举整数值 -> 图标原始文件名。webp 保持原始解包文件名(见 gen_icons.py),
    Go 侧据此拼 filter/<原名>.webp。"""
    name2int = pbdesc.enum(_FDS, enum_name)
    out = {}
    for vname, iconname in filter_iconed.get(enum_name, {}).items():
        if vname in name2int:
            out[str(name2int[vname])] = iconname
    return out


def id_icons(table, id_field, icon_field):
    """CONF 行 -> {str(id): 图标原始文件名}(id_field→id,icon_field→资产引用)。
    用于 blood/medal 索引;webp 保持原名,Go 侧拼 <组>/<原名>.webp。"""
    out = {}
    for r in rows(table).values():
        i, k = r.get(id_field), texkey(r.get(icon_field))
        if i is not None and k:
            out[str(int(i))] = k
    return out


def id_names(table, id_field, name_field):
    """CONF 行 -> {str(id): 中文名}(与 id_icons 同键,供图标旁配名)。"""
    out = {}
    for r in rows(table).values():
        i, n = r.get(id_field), r.get(name_field)
        if i is not None and n:
            out[str(int(i))] = n
    return out


# static 组图标:人工挑选的杂项精灵(与 gen_icons.py 的 STATIC 同一批文件),语义键 -> 原始文件名。
# 非 CONF 派生,故就地登记;webp 保持原名(见 gen_icons.py),Go 侧拼 static/<原名>.webp。
STATIC_ICONS = {
    "shiny":          "img_yisetubian_png",   # 异色
    "colorful":       "img_bolitubian_png",   # 炫彩
    "shiny_colorful": "img_yisexuancai_png",  # 异色炫彩(两者兼具)
    "pollution":      "img_emeng_png",        # 污染
    "partner_frame":  "img_collect_png",      # 伙伴标记外框
}


# 种类名：常规宠物在 MONSTER_CONF，彩蛋/特殊宠物在 PET_CONF，两表 id 不重叠，合并取用。
species = {k: v["name"] for k, v in rows("MONSTER_CONF.json").items() if v.get("name")}
species.update({k: v["name"] for k, v in rows("PET_CONF.json").items() if v.get("name")})


# ---- 宠物图片索引 ----
# 链路: conf_id(MONSTER/PET 行) --base_id--> PETBASE 基础形态 --> 头像/全身图文件名。
#   头像取自 MODEL_CONF(经 PETBASE.model_conf 关联)的 icon/big_icon;全身图取自 PETBASE.JL_res。
#   文件名【不能用 id 拼】(728 个形态共用他人头像,如 3228 用 3012),故存表;
#   Go 侧按固定目录(HeadIcon/BigHeadIcon256/Pet1024/Pet256)拼出 .webp 路径。
_petbase = rows("PETBASE_CONF.json")
_model = rows("MODEL_CONF.json")

# 图鉴条目(book)的主形态是 include_petbase_id 首组首项;其余组是异色/首领/剧情等附加形态。
# 候选只认当前图鉴中主形态为一阶的条目,剧情王形态(如鸭吉吉国王 4012)因此被排除。
_handbook_first = set()
for _h in rows("PET_HANDBOOK.json").values():
    _groups = _h.get("include_petbase_id") or []
    _ids = (_groups[0].get("petbase_id") or []) if _groups else []
    if _ids:
        _handbook_first.add(int(_ids[0]))

# images: petbase_id -> {h:小头像 b:大头像 p:全身图 ps:全身缩略}(全身图去掉 JL_ 前缀省字节)。
#   异色变体 sh/sb/sps(头像形如 3010_1,全身图形如 JL_<拼音>_yise)仅在与普通版不同时收录;
#   多数宠物异色复用普通美术(shiny_icon==icon、无 JL_shiny_res),不会产生 sh/sb/sps。
def _strip_jl(s):
    return s[3:] if s and s.startswith("JL_") else s


images = {}
for pid, p in _petbase.items():
    m = _model.get(str(p.get("model_conf"))) or {}
    entry = {}
    head = texkey(m.get("icon") or m.get("small_icon") or m.get("ui_icon"))
    big = texkey(m.get("big_icon"))
    portrait = texkey(p.get("JL_res"))
    portrait_s = _strip_jl(texkey(p.get("JL_small_res")))
    if head:
        entry["h"] = head
    if big:
        entry["b"] = big
    if portrait:
        entry["p"] = _strip_jl(portrait)
    if portrait_s:
        entry["ps"] = portrait_s
    # 异色变体(仅当与普通版不同):小头像/大头像/全身缩略。
    sh = texkey(m.get("shiny_icon"))
    sb = texkey(m.get("big_shiny_icon"))
    sps = _strip_jl(texkey(p.get("JL_small_shiny_res")))
    if sh and sh != head:
        entry["sh"] = sh
    if sb and sb != big:
        entry["sb"] = sb
    if sps and sps != portrait_s:
        entry["sps"] = sps
    if entry:
        images[pid] = entry

# image_base: conf_id -> base_id(petbase),仅当与自身不同;base==自身者 Go 侧回退直查 images。
image_base = {}
for src in ("MONSTER_CONF.json", "PET_CONF.json"):
    for cid, r in rows(src).items():
        b = r.get("base_id")
        if b is not None and str(b) != cid:
            image_base.setdefault(cid, b)

# petbase: petbase_id -> {n:名称 b:图鉴编号 f:形态名 s:进化阶段 e:进化链分组
#   hl/hh:身高下/上限 wl/wh:体重下/上限(原始整数,与 PetData.height/weight 同单位)}。
#   宠物当前形态由 PetData.base_conf_id 直接给出(指向当前 petbase),据此取当前名称/头像/图鉴;
#   conf_id 只指向该线一阶 base,evolved 宠物若用 conf_id 会显示成基础形态。
#   进化链分组 e 由下方连通分量重建(非直接用 pet_evolution_id),Go 侧按 e 分组、stage 排序还原整条链。
#   身高/体重范围逐形态不同(base 越进化数值越大),用于列表 tooltip 显示区间与当前值百分位。
# 进化链分组(重建)。游戏原始的 pet_evolution_id 分组有两个问题:
#   ① 分支进化只跟单条路径——果冻→抹茶布丁,漏掉同为二阶的椰浆布丁/熔岩布丁;
#   ② 把共享"身份背景"的 NPC 混进链——珂赛特老师(背景=厉毒修萝)、希露德老师(背景=公平鸽),
#      以及小游戏变形/剧情/测试/首领(boss)等复制形态,它们与真实图鉴形态同组。
# 真实图鉴形态判据 _real:有图鉴编号(pictorial_book_id)且 petbase_id 在常规区间(<1e7)。
#   * 不能用 legal_petbase==1:传说宠整条链(里奥→灵羽勇士→圣羽翼王、小帕尔→…→龙息帕尔等)
#     legal 均为空,会被整条漏掉。
#   * 有图鉴号:排除无图鉴的纯 NPC(珂赛特老师/希露德老师/药炉,book=None)。
#   * <1e7:排除复制形态——它们虽照抄了图鉴号,但 petbase_id 落在 1.3e7~1.9e7 特殊区间
#     (如"迪莫"16000004、"钨丝贝贝(S2剧情骑乘专用)"19000008、"深渊罗隐"13000169);真实形态
#     的 petbase_id 都是几千量级。
# 对 _real 形态按两类无向边求连通分量:evolution_pet_id(该形态可进化成的目标,含全部分支)
#   + 原 pet_evolution_id(同组互联,兜底季节地区形态)。每个含 ≥2 形态的分量即一条完整进化链
#   (取分量内最小 petbase_id 作分组号);单形态(含 boss/特殊形态如"霜翼领主")不入链。
_real = {int(pid) for pid, p in _petbase.items()
         if p.get("pictorial_book_id") and int(pid) < 10_000_000}
_adj = {pid: set() for pid in _real}
for pid, p in _petbase.items():
    pid = int(pid)
    if pid not in _real:
        continue
    for t in p.get("evolution_pet_id") or []:  # 进化目标(含分支)
        if int(t) in _real:
            _adj[pid].add(int(t))
            _adj[int(t)].add(pid)
    ev = p.get("pet_evolution_id")             # 原分组(兜底,如季节地区形态)
    if isinstance(ev, list) and ev:
        _adj.setdefault(("g", ev[0]), set()).add(pid)  # 用组节点把同组成员连成星形
        _adj[pid].add(("g", ev[0]))
_seen, chain_group = set(), {}
for pid in _real:
    if pid in _seen:
        continue
    stack, comp = [pid], []
    while stack:  # DFS 连通分量(组节点只作桥,不计入成员)
        x = stack.pop()
        if x in _seen:
            continue
        _seen.add(x)
        if not isinstance(x, tuple):
            comp.append(x)
        stack.extend(_adj[x] - _seen)
    if len(comp) >= 2:
        g = min(comp)
        for x in comp:
            chain_group[x] = g

petbase = {}
for pid, p in _petbase.items():
    name = p.get("name")
    if not name:
        continue
    e = {"n": name}
    if p.get("pictorial_book_id"):
        e["b"] = p["pictorial_book_id"]
    if p.get("form"):
        e["f"] = p["form"]
    if p.get("stage"):
        e["s"] = p["stage"]
    if p.get("stage") == 1 and int(pid) in _handbook_first:
        e["hf"] = 1  # 当前图鉴主形态且为一阶(候选内精灵过滤用)
    if int(pid) in chain_group:
        e["e"] = chain_group[int(pid)]
    eg = p.get("egg_group")
    if eg:  # 蛋组编号列表(1~2 个),对应 egg_group 表的 id
        e["eg"] = eg
    for src, dst in (("height_low", "hl"), ("height_high", "hh"),
                     ("weight_low", "wl"), ("weight_high", "wh")):
        if p.get(src):
            e[dst] = p[src]
    # 图鉴详情需要的附加字段
    ut = p.get("unit_type")
    if ut:
        e["ut"] = ut  # 属性(系别)列表
    # 六维种族值
    for src, dst in (("hp_max_race", "hp"), ("phy_attack_race", "atk"),
                     ("phy_defence_race", "def"), ("spe_attack_race", "spatk"),
                     ("spe_defence_race", "spdef"), ("speed_race", "spd"),
                     ("SUM_race", "sum")):
        if p.get(src):
            e[dst] = p[src]
    # 描述/栖息地/公母比
    if p.get("description"):
        e["desc"] = p["description"]
    if p.get("habit_1"):
        e["habit"] = p["habit_1"]
    if p.get("proportion_male") is not None:
        e["pm"] = p["proportion_male"]  # 公比例(0-10,分母10)
    # 特性
    if p.get("pet_feature"):
        e["ft"] = p["pet_feature"]
    petbase[pid] = e


# ---- 技能数据(图鉴详情用) ----
# 从 LEVEL_SKILL_CONF + SKILL_CONF 提取每只宠物的等级技能、技能石技能、血脉技能。
# 为控制 names.json 体积,只存 id + 名称 + 系别 + 简要描述(前 40 字)。
_skill_conf = rows("SKILL_CONF.json")
_level_skill = rows("LEVEL_SKILL_CONF.json")

def _skill_brief(sid):
    """从 SKILL_CONF 取技能简要信息:{n:名称, t:系别, d:描述(截断)}。"""
    sk = _skill_conf.get(str(sid))
    if not sk:
        return None
    out = {"n": sk.get("name", "")}
    if sk.get("skill_dam_type"):
        out["t"] = sk["skill_dam_type"]
    desc = sk.get("desc", "")
    if desc:
        out["d"] = desc[:60]
    return out

# petbase_skills: petbase_id -> {ls:[等级技能], ms:[技能石技能], bs:[血脉技能]}
petbase_skills = {}
for sid_str, ls_row in _level_skill.items():
    # LEVEL_SKILL_CONF 的 id 与 PETBASE_CONF.id 对应(3004 = 迪莫)
    pid = sid_str
    if pid not in petbase:
        continue
    entry = {}
    # 等级技能
    level_skills = ls_row.get("level", [])
    if level_skills:
        ls = []
        for s in level_skills:
            lv = s.get("level_point")
            param = s.get("param")
            if not param:
                continue
            brief = _skill_brief(param)
            if not brief:
                continue
            item = {"id": int(param), "lv": lv, "n": brief["n"]}
            if "t" in brief:
                item["t"] = brief["t"]
            if "d" in brief:
                item["d"] = brief["d"]
            ls.append(item)
        if ls:
            entry["ls"] = ls
    # 技能石技能
    machine_skills = ls_row.get("machine_skill_group", [])
    if machine_skills:
        ms = []
        for s in machine_skills:
            mid = s.get("machine_skill_id")
            mname = s.get("machine_skill_name")
            if not mid:
                continue
            brief = _skill_brief(mid)
            item = {"id": int(mid), "n": mname or (brief["n"] if brief else "")}
            if brief and "t" in brief:
                item["t"] = brief["t"]
            if brief and "d" in brief:
                item["d"] = brief["d"]
            ms.append(item)
        if ms:
            entry["ms"] = ms
    # 血脉技能
    blood_skills = []
    for k, v in ls_row.items():
        if k.startswith("blood_skill_") and k != "blood_skill_level_point":
            type_name = k.replace("blood_skill_", "")
            bid = v
            if not bid:
                continue
            brief = _skill_brief(bid)
            if not brief:
                continue
            item = {"id": int(bid), "type": type_name, "n": brief["n"]}
            if "t" in brief:
                item["t"] = brief["t"]
            if "d" in brief:
                item["d"] = brief["d"]
            blood_skills.append(item)
    if blood_skills:
        entry["bs"] = blood_skills
    if entry:
        petbase_skills[pid] = entry

# 特性名称(用于图鉴展示)
_feature_names = {}
for k, v in rows("OWL_FEATURE_CONF.json").items():
    if v.get("name"):
        _feature_names[k] = v["name"]

# ---- 野生宠物 NPC(实时地图的野生宠物图层,见 docs/data.md 3.5)----
# 大世界里的野生宠物是 NPC 实体:NPC_CONF 行经 traverse_data_param 外键指向 PETBASE_CONF
# (10782→3758 珀尔鼬),据此拿到形态名与头像。只收**可丢球捕捉**的行
# (throwing_interact_type 1=普通野生 / 4=首领;其余映射到 petbase 的行是剧情/家园装饰 NPC,
# 不会作为野生宠刷出),1483 行约 19KB。
# 注:实体是不是野生宠**不靠这张表判**(靠实体自带 height/weight,见 scene.NpcActor.IsWildPet),
# 表只用于显示名称/头像;表里没有的行照样显示,只是没名字。
npc_pets = {k: v["traverse_data_param"][0] for k, v in rows("NPC_CONF.json").items()
            if v.get("throwing_interact_type") in (1, 4)
            and v.get("traverse_data_param") and str(v["traverse_data_param"][0]) in _petbase}

# 其中的**首领**(throwing_interact_type=4:祭礼巨像/女王蜂/钻石蜗/风暴战犬…)另出一张表。
# 它们的 AOI 下发距离比普通野生宠远得多(实测 128-176m,普通的是 80m,见 docs/data.md 3.7),
# 涂地若把「玩家↔首领」也算成扫过,会把中间那段其实没下发过普通野生宠的地方一并涂上,
# 故涂地跳过首领(见 docs/data.md 3.8);地图标记不受影响。
npc_bosses = sorted(int(k) for k, v in rows("NPC_CONF.json").items()
                    if v.get("throwing_interact_type") == 4)

# 采集物 NPC(实时地图「采集物」图层):NPC_CONF.genre 26=矿物、27=植物/花
# (50900-50926 黄/蓝/紫/冰晶矿;50041 向阳花、65590 洋红珊瑚等)。实体同样走 0x014a/0x0413/0x0414
# 的 AOI 下发,靠近才出现;这里只给 cfg_id -> 类别/名称,坐标由实体自己带。
GATHER_GENRES = {26: "ore", 27: "plant"}
gather_npcs = {
    k: {"k": GATHER_GENRES[v["genre"]], "n": v.get("name", "")}
    for k, v in rows("NPC_CONF.json").items()
    if v.get("genre") in GATHER_GENRES
}

# ---- 炫彩(MDT_GLASS / GlassInfo)的外观描述 ----
# 「炫彩」= PetData.mutation_type 的 bit3(Enum.MutationDiffType.MDT_GLASS),与 glass_info 非空
# 严格等价(全部 pcap 363 只变异宠物零反例);glass_info 只是进一步说明**是哪一种**炫彩:
#   glass_type=GT_HIDDEN(2) → glass_value 是 HIDDEN_GLASS_CONF.id,给出隐藏炫彩名(暗夜拾光…);
#   glass_type=GT_COMMON(1) → glass_value 是打包的色号 (particle_id << 20) | color_id
#     (客户端 PetUtils.GetShineDataValue 按 20 位拆,见 UMG_Pet_DazzlingTips_C:ShowNormalGlassInfo),
#     分别查 PARTICLE_RANDOM_CONF(粒子:四角星…)与 COLOR_RANDOM_CONF(配色:亮X暗 - 浅紫橙…)。
# 隐藏炫彩名带富文本标记(<span color="#eebf31">暗夜拾光</>),剥掉标签只留文字。
glass_names = {k: re.sub(r"<[^>]*>", "", v["name"]).strip()
               for k, v in rows("HIDDEN_GLASS_CONF.json").items() if v.get("name")}
glass_colors = id_names("COLOR_RANDOM_CONF.json", "id", "name")
glass_particles = id_names("PARTICLE_RANDOM_CONF.json", "id", "name")

# 性格增减维度(权威表，按性格名匹配；维度编号 1生命 2物攻 3魔攻 4物防 5魔防 6速度)。
# NATURE_CONF 推导对个别性格(如平和)的 id 错位，故以名为准。
NATURE_TABLE = {
    "胆小": (6, 2), "急躁": (6, 4), "开朗": (6, 3), "莽撞": (6, 5), "热情": (6, 1),  # 速度增益
    "沉默": (1, 2), "忧郁": (1, 4), "平和": (1, 3), "粗心": (1, 5), "踏实": (1, 6),  # 生命增益
    "大胆": (2, 4), "固执": (2, 3), "调皮": (2, 5), "勇敢": (2, 6), "逞强": (2, 1),  # 物攻增益
    "稳重": (4, 2), "天真": (4, 3), "懒散": (4, 5), "悠闲": (4, 6), "坦率": (4, 1),  # 物防增益
    "聪明": (3, 2), "专注": (3, 4), "偏执": (3, 5), "冷静": (3, 6), "理性": (3, 1),  # 魔攻增益
    "警惕": (5, 2), "温顺": (5, 4), "害羞": (5, 3), "慎重": (5, 6), "焦虑": (5, 1),  # 魔防增益
}
nature_effect = {}
for k, v in rows("AUDIO_NATURE_CONF.json").items():
    if v.get("name") in NATURE_TABLE:
        pos, neg = NATURE_TABLE[v["name"]]
        nature_effect[k] = {"pos": pos, "neg": neg}

# 蛋组(繁殖组):PETBASE_CONF.egg_group 存编号列表,编号即 PET_LIKE_ELEMENT_CONF 的 id
#   (id 1~15 的 pet_like_reason 对应 all.pb 的 PetEggGroup 枚举 PEG_*;16+ 为繁殖组合标记,忽略)。
# 显示名用社区更流行的叫法(下表),游戏配置里的 editor_name1(策划编辑器标签,「名称:描述」格式)
#   仅取「:」后半作为描述保留。editor_name1 本身是官方 Bin 字段,非本地化 UI 串。
EGG_GROUP_NAMES = {
    1: "未发现", 2: "巨灵", 3: "两栖", 4: "昆虫", 5: "天空",
    6: "动物", 7: "妖精", 8: "植物", 9: "拟人", 10: "软体",
    11: "大地", 12: "魔力", 13: "海洋", 14: "龙", 15: "机械",
}
egg_group = {}
for k, v in rows("PET_LIKE_ELEMENT_CONF.json").items():
    gid = v.get("id")
    if gid not in EGG_GROUP_NAMES:  # 只收录 15 个正式蛋组
        continue
    raw = v.get("editor_name1") or ""
    desc = raw.split("：", 1)[1] if "：" in raw else raw  # 「名称:描述」取描述半
    egg_group[str(gid)] = {"name": EGG_GROUP_NAMES[gid], "desc": desc}

# ---- 场景与大地图(实时地图页) ----
# 协议 ZoneEnterSceneRsp / ZoneSceneTeleportNotify 同时给 scene_cfg_id 与 scene_res_cfg_id:
#   scenes:    scene_cfg_id     -> 场景名(SCENE_CONF)
#   scene_res: scene_res_cfg_id -> {n:名称, s:所属 scene_cfg_id}(SCENE_RES_CONF)
#   maps:      有大地图底图的 scene_res_cfg_id -> 投影参数(WORLD_MAP_BLOCK_CONF)
# 只有 4 个场景配了大地图(卡洛西亚大陆/魔法学院/家园室内/家园种植园),其余场景(副本、洞穴、
# 室内小场景)无底图,实时地图页只能显示场景名 + 原始坐标。
scenes = {k: v["scene_name"] for k, v in rows("SCENE_CONF.json").items() if v.get("scene_name")}
# scene_default_res: scene_cfg_id -> 该场景默认 scene_res_id(SCENE_CONF 主行)。移动包只带
# scene_cfg_id,当无法从进入/传送通知得知精确 res 时(如中途开抓、或旧库无缓存),据此兜底定位
# 底图。同 cfg 下的子场景(如魔法学院 10018 属 cfg 103)仍以通知/缓存的精确 res 为准。
scene_default_res = {k: int(v["scene_res_id"]) for k, v in rows("SCENE_CONF.json").items()
                     if v.get("scene_res_id")}
scene_res = {}
for k, v in rows("SCENE_RES_CONF.json").items():
    e = {"n": v.get("scene_res_name") or ""}
    if v.get("scene_id"):
        e["s"] = int(v["scene_id"])
    scene_res[k] = e

# 家园室内(30001)的底图按房屋等级分层(美术资源 Maps/30001/RoomLevel{1..5}),
# 选层用 ZoneEnterSceneRsp.home_room_level;其余场景一张整图。
HOME_INDOOR_RES, HOME_ROOM_LEVELS = 30001, 5

# 2026-10 之后的版本删掉了 WORLD_MAP_BLOCK_CONF.is_world_map:改用 SCENE_CONF.scene_load_type
# 兜底判断大世界(1=大世界,2=家园/室内),决定底图按 4096 还是 2048 输出。
# 一个 scene 可对应多个 res(如魔法学院 10018 与大陆 10003 同属 scene 103),故按 res→scene 映射。
scene_load = {int(v["id"]): int(v.get("scene_load_type") or 0)
              for v in rows("SCENE_CONF.json").values() if v.get("id")}
scene_world = {int(v["id"]): scene_load.get(int(v["scene_id"]), 0) == 1
               for v in rows("SCENE_RES_CONF.json").values()
               if v.get("id") and v.get("scene_id")}

maps = {}
for v in rows("WORLD_MAP_BLOCK_CONF.json").values():
    res = v.get("scene_res_id")
    if not res:  # id=999 是无场景的兜底行(只有雷达半径)
        continue
    # 1.120 起卡洛西亚大陆(10003)扩为 5x5:旧字段 map_center_position_xyz/side_length 仍停留在
    # 4x4(408000),客户端实际读新字段 map_position_xyz(左下角 leftBottomPos) + side_width/side_height
    # (510000,见 BigMapModuleData.SetMapConstData)。其余 4x4 地图两套字段算出的 ox/oy/side 完全一致。
    pos_xyz, sw, sh = v.get("map_position_xyz"), v.get("side_width"), v.get("side_height")
    if pos_xyz and sw and sh:
        lx, by = (float(t) for t in pos_xyz.strip().split(";")[:2])
        ox, oy, side = int(lx), int(by - int(sh)), int(sw)
    else:
        center, side = v.get("map_center_position_xyz"), v.get("side_length")
        if not (center and side):
            continue
        cx, cy = (float(t) for t in center.strip().split(";")[:2])
        side = int(side)
        ox, oy = int(cx - side / 2), int(cy - side / 2)
    maps[str(int(res))] = {
        "n": v.get("list_name", ""),
        "ox": ox,
        "oy": oy,
        "side": side,
        # 大世界保留瓦片原生边长(4x4=4096²,5x5=5120²);家园场景小,出 2048²。is_world_map 缺失时按场景类型兜底。
        "world": bool(v["is_world_map"]) if "is_world_map" in v else scene_world.get(int(res), False),
        **({"rooms": HOME_ROOM_LEVELS} if int(res) == HOME_INDOOR_RES else {}),
    }

# 分层地图(洞穴/室内层):LAYERED_WORLD_MAP_CONF。玩家进入洞穴/地下层时,地图把该层的独立切片
# (LayerMap 单张图)叠加到地表底图上,投影用该层自己的 camera_center + Ortho_width(而非底图的
# map_center/side_length)——因为层图是局部放大视图。同一坐标系(scene_res_id),坐标不变。
#
# 选层机制(见 docs/data.md 3.2):**服务器的区域进/出事件**(ZONE_SCENE_PLAY_ACTS_NOTIFY 里的
# enterted_catcher/left_catcher)给出玩家当前所在区域的 area_func_id,命中本表 area_func_id 即在该层
# (客户端 BigMapModuleData:GetCurMapLayerId 同此)。故本索引给每层带上 `afid`。
# 早前改用「位置点在 AREA_CONF 多边形内」近似,会在洞穴正上方的地表误命中(多边形只有 x/y,
# 而区域触发体是 3D 的),已废弃,多边形不再入库。
# 只收录有 map_resource(即有切片图)的层;地表条目(无图,用底图)跳过。
#
# 层的 scene_res:LAYERED 表有就用(洞穴层=10003);家园层该列为空,只能从其区域行补(=30001)。
# AREA_CONF/AREA_FUNC_CONF 在解包 Bin 目录(为 POI 坐标读取,见下方「大地图 POI」)。
area_conf = rows("AREA_CONF.json")
area_func = rows("AREA_FUNC_CONF.json")


# 层 id -> 该层区域所属 scene_res_id(用于填补 LAYERED 表 scene_res_id 为空的家园层=30001)。
def _extract_layer_res():
    af = {str(int(r["id"])): r for r in area_func.values()}
    ac = {str(int(r["id"])): r for r in area_conf.values()}
    out = {}
    for v in rows("LAYERED_WORLD_MAP_CONF.json").values():
        afid = v.get("area_func_id")
        fr = af.get(str(int(afid))) if afid else None
        if not fr:
            continue
        for aid in fr.get("area_id", []):
            arow = ac.get(str(int(aid)))
            res = int(arow.get("scene_res_id") or 0) if arow else 0
            if res:
                out[str(int(v["id"]))] = res
                break
    return out


layer_res = _extract_layer_res()
layers = {}
for v in rows("LAYERED_WORLD_MAP_CONF.json").values():
    img = v.get("map_resource")
    cc, ow = v.get("camera_center"), v.get("Ortho_width")
    if not (img and cc and ow):
        continue
    ow = int(ow)
    lid = str(int(v["id"]))
    # 所属 scene_res:优先 LAYERED 表,缺失(家园层)时从其区域行补(=30001)。
    lres = int(v.get("scene_res_id") or 0) or layer_res.get(lid, 0)
    layers[lid] = {
        "n": v.get("display_name", ""),
        "grp": v.get("map_layer_group"),     # 同组共享地表底图;组内 sort=1 地表、2+ 楼层
        "res": lres,
        "img": img,                          # 层切片 webp 文件名(保持原名,见 gen_bigmap.py)
        "ox": cc[0] - ow // 2,               # 层投影:同底图公式,参数换成 camera_center/Ortho_width
        "oy": cc[1] - ow // 2,
        "side": ow,
        "afid": int(v.get("area_func_id") or 0),  # 服务器区域进/出事件的 area_func_id,据此选层
    }

# ---- 大地图 POI(实时地图页的图标图层,见 docs/data.md 3.3)----
# WORLD_MAP_CONF 是「地图元素」表:每行一个可在大地图/罗盘显示的元素,带图标(npcicon_* /
# areaicon_* / npcicon_levelup)与文案(element_text_name),但**没有坐标**。坐标要再走两跳:
#   WORLD_MAP_CONF.npc_refresh_ids → NPC_REFRESH_CONTENT_CONF.refresh_param
#     refresh_type=1 → AREA_CONF[param].center_xyz          (炼金釜/魔力之源)
#     refresh_type=4 → SCENE_OBJECT_CONF[param].position_xyz(旧庇护所图层已移除,保留通用解算)
# 注意 SCENE_OBJECT_AWARD 与 SCENE_OBJECT_CONF **id 相同但含义不同**(前者是可采集物),别取错表。
#
# 图层清单(k=键 / n=中文 / icon=图标原始文件名,须在 gen_icons.py 的 WORLDMAP 组里 / on=默认开启 /
# collect=可收集图层:点带刷新点 id 参与收集判定,前端「收集模式」按此隐藏已收集的点)。
# 非白名单图层的 icon 同时是**匹配依据**:该图标出现在 WORLD_MAP_CONF 行的任意图标字段即算属于本图层。
POI_KINDS = [
    {"k": "mana",        "n": "魔力之源",       "icon": "Interestplace_Campinglan_png",         "on": True},
    {"k": "alchemy",     "n": "炼金釜",         "icon": "Alchemy_png",                          "on": True},
    {"k": "star_blue",   "n": "蓝色眠枭之星",   "icon": "img_miaoxianzhixing_lan_png",          "collect": True},
    {"k": "star_yellow", "n": "黄色眠枭之星",   "icon": "img_mianxiaozhixing_huang_png",        "collect": True},
    {"k": "star_purple", "n": "紫色眠枭之星",   "icon": "img_miaoxianzhixing_zi_png",           "collect": True},
    {"k": "part_bugu",   "n": "不咕钟零件",     "icon": "100946",                               "collect": True},
]

# 眠枭之星图层不走 WORLD_MAP 匹配,按 NPC_CONF id 白名单直取刷新行。口径 = 攻略/游戏总数:
# 一颗星 = 独立星 + 光点(交互后出一颗星)+ 石像(星星魔法命中后浮现一颗星,触碰收集;
# 本体不消失,判定特殊,见 docs/data.md 3.4)。
# 蓝 147 = 98(96@10003+2@10013 风眠圣所)+28+21;黄 228 = 138+55+35;紫 104 = 60+26+18。
# A1=蓝、A2=黄、A2-2=紫(WORLD_MAP 30000/30001/30004 的图标为 lan/huang/zi;靠
# NPC_CONF.min_map_disappear 反查发现这批 NPC——该字段名像「小地图消失距离」,实为
# WORLD_MAP_CONF.id 外键;石像无此绑定,从 NPC_PENDANT_CONF 的挂件星 npc_id 反推)。
# 明确**排除**(否则蓝会虚增到 224、黄 194,见 docs/data.md 3.3):
#   - 独立星里**刷新区域是多顶点**的行:石像关联的奖励星预设落点(蓝 94 行:51 单星 + 43 多星,
#     区域 2/6/12 顶点),实测收集走石像实体的挂件、这些行未见刷出,不是常驻点位。真星点的
#     刷新区域全部只有 1 个顶点(三色全量验证),该几何判别免维护(紫独立星 60 行无奖励行);
#   - 只带共享/无挂件的装饰石像 NPC(58303-58305/58313-58316/55633/55635/55636,共 248 行):
#     行 id 不在 NPC_PENDANT_CONF 里 = 石像上没挂自己的星,不算点位(带星石像行 id 与挂件表
#     行 id 一一对应,挂件星 npc=50206/50240/50270 分别为蓝/黄/紫);
#   - 50206「增加血上限_眠枭之星」(任务/隐藏特殊星,6 行)与 50240(「准备废弃的数据」,
#     1 行 2 星):虽是挂件星/特殊星 npc,不在攻略总数里,也不进游戏区域计数;
#   - 55196/55197/55198(掉落版)、55530(挖光点)、50270(紫挂件星)、55002-55005:无启用刷新行。
STAR_NPCS = {
    "star_blue":   {55162: "眠枭之星", 55500: "眠枭之星光点", 58308: "眠枭石像"},
    "star_yellow": {55163: "眠枭之星", 55510: "眠枭之星光点", 58318: "眠枭石像"},
    "star_purple": {55601: "眠枭之星", 55602: "眠枭之星光点", 55632: "眠枭石像"},
}
STAR_STANDALONE = {55162, 55163, 55601}  # 独立星(要做多顶点奖励行排除的就这一形态)
STAR_STATUE = {58308, 58318, 55632}      # 石像(行 id 必须在 NPC_PENDANT_CONF 里)

# 不咕钟零件(2026-07 更新的收集品,道具 104501,MEGAMAP_GATHERING「不咕钟零件」采集物):
# 与眠枭之星同为 NPC 白名单直取刷新行(NPC 55901「A2-2-不咕钟零件」,90 行候选中启用 51 行,
# 与三方攻略全收集数一致)。实体判定与星/光点完全同套(未收集才刷、npc_content_cfg_id=刷新行 id,
# pcap 实测),但**不在 WORLD_EXPLORING_STATISTIC_CONF 里**——服务器不给分区进度,
# 收集模式只走逐点判定,故点位不带候选区域(zone)。
# NPC_WHITELIST 是「按 npc id 白名单取点」图层的总表:星星在此之上另做奖励行/装饰石像排除。
NPC_WHITELIST = {**STAR_NPCS, "part_bugu": {55901: "不咕钟零件"}}

npc_pendant = rows("NPC_PENDANT_CONF.json")

# 防锈校验:WORLD_EXPLORING_STATISTIC_CONF「眠枭之星」行的 npc 清单是官方注册表(服务器
# explore_infos 按同一批 npc_id 计数)。新版本增删星 npc(如再加一色)时在此报警,
# 提醒同步 STAR_NPCS 与 internal/scene/star.go 的 starNpc,避免图层静默缺失。
_official_star = {int(n) for v in rows("WORLD_EXPLORING_STATISTIC_CONF.json").values()
                  if v.get("display_name") == "眠枭之星"
                  for o in (v.get("option") or []) for n in (o.get("npc_id") or [])}
_local_star = {n for m in STAR_NPCS.values() for n in m}
if _official_star != _local_star:
    print(f"!! 眠枭之星 npc 清单与官方探索统计表不一致:官方多 {sorted(_official_star - _local_star)}"
          f" / 本地多 {sorted(_local_star - _official_star)}(需同步 STAR_NPCS 与 star.go)", file=sys.stderr)

npc_refresh = rows("NPC_REFRESH_CONTENT_CONF.json")
scene_object = rows("SCENE_OBJECT_CONF.json")

# 异色刷新点:npc_content_cfg_id -> is_bonus_shining。服务器下发实体带 npc_content_cfg_id,
# 据此查表可知该刷新点是否为「异色加成」(bonus shining),无需进入战斗即判定异色。
shiny_refresh = {}
for k, v in npc_refresh.items():
    if v.get("is_bonus_shining"):
        shiny_refresh[str(int(v.get("id") or k))] = True

# 污染刷新点:npc_content_cfg_id -> true。
# 草丛里的污染精灵 mutation 不含 CHAOS 位(同异色 VACANT 态不设 SHINING 位),
# 需靠 NPC_REFRESH_CONTENT_CONF.can_trans_nightmare_blood 查表补充。
# custom_mutation_type=2/4 对应固定刷新点的噩梦一型/二型(refresh_type=1,非草丛)。
pollution_refresh = {}
_POLLUTION_MUT = {2, 4}  # custom_mutation_type: 2=噩梦一型, 4=噩梦二型(固定刷新点)
for k, v in npc_refresh.items():
    mt = v.get("custom_mutation_type", 0)
    if mt in _POLLUTION_MUT:
        pollution_refresh[str(int(v.get("id") or k))] = True
    # 草丛污染:can_trans_nightmare_blood=True 表示该草丛刷出的是污染精灵
    # (草丛 VACANT 态 mutation 只有 MDT_VACANT 位,不含 CHAOS 标志)
    if v.get("can_trans_nightmare_blood"):
        pollution_refresh[str(int(v.get("id") or k))] = True

world_map = rows("WORLD_MAP_CONF.json")

# 只收「游戏里确实会显示」的元素:WORLD_MAP_CONF 有 9 个显示开关(大地图/小地图/罗盘 × 未探索/
# 已探索/未完成)。全空 = 纯触发体,游戏从不画它——如魔力之源的 5 行「空npc,用于分层地图切换」
# (wmc 54001-54005,散落在真实魔力之源 65-260m 外,不加此过滤会在图上多出 5 个假图标)。
# 不能只看大地图开关:有的元素按设计只上小地图/罗盘(如眠枭之星,大地图三个开关全空)。
# 另尊重 is_disable:元素搬家/换刷新行会留下停用的旧行(雪巨人 wmc 13260 在旧址 1.4km 外、
# 不咕钟 wmc 13256 与现行行重叠),显示开关还开着,只有 is_disable 标记它已废弃。
# 该过滤只影响 WORLD_MAP 匹配的图层;眠枭之星走 STAR_NPCS 白名单,不经此表。
SHOW_FLAGS = [f"{s}_in_{m}" for m in ("map", "minimap", "compass")
              for s in ("unexplored", "explored", "unfinished")]
world_map_all = world_map  # 区域行(1-35)没有显示标志,会被下面滤掉,故先留一份原表给 zones 用
world_map = {k: w for k, w in world_map.items()
             if any(w.get(f) for f in SHOW_FLAGS) and not w.get("is_disable")}


# ---- 区域(zone)与眠枭之星的归属 ----
# 眠枭之星在**游戏内按区域计数**(商店街周边/月牙湖岸/风眠圣所…),服务器在进场景包里下发
# 「每区域已收集/总数」(见 docs/data.md 3.4)。它用的区域键是该区域营地(魔力之源)的刷新点 id:
# WORLD_MAP_CONF 里带 zone_name + camp_refresh_id 的行 = 区域行。
#
# 区域的**地理范围**走权威外键链(全部为随包发布的产品字段,43 区含新区全覆盖):
#   CAMP_CONF(行 id = 营地刷新点 id)→ manage_area_func(营地管辖区)
#     → AREA_FUNC_CONF.area_id → AREA_CONF 多边形(每区恰一个)
# 相邻管辖区有重叠带,个别星点会同时落入两区且归属无法静态定夺(实测两种决胜规则都会
# 与服务器分区计数矛盾),故 POI 的 zone 是**候选区域列表**:前端仅当列表非空且全部收满才隐藏
# ——绝不误藏(服务器归属必在候选之中,已用回放 star_zone 的分区 tot 全量校验:0 矛盾)。
# 勿再试的歧路见 docs/data.md 3.4(按区域名匹配 AREA_FUNC 得到的是播报触发体,错 265 点)。
zone_name = {}   # camp_refresh_id -> 区域名
for v in world_map_all.values():
    if v.get("zone_name") and v.get("camp_refresh_id"):
        zone_name[int(v["camp_refresh_id"])] = v["zone_name"]

area_func = rows("AREA_FUNC_CONF.json")
zone_polys = {}  # camp_refresh_id -> [多边形(顶点 xy 列表)]
for k, v in rows("CAMP_CONF.json").items():
    cid = int(k)
    if cid not in zone_name:
        continue  # 非区域营地(副本/家园等)
    f = area_func.get(str(int(v.get("manage_area_func") or 0)))
    for aid in (f.get("area_id") or []) if f else []:
        a = area_conf.get(str(int(aid)))
        pts = [p["position_xyz"] for p in (a.get("pos") or []) if p.get("position_xyz")] if a else []
        if len(pts) >= 3 and a.get("scene_res_id") == 10003:
            zone_polys.setdefault(cid, []).append([(int(p[0]), int(p[1])) for p in pts])
if len(zone_polys) != len(zone_name):
    print(f"!! {len(zone_name) - len(zone_polys)} 个区域缺管辖多边形: "
          f"{[zone_name[c] for c in zone_name if c not in zone_polys]}", file=sys.stderr)


def _in_poly(x, y, poly):
    """射线法:点在多边形内(只用 x/y,管辖区是平面划分)。"""
    inside, n = False, len(poly)
    for i in range(n):
        x1, y1 = poly[i]
        x2, y2 = poly[(i + 1) % n]
        if (y1 > y) != (y2 > y) and x < (x2 - x1) * (y - y1) / (y2 - y1) + x1:
            inside = not inside
    return inside


def zones_of(x, y):
    """星点 → 候选区域营地 id 列表(即服务器进度里的区域键);不在任何管辖区内返回空。"""
    return sorted(c for c, ps in zone_polys.items() if any(_in_poly(x, y, p) for p in ps))


def _poi_pos(refresh_id):
    """刷新行 → (scene_res_id, x, y, z);禁用/无刷新规则的行与解不出坐标的返回 None。"""
    r = npc_refresh.get(str(int(refresh_id)))
    if not r or r.get("disable"):  # 策划留的废弃/未启用点位
        return None
    # refresh_rule=0/缺失 ⇒ NPC_REFRESH_RULE_CONF 里无此行(规则表没有 id=0),刷新系统从不刷出,
    # 与 disable 同义的另一种废弃写法:4 个炼金釜(700015-700018,游戏里实地无釜,2026-07-17 用户
    # 实证圣所前哨东侧一例)与不咕钟守护地旧行 5502266 均属此类;已知不刷出的星星奖励预设落点
    # 94 行也全是 rule=0(它们另有多顶点几何判别兜着)。真实点位全量核对无一 rule=0。
    if not r.get("refresh_rule"):
        return None
    p = r.get("refresh_param")
    row = area_conf.get(str(int(p))) if p else None
    if row and r.get("refresh_type") == 1:
        xyz, res = row.get("center_xyz"), row.get("scene_res_id")
    else:
        row = scene_object.get(str(int(p))) if p else None
        if not row:
            return None
        xyz, res = row.get("position_xyz"), row.get("scene_res_conf_id")
    if not (xyz and res):
        return None
    return int(res), int(xyz[0]), int(xyz[1]), int(xyz[2])


# pois: scene_res_id -> [{k:图层键, x, y, z, n:名称}](世界坐标,厘米,z 为高度;Go 侧用 maps 的
# 同一投影换算成底图归一化 uv,见 gamedata.Project——投影公式只此一处,z 供收集判定的洞穴层守卫,
# 见 pipeline/stars.go)。只收有底图的场景:其余(副本/独立洞穴
# 场景)无从投影。洞穴/楼层的点仍属地表 res(如 10003),会照常落在底图上。
pois = {}
for kind in POI_KINDS:
    icon, seen = kind["icon"], set()
    if kind["k"] in NPC_WHITELIST:
        # 眠枭之星/不咕钟零件:按 npc 白名单直取刷新行(星星的排除项见 STAR_NPCS 注释;
        # 零件无奖励行/石像形态,下面两个排除对它自然不命中)
        star = NPC_WHITELIST[kind["k"]]
        todo = []
        for r in npc_refresh.values():
            nid = int(r.get("npc_id") or 0)
            if nid not in star:
                continue
            # 独立星里石像关联的奖励星预设落点(未见刷出)不算点位:刷新区域是多顶点
            # (真星点全部单顶点,判别依据见 STAR_NPCS 注释)
            if nid in STAR_STANDALONE:
                a = area_conf.get(str(int(r.get("refresh_param") or 0))) if r.get("refresh_type") == 1 else None
                if a and len(a.get("pos") or []) > 1:
                    continue
            # 石像只算真挂着星的(行 id 在挂件表里);装饰石像 NPC 不在 STAR_NPCS,此查为防混入
            if nid in STAR_STATUE and str(int(r["id"])) not in npc_pendant:
                continue
            todo.append(({"name": star[nid]}, int(r["id"])))
    else:
        wids = {k for k, w in world_map.items() if icon in json.dumps(w, ensure_ascii=False)}
        # 地图元素行自带刷新点
        todo = [(w, r) for k, w in world_map.items() if k in wids for r in (w.get("npc_refresh_ids") or [])]
    for owner, rid in todo:
        if rid in seen:
            continue
        seen.add(rid)
        got = _poi_pos(rid)
        if not got:
            continue
        res, x, y, z = got
        if str(res) not in maps:
            continue
        name = owner.get("element_text_name") or owner.get("name") or kind["n"]
        # r=刷新点 id(NPC_REFRESH_CONTENT_CONF.id):服务器下发的 NPC 实体带同一个 id
        #   (ActorInfo.npc.npc_base.npc_content_cfg_id),据此把实体对回这个点位。见 docs/data.md 3.4。
        # zone=候选区域营地 id 列表(仅眠枭之星;语义见上方区域注释)。
        e = {"k": kind["k"], "r": rid, "x": x, "y": y, "z": z, "n": name}
        if kind["k"].startswith("star"):
            if zz := zones_of(x, y):
                e["zone"] = zz
        pois.setdefault(str(res), []).append(e)

# ---- 精灵蛋与家园小窝(精灵蛋页面 + 实时地图家园图层,见 docs/data.md 3.6)----

EGG_ITEM_TYPE = 8        # BAG_ITEM_CONF.type:精灵蛋(与 gen_icons.py 同一常量)
NEST_INTERACT_TYPE = 3   # FURNITURE_ITEM_CONF.interact_type:可入住宠物的小窝


def _egg_tables():
    """产出 egg_conf(物种蛋)/egg_items(背包蛋物品)/egg_types(蛋品类)/nest_furniture(小窝家具)。

    - egg_conf:  PET_EGG_CONF.id(= 宠物 conf_id) -> {n:物种名, hl/hh/wl/wh:蛋自身的
                 身高体重区间(百分位口径,与成体 PETBASE_CONF 区间不是一套数), t:孵化秒数,
                 p:蛋品类 precious_egg_type(0=普通;异色/炫彩等见 egg_types)}
    - egg_items: BAG_ITEM_CONF 里 type==8 的物品 -> {n:显示名, c:物种 conf_id(随机蛋为 0),
                 img:图标原名(egg/<原名>.webp), npc:窝上蛋 NPC 的 NPC_CONF id,
                 q:物品品质 item_quality, s:排序号 sort_id(两者都是游戏内「品质排序」的键)}
                 显示名按 known_name 模板("{0}的蛋")填物种名;无模板/随机蛋用 name。
    - egg_types: EGG_TYPE_CONF 的 precious_egg_type -> {n:品类名(异色精灵蛋…), o:display_order
                 (游戏内品质排序的首要键,越小越靠前), img:小图标原名(egg/<原名>.webp)}
    - nest_furniture: {家具 config_id: 家具名},即家园里能住宠物的小窝(实测仅 1001071 精灵小窝)。
    """
    econf, eitems, etypes, nests = {}, {}, {}, {}
    for k, v in rows("PET_EGG_CONF.json").items():
        econf[k] = {"n": v.get("name", ""), "hl": v.get("height_low", 0), "hh": v.get("height_high", 0),
                    "wl": v.get("weight_low", 0), "wh": v.get("weight_high", 0), "t": v.get("hatch_data", 0),
                    "p": v.get("precious_egg_type", 0)}
    for k, v in rows("BAG_ITEM_CONF.json").items():
        if v.get("type") != EGG_ITEM_TYPE:
            continue
        conf = 0
        for beh in v.get("item_behavior") or []:
            for r in beh.get("ratio") or []:
                if str(r) in econf:
                    conf = int(r)
                    break
        name = v.get("known_name") or v.get("name") or ""
        if "{0}" in name:
            name = name.replace("{0}", econf.get(str(conf), {}).get("n", "未知精灵"))
        e = {"n": name, "c": conf, "img": texkey(v.get("icon", "")),
             "q": v.get("item_quality", 0), "s": v.get("sort_id", 0)}
        if v.get("npcid"):
            e["npc"] = int(v["npcid"])
        eitems[k] = e
    # 蛋品类:precious_egg_type 是键(不是行 ID);没有该字段的那行即「普通蛋」(0),
    # 它没有名字/图标,只提供排序号(100000,排在所有特殊蛋之后)。
    for v in rows("EGG_TYPE_CONF.json").values():
        t = {"o": v.get("display_order", 0)}
        if v.get("name"):
            t["n"] = v["name"]
        if texkey(v.get("small_icon") or v.get("icon")):
            t["img"] = texkey(v.get("small_icon") or v.get("icon"))
        etypes[str(v.get("precious_egg_type", 0))] = t
    for k, v in rows("FURNITURE_ITEM_CONF.json").items():
        if v.get("interact_type") == NEST_INTERACT_TYPE:
            nests[k] = v.get("name", "")
    return econf, eitems, etypes, nests


def _size_medals():
    """按尺寸/嗓音百分位自动授予的奖牌(MEDAL_TASK_CONF 里 get_condition==3 的四条)。

    -> [{id, n:奖牌名, d:维度(2=体重 3=嗓音), lo, hi}](蛋卡片上是纯文字标签,不取图标)
    维度取自 condition_data1、百分位窗口取自 condition_data2(如 大块头 = 体重 98~100%)。
    **desc 里写的是「身高」,实际判的是体重**:本机 812 只宠物里戴「小不点」的体重百分位
    全在 [0,2](与配置窗口严丝合缝),而身高百分位到 5;「大块头」两者都 ≥98.1 不区分。
    蛋的百分位孵化后原样保留(见 docs/data.md 3.6),故体重那两枚破壳前就能算出来;
    嗓音那两枚要等破壳(PetEggBrief 没有 voice 字段)。
    """
    medals = rows("MEDAL_CONF.json")
    by_task = {}
    for m in medals.values():
        for t in m.get("task_ids") or []:
            by_task[str(t)] = m
    out = []
    for k, v in rows("MEDAL_TASK_CONF.json").items():
        if v.get("get_condition") != MEDAL_COND_PERCENTILE:
            continue
        m = by_task.get(k)
        win = v.get("condition_data2") or []
        dim = (v.get("condition_data1") or [0])[0]
        if not m or len(win) != 2:
            continue
        out.append({"id": int(m["id"]), "n": m.get("name", ""),
                    "d": dim, "lo": win[0], "hi": win[1]})
    return sorted(out, key=lambda x: x["id"])


# MEDAL_TASK_CONF.get_condition:3 = 按百分位窗口自动授予(体重/嗓音那四枚)。
MEDAL_COND_PERCENTILE = 3

egg_conf, egg_items, egg_types, nest_furniture = _egg_tables()
size_medals = _size_medals()

# 龙棋士(外壳 9006)进战包的 battle_common_pet_info 只是外壳占位,真实内精灵由
# init_info.battle_cfg_id 决定:BATTLE_CONF.npc_battle_list[*].posN_Mst[*]
# -> MONSTER_CONF.base_id -> petbase。一个战斗配置解析出多个不同 petbase 时
# (多单位战斗)视为不确定,不入表,调用方回退体型候选。
_monster_base = {k: str(v.get("base_id"))
                 for k, v in rows("MONSTER_CONF.json").items() if v.get("base_id")}
battle_cfg = {}
for _cid, _v in rows("BATTLE_CONF.json").items():
    _ids = set()
    for _nb in _v.get("npc_battle_list") or []:
        for _pos, _lst in _nb.items():
            for _mid in (_lst if isinstance(_lst, list) else [_lst]):
                _b = _monster_base.get(str(_mid))
                if _b and _b in petbase:
                    _ids.add(_b)
    if len(_ids) == 1:
        battle_cfg[str(_cid)] = int(_ids.pop())

data = {
    "species": species,
    # 蛋组: id -> {name:社区流行名, desc:官方描述}。petbase[].eg 引用这些 id。
    "egg_group": egg_group,
    # 场景名与大地图投影参数(见上)。底图 webp 由 gen_bigmap.py 生成,文件名即 scene_res_cfg_id
    # (家园室内为 30001_<房屋等级>),Go 侧拼 bigmap/<名>.webp。
    "scenes": scenes,
    "scene_default_res": scene_default_res,
    "scene_res": scene_res,
    "maps": maps,
    # 分层地图(洞穴/地下层):层id -> {名称,组,scene_res,层图,cave前缀,投影 ox/oy/side}。见上。
    "layers": layers,
    # 大地图 POI(实时地图页可开关的图标图层):poi_kinds 是图层清单(有序,on=默认开启),
    # pois 是 scene_res_id -> [{k:图层键, r:刷新点id, x, y, z:高度, n:名称, zone:候选区域(仅星星)}]。
    # 见上与 docs/data.md 3.3/3.4。
    "poi_kinds": POI_KINDS,
    "pois": pois,
    # 区域: 营地(魔力之源)刷新点 id -> 区域名。服务器的眠枭之星收集进度按此键下发(3.4)。
    "zones": {str(k): v for k, v in zone_name.items()},
    "nature": {k: v.get("name", "") for k, v in rows("AUDIO_NATURE_CONF.json").items() if v.get("name")},
    "nature_effect": nature_effect,
    "skill_dam_type": enum_dim("SkillDamType"),
    "talent_rate": enum_dim("PetTalentRate"),
    "partner_mark": enum_dim("PetPartnerMarkType"),
    # UI 图标索引: 语义键 -> 图标原始文件名(webp 保持原名,gen_icons.py 裁出/转码)。
    #   filter_icons: {组名: {枚举整数值: 原名}} 系别(属性)/六维(增益类与裸值)/搭档标记三组。
    #   blood_icons:  {血脉id: 原名}(PET_BLOOD_CONF)。medal_icons: {奖牌id: 原名}(MEDAL_CONF)。
    # Go 侧据此拼 <组>/<原名>.webp。
    "filter_icons": {
        "skill_dam_type": enum_icon("SkillDamType"),
        "attribute_type": enum_icon("AttributeType"),
        "partner_mark": enum_icon("PetPartnerMarkType"),
    },
    "blood_icons": id_icons("PET_BLOOD_CONF.json", "blood", "icon"),
    "blood_names": id_names("PET_BLOOD_CONF.json", "blood", "blood_name"),
    "medal_icons": id_icons("MEDAL_CONF.json", "id", "icon"),
    # 技能图标索引: 技能id -> FeatureIcon 贴图原名(skill/,PVP 出战宠 4 技能展示用)。
    "skill_icons": id_icons("SKILL_CONF.json", "id", "icon"),
    # 杂项静态图标(异色/炫彩/污染/伙伴外框):语义键 -> 原名,Go 侧拼 static/<原名>.webp。
    "static_icons": STATIC_ICONS,
    # 特长：仅取 PET_TALENT_CONF 里 filter_enum_value=PTFN_TALENT_* 的固定特长，
    # 避免误用非特长条目;id=502 的 name 为"勇敢"，游戏内显示为"无畏"。
    "speciality": {
        k: ("无畏" if int(k) == 502 else v["name"])
        for k, v in rows("PET_TALENT_CONF.json").items()
        if str(v.get("filter_enum_value", "")).startswith("PTFN_TALENT") and v.get("name")
    },
    "medal": {k: {"name": v.get("name", ""), "desc": v.get("desc", "")}
              for k, v in rows("MEDAL_CONF.json").items() if v.get("name")},
    # 图片索引:petbase 形态 -> 文件名;conf_id -> petbase(经 base_id,与自身相同者省略)。
    "images": images,
    "image_base": image_base,
    # petbase 形态元数据(名称/图鉴号/形态名/阶段/进化链分组),按 base_conf_id 取当前形态。
    "petbase": petbase,
    # 龙棋士战斗配置 -> 内精灵 petbase_id:进战包 init_info.battle_cfg_id 直接定身份,
    # 不必等破壳,也不受同名形态(棋棋白子/黑子)干扰。
    "battle_cfg": battle_cfg,
    # 图鉴技能数据: petbase_id -> {ls:[等级技能], ms:[技能石技能], bs:[血脉技能]}
    "petbase_skills": petbase_skills,
    # 特性名(OWL_FEATURE_CONF): id -> 名称
    "feature_names": _feature_names,
    # 野生宠物 NPC: NPC_CONF.id -> petbase_id(取名称/头像)。实时地图的野生宠物图层用,
    # 见上与 docs/data.md 3.5。
    "npc_pets": npc_pets,
    "npc_bosses": npc_bosses,
    # 采集物 NPC: cfg_id -> {k: ore|plant, n: 名称}。实时地图靠近显示矿物/植物。
    "gather_npcs": gather_npcs,
    # 异色刷新点: npc_content_cfg_id -> true(NPC_REFRESH_CONTENT_CONF.is_bonus_shining)。
    # 服务器下发实体带 npc_content_cfg_id,据此查表判定异色,无需进入战斗。
    "shiny_refresh": shiny_refresh,
    # 污染刷新点: npc_content_cfg_id -> true(NPC_REFRESH_CONTENT_CONF.custom_mutation_type ∈ {2,3,4})。
    # 草丛里污染精灵 mutation 不含 CHAOS 位,靠配置表判定。
    "pollution_refresh": pollution_refresh,
    # 炫彩外观描述:隐藏炫彩名(HIDDEN_GLASS_CONF)+ 普通炫彩的粒子/配色名(见上)。
    "glass_names": glass_names,
    "glass_colors": glass_colors,
    "glass_particles": glass_particles,
    # 精灵蛋:物种蛋区间/孵化时长、背包蛋物品(显示名/图标/窝上 NPC)、家园小窝家具。见上与 3.6。
    "egg_conf": egg_conf,
    "egg_items": egg_items,
    "egg_types": egg_types,
    "size_medals": size_medals,
    "nest_furniture": nest_furniture,
    # opcode 整数 -> ZoneSvrCmd 名称(供 debug 页面展示事件名)。
    # 取自 all.pb 的 ZoneSvrCmd 全集(含 6531=ZONE_SCENE_THROW_CATCH_FINISH_RSP 等),
    # 与 internal/pb 同源同版本,无需手工补充。
    "opcodes": {str(v): k for k, v in pbdesc.enum(_FDS, "ZoneSvrCmd").items()},
}

os.makedirs(OUT, exist_ok=True)
with open(os.path.join(OUT, "names.json"), "w", encoding="utf-8") as f:
    json.dump(data, f, ensure_ascii=False, separators=(",", ":"))

# 玩家内置头像(名片可换):CARD_ICON_CONF id → 贴图名/名称。数字 id 复用宠物 HeadIcon,
# img_* 等特殊贴图由 gen_images.py 一并转 webp;顶栏账号头像据此解析。
card_icons = {
    str(r["id"]): {"p": r.get("icon_resource_path", ""), "n": r.get("icon_resource_name", "")}
    for r in rows("CARD_ICON_CONF.json").values()
}
with open(os.path.join(OUT, "card_icons.json"), "w", encoding="utf-8") as f:
    json.dump(card_icons, f, ensure_ascii=False, separators=(",", ":"))
print(f"  card_icons: {len(card_icons)} 项")

for k, v in data.items():
    print(f"  {k}: {len(v)} 项")
print("-> " + os.path.join(OUT, "names.json"))

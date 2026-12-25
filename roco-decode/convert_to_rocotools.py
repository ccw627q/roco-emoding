#!/usr/bin/env python3
"""Convert raw decoded Bin JSON into RocoTools-format JSON files."""

import json
import os
import sys
from pathlib import Path
from collections import OrderedDict


def load_json(path):
    with open(path, 'r', encoding='utf-8') as f:
        return json.load(f)


def save_json(data, path):
    with open(path, 'w', encoding='utf-8') as f:
        json.dump(data, f, ensure_ascii=False, indent=2)


def get_rows(data):
    """Extract RocoDataRows dict from raw decoded JSON."""
    if isinstance(data, dict) and 'RocoDataRows' in data:
        return data['RocoDataRows']
    return data


def load_table(bin_dir, subdir, name):
    """Load a table from BinDataCompressed or BinData."""
    for d in ['BinDataCompressed', 'BinData']:
        p = os.path.join(bin_dir, d, f'{name}.json')
        if os.path.exists(p):
            return get_rows(load_json(p))
    return None


def load_localize(bin_dir, name, lang='dev_CN'):
    """Load localization table."""
    p = os.path.join(bin_dir, 'BinLocalize', lang, f'{name}.json')
    if os.path.exists(p):
        return get_rows(load_json(p))
    return None


TYPE_MAP = {
    1: '无', 2: '普通', 3: '草', 4: '火', 5: '水', 6: '光',
    7: '岩', 8: '地', 9: '冰', 10: '龙', 11: '电',
    12: '毒', 13: '虫', 14: '武', 15: '翼', 16: '萌',
    17: '幽', 18: '恶', 19: '机械', 20: '幻', 21: '空'
}

# 技能伤害类型（damage_type）才是判定物伤/魔伤的依据；Skill_Type 只区分攻击/被动/变化
DAMAGE_TYPE_MAP = {2: '物理', 3: '魔法', 4: '特殊', 1: '变化'}

# 异色精灵ID映射（手动指定拥有异色形态的精灵）
SHINY_PET_IDS = {
    # 老精灵
    3145: '小灵菇',
    3568: '小黑猫',
    3373: '逗逗',
    3582: '刺轮砣',
    3584: '刺轮砣',
    3752: '叮叮卯',
    3183: '瑰眼仔',
    3321: '觅觅蝠',
    3347: '芽眼魔',
    # 新精灵
    3764: '新月鹭',
    3765: '月辉鹭',
    3766: '月使鹭纳',
    3767: '章脑丸',
    3768: '智辉章脑',
    3236: '星星眼',
    3574: '热团团',
    3575: '焰米龙',
    3576: '圣凯布米龙',
    3663: '量风碗',
    3664: '测风蝉',
    3589: '玳龟',
    3590: '玳塔',
    3771: '小浣蛋',
    3772: '黑手浣熊',
    3773: '幽铃',
    3774: '摇铃魔偶',
    3775: '布灵',
    3776: '布灵布灵',
}


def convert_pets(bin_dir, output_dir):
    """Convert pet data to RocoTools pets.json format."""
    print("Converting pets...")
    petbase = load_table(bin_dir, 'BinDataCompressed', 'PETBASE_CONF')
    pet_info = load_table(bin_dir, 'BinDataCompressed', 'PET_INFO_CONF')
    level_skill = load_table(bin_dir, 'BinDataCompressed', 'LEVEL_SKILL_CONF')
    skill_conf = load_table(bin_dir, 'BinDataCompressed', 'SKILL_CONF')
    evolution = load_table(bin_dir, 'BinDataCompressed', 'PET_EVOLUTION_CONF')
    classis = load_table(bin_dir, 'BinDataCompressed', 'PET_CLASSIS_CONF')
    pet_egg = load_table(bin_dir, 'BinDataCompressed', 'PET_EGG_CONF')
    egg_type = load_table(bin_dir, 'BinDataCompressed', 'EGG_TYPE_CONF')
    pet_blood = load_table(bin_dir, 'BinDataCompressed', 'PET_BLOOD_CONF')
    features = load_table(bin_dir, 'BinDataCompressed', 'OWL_FEATURE_CONF')

    # 图鉴编号只认 PET_HANDBOOK 的反查结果。PETBASE.pictorial_book_id 里有大量抄来的假号:
    # 拾音律动那批新宠(3825-3869,含风信舟/沙燕儿/鹭灯/星币缇塔)整批填的是布灵的 464/465,
    # 超导缇塔填月亮砣的 238 —— 手册里根本没有它们的条目(反查 138 条对不上)。
    # 假号会让 is_pet_released 把未实装精灵判成已实装,前端按图鉴号去重时又会被布灵顶掉,
    # 结果是这批新宠在图鉴里彻底消失。手册反查对合法进化体是准确的(圣水守护→10 水灵)。
    handbook = load_table(bin_dir, 'BinDataCompressed', 'PET_HANDBOOK')
    book_of = {}
    if handbook:
        for entry_row in handbook.values():
            bid = entry_row.get('id')
            if bid is None:
                continue
            for grp in entry_row.get('include_petbase_id') or []:
                for pid in grp.get('petbase_id') or []:
                    book_of[int(pid)] = int(bid)

    def real_book(pet_id):
        return book_of.get(int(pet_id), 0)

    petbase_loc = load_localize(bin_dir, 'PETBASE_CONF')

    type_dict = load_table(bin_dir, 'BinDataCompressed', 'TYPE_DICTIONARY')

    # 动态构建 TYPE_MAP：优先使用 TYPE_DICTIONARY 的 short_name
    global TYPE_MAP
    if type_dict:
        dynamic_map = {0: '无'}
        for k, v in type_dict.items():
            tid = int(k)
            sname = v.get('short_name', '').replace('系', '')
            if '废弃' in sname:
                sname = sname.replace('（废弃！）', '').replace('废弃', '') or sname
            if sname:
                dynamic_map[tid] = sname
        if dynamic_map:
            TYPE_MAP = dynamic_map

    if not petbase:
        print("  ERROR: PETBASE_CONF not found")
        return

    type_id_map = {}
    if type_dict:
        for k, v in type_dict.items():
            type_id_map[int(k)] = v.get('type_name', '').replace('系', '')

    classis_map = {}
    if classis:
        for k, v in classis.items():
            classis_map[int(k)] = v.get('name', '')

    skill_map = {}
    if skill_conf:
        for k, v in skill_conf.items():
            skill_map[int(k)] = v

    evo_map = {}
    if evolution:
        for k, v in evolution.items():
            for chain_entry in v.get('evolution_chain', []):
                pid = chain_entry.get('petbase_id')
                if pid:
                    evo_map[int(pid)] = int(k)

    # 判断单个宠物是否已实装
    # 规则:
    #   1. 名字含"测试" → 未实装 (纯测试用精灵)
    #   2. 有图鉴编号 → 已实装
    #   3. 有 season_version 且有等级技能配置 → 已实装 (特殊获取精灵，如玳龟、未完虫等)
    #   4. 其他 → 未实装
    def is_pet_released(pet_id, pet_data):
        name = pet_data.get('name', '')
        # 测试精灵肯定未实装
        if '测试' in name:
            return False
        # 有图鉴编号 → 已实装(编号以 PET_HANDBOOK 反查为准,不信 PETBASE 自带的号)
        if real_book(pet_id):
            return True
        # 有赛季版本号 + 有等级技能配置 → 已实装 (特殊获取)
        season_ver = pet_data.get('season_version', '')
        lsc_id = pet_data.get('level_skill_conf_id')
        if season_ver and lsc_id:
            return True
        return False

    # 构建进化链 → 是否已实装 的映射
    # 按 pet_evolution_id 分组，同一组中任意一个已实装就算全部已实装
    chain_released = {}
    if petbase:
        # 收集每个 evolution_id 下的所有 pet_id
        evo_id_to_pets = {}
        for k, v in petbase.items():
            eid = v.get('pet_evolution_id', [])
            eid = eid[0] if eid else None
            if eid is not None:
                eid = int(eid)
                if eid not in evo_id_to_pets:
                    evo_id_to_pets[eid] = []
                evo_id_to_pets[eid].append(int(k))
        # 检查每个 evolution_id 中是否有任何 pet 已实装
        for eid, pet_ids in evo_id_to_pets.items():
            released = False
            for pid in pet_ids:
                pid_str = str(pid)
                if pid_str in petbase and is_pet_released(pid, petbase[pid_str]):
                    released = True
                    break
            chain_released[eid] = released

    egg_group_map = {}
    if egg_type:
        for k, v in egg_type.items():
            egg_group_map[int(k)] = v

    EGG_GROUP_NAMES = {
        1: '动物组', 2: '妖精组', 3: '天空组', 4: '巨灵组', 5: '两栖组',
        6: '拟人组', 7: '植物组', 8: '海洋组', 9: '魔力组', 10: '软体组',
        11: '大地组', 12: '昆虫组', 13: '机械组', 14: '龙组', 15: '无法孵蛋',
    }
    # 游戏客户端 PETBASE_CONF.egg_group 存的是 PET_LIKE_ELEMENT_CONF 的 ID（1~15），
    # 与 RocoTools 自编的 EGG_GROUP_NAMES 顺序不同，回退读原表时必须先做编号映射
    GAME_TO_ROCOTOOLS_EGG_GROUP = {
        1: 15,  # 未发现 -> 无法孵蛋
        2: 4,   # 巨灵 -> 巨灵组
        3: 5,   # 两栖 -> 两栖组
        4: 12,  # 昆虫 -> 昆虫组
        5: 3,   # 天空 -> 天空组
        6: 1,   # 动物 -> 动物组
        7: 2,   # 妖精 -> 妖精组
        8: 7,   # 植物 -> 植物组
        9: 6,   # 拟人 -> 拟人组
        10: 10, # 软体 -> 软体组
        11: 11, # 大地 -> 大地组
        12: 9,  # 魔力 -> 魔力组
        13: 8,  # 海洋 -> 海洋组
        14: 14, # 龙 -> 龙组
        15: 13, # 机械 -> 机械组
    }

    EGG_GROUP_NAME_TO_ID = {v: k for k, v in EGG_GROUP_NAMES.items()}

    official_egg_path = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'official_egg_groups.json')
    official_egg_groups = {}
    if os.path.exists(official_egg_path):
        with open(official_egg_path, 'r', encoding='utf-8') as f:
            official_egg_groups = json.load(f)
        print(f"  Loaded official egg groups for {len(official_egg_groups)} pets")

    feature_map = {}
    if features:
        for k, v in features.items():
            feature_map[int(k)] = v

    blood_skill_map = {}
    if pet_blood:
        for k, v in pet_blood.items():
            blood_skill_map[int(k)] = v

    pets = []
    for pet_id_str, pet in sorted(petbase.items(), key=lambda x: int(x[0])):
        pet_id = int(pet_id_str)
        entry = OrderedDict()
        entry['id'] = pet.get('id', pet_id)
        entry['name'] = pet.get('name', '')
        entry['form'] = pet.get('form') or None

        desc = ''
        if petbase_loc and pet_id_str in petbase_loc:
            desc = petbase_loc[pet_id_str].get('description', '') or petbase_loc[pet_id_str].get('desc', '')
        if not desc:
            desc = pet.get('description', '') or pet.get('desc', '') or ''
        entry['description'] = desc

        entry['unit_type'] = pet.get('unit_type', [])

        entry['pictorial_book_id'] = real_book(pet_id)
        if pet_info and pet_id_str in pet_info:
            info = pet_info[pet_id_str]
            entry['hp_max_race'] = info.get('hp_max_race', pet.get('hp_max_race', 0))
            entry['phy_attack_race'] = info.get('phy_attack_race', pet.get('phy_attack_race', 0))
            entry['spe_attack_race'] = info.get('spe_attack_race', pet.get('spe_attack_race', 0))
            entry['phy_defence_race'] = info.get('phy_defence_race', pet.get('phy_defence_race', 0))
            entry['spe_defence_race'] = info.get('spe_defence_race', pet.get('spe_defence_race', 0))
            entry['speed_race'] = info.get('speed_race', pet.get('speed_race', 0))
        else:
            entry['hp_max_race'] = pet.get('hp_max_race', 0)
            entry['phy_attack_race'] = pet.get('phy_attack_race', 0)
            entry['spe_attack_race'] = pet.get('spe_attack_race', 0)
            entry['phy_defence_race'] = pet.get('phy_defence_race', 0)
            entry['spe_defence_race'] = pet.get('spe_defence_race', 0)
            entry['speed_race'] = pet.get('speed_race', 0)

        entry['stage'] = pet.get('stage', 1)
        entry['stength_stage'] = pet.get('stength_stage', 1)
        entry['pet_evolution_id'] = pet.get('pet_evolution_id', [])
        entry['evolution_pet_id'] = pet.get('evolution_pet_id', [])
        entry['bosspetbase_id'] = pet.get('bosspetbase_id')
        entry['bosspetbase_id_arry'] = pet.get('bosspetbase_id_arry', [])
        entry['level_skill_conf_id'] = pet.get('level_skill_conf_id')
        entry['pet_feature'] = pet.get('pet_feature')
        entry['JL_res'] = pet.get('JL_res')
        entry['JL_small_res'] = pet.get('JL_small_res')
        entry['JL_shiny_res'] = pet.get('JL_shiny_res')
        entry['JL_small_shiny_res'] = pet.get('JL_small_shiny_res')
        entry['pet_scale'] = pet.get('pet_scale', 1)
        entry['proportion_male'] = pet.get('proportion_male')
        entry['talent_normal_chance'] = pet.get('talent_normal_chance')
        entry['talent_good_chance'] = pet.get('talent_good_chance')
        entry['talent_amazing_chance'] = pet.get('talent_amazing_chance')
        entry['talent_perfect_chance'] = pet.get('talent_perfect_chance')
        entry['pet_egg'] = pet.get('pet_egg')
        entry['egg_group'] = pet.get('egg_group', [])
        entry['move_type'] = pet.get('move_type', '')
        entry['pet_classis_id'] = pet.get('pet_classis_id')
        entry['enjoy_field_type'] = pet.get('enjoy_field_type', [])
        entry['hate_field_type'] = pet.get('hate_field_type', [])
        entry['habit_1'] = pet.get('habit_1', '')
        entry['weight_low'] = pet.get('weight_low')
        entry['weight_high'] = pet.get('weight_high')
        entry['height_low'] = pet.get('height_low')
        entry['height_high'] = pet.get('height_high')
        entry['wish_number'] = pet.get('wish_number')
        entry['have_shiny'] = 1 if pet_id in SHINY_PET_IDS else pet.get('have_shiny')
        entry['can_swim'] = pet.get('can_swim')
        entry['pet_egg_shining'] = pet.get('pet_egg_shining')
        entry['degenerate_pet_id'] = pet.get('degenerate_pet_id')
        entry['evolution_need_level'] = pet.get('evolution_need_level')
        entry['evolution_need'] = pet.get('evolution_need')
        entry['season_version'] = pet.get('season_version', '')

        ut = pet.get('unit_type', [])
        entry['types'] = [TYPE_MAP.get(t, str(t)) for t in ut] if ut else []

        cid = pet.get('pet_classis_id')
        entry['pet_classis_name'] = classis_map.get(cid, '') if cid else ''

        eft = pet.get('enjoy_field_type', [])
        entry['enjoy_field_names'] = [TYPE_MAP.get(t, str(t)) for t in eft] if eft else []
        hft = pet.get('hate_field_type', [])
        entry['hate_field_names'] = [TYPE_MAP.get(t, str(t)) for t in hft] if hft else []

        egg_groups = []
        pet_name = pet.get('name', '')
        pet_name_clean = pet_name.replace('\u200b', '').replace('\u200c', '').replace('\u200d', '').replace('\ufeff', '').strip()
        # 名称规范化：将拉丁字母 V/v/II 等统一替换为罗马数字
        def normalize_roman(name):
            import re
            # 将权杖后面的拉丁字母 V/v 替换为罗马数字 Ⅴ
            name = re.sub(r'权杖-([Vv])$', lambda m: '权杖-' + ('Ⅴ' if m.group(1).isupper() else 'ⅴ'), name)
            # 将权杖后面的拉丁字母 II 替换为罗马数字 Ⅱ
            name = re.sub(r'权杖-III$', '权杖-Ⅲ', name)
            name = re.sub(r'权杖-II$', '权杖-Ⅱ', name)
            name = re.sub(r'权杖-I$', '权杖-Ⅰ', name)
            name = re.sub(r'权杖-IV$', '权杖-Ⅳ', name)
            name = re.sub(r'权杖-VI$', '权杖-Ⅵ', name)
            name = re.sub(r'权杖-VII$', '权杖-Ⅶ', name)
            name = re.sub(r'权杖-VIII$', '权杖-Ⅷ', name)
            name = re.sub(r'权杖-IX$', '权杖-Ⅸ', name)
            name = re.sub(r'权杖-X$', '权杖-Ⅹ', name)
            return name
        # 名称修正映射表
        NAME_REMAP = {
            '权杖-V': '权杖-Ⅴ',
            '权杖-v': '权杖-Ⅴ',
            '权杖-II': '权杖-Ⅱ',
            '权杖-III': '权杖-Ⅲ',
            '权杖-IV': '权杖-Ⅳ',
            '权杖-VI': '权杖-Ⅵ',
            '权杖-VII': '权杖-Ⅶ',
            '权杖-VIII': '权杖-Ⅷ',
            '权杖-IX': '权杖-Ⅸ',
            '权杖-X': '权杖-Ⅹ',
        }
        lookup_name = NAME_REMAP.get(pet_name_clean, pet_name_clean)
        lookup_name_norm = normalize_roman(lookup_name)
        # 多种方式尝试匹配官方蛋组表
        official_egs = None
        for try_name in [lookup_name, pet_name_clean, lookup_name_norm]:
            if try_name in official_egg_groups:
                official_egs = official_egg_groups[try_name]
                break
        # 最后尝试：不区分全半角/特殊字符的模糊匹配
        if official_egs is None:
            def normalize_for_match(s):
                return s.replace(' ', '').replace('\u3000', '').replace('-', '').replace('－', '').replace('_', '')
            target_norm = normalize_for_match(pet_name_clean)
            for off_name, off_egs in official_egg_groups.items():
                if normalize_for_match(off_name) == target_norm:
                    official_egs = off_egs
                    break
        if official_egs:
            for eg_name in official_egs:
                eg_id = EGG_GROUP_NAME_TO_ID.get(eg_name, 15)
                egg_groups.append({
                    'id': eg_id,
                    'name': eg_name,
                    'desc': ''
                })
        else:
            raw_egs = pet.get('egg_group', [])
            if raw_egs:
                mapped_ids = []
                for eg in raw_egs:
                    gid = GAME_TO_ROCOTOOLS_EGG_GROUP.get(eg, 15)
                    mapped_ids.append(gid)
                    eg_name = EGG_GROUP_NAMES.get(gid, str(gid))
                    egg_groups.append({
                        'id': gid,
                        'name': eg_name,
                        'desc': ''
                    })
                entry['egg_group'] = mapped_ids
            else:
                egg_groups.append({
                    'id': 15,
                    'name': '无法孵蛋',
                    'desc': ''
                })
        entry['egg_groups'] = egg_groups

        # 蛋组覆盖映射：游戏配置中以下几只精灵的蛋组有误，以实际游戏孵蛋表现为准覆盖
        EGG_GROUP_OVERRIDE = {
            3752: [12, 13],  # 叮叮卯 -> 昆虫组+机械组
            3753: [12, 13],  # 飞飞钥 -> 昆虫组+机械组
            3616: [13, 3],   # 不咕钟 -> 机械组+天空组
            3617: [13, 3],   # 溯源钟 -> 机械组+天空组
            3663: [12, 13],  # 量风碗 -> 昆虫组+机械组
            3664: [12, 13],  # 测风蝉 -> 昆虫组+机械组
        }
        pet_pk = entry.get('id')
        if pet_pk in EGG_GROUP_OVERRIDE:
            correct_ids = EGG_GROUP_OVERRIDE[pet_pk]
            egg_groups = []
            for gid in correct_ids:
                egg_groups.append({
                    'id': gid,
                    'name': EGG_GROUP_NAMES.get(gid, str(gid)),
                    'desc': ''
                })
            entry['egg_group'] = correct_ids
            entry['egg_groups'] = egg_groups

        evo_chain = []
        evo_id = pet.get('pet_evolution_id', [None])
        evo_id = evo_id[0] if evo_id else None
        if evo_id and evolution and str(evo_id) in evolution:
            evo_data = evolution[str(evo_id)]
            for ce in evo_data.get('evolution_chain', []):
                evo_chain.append({
                    'pet_id': ce.get('petbase_id'),
                    'name': ce.get('pet_name', ''),
                    'stage': ce.get('stage', 0),
                    'level': ce.get('level'),
                    'evolution_need_level': ce.get('level'),
                    'evolution_need': ce.get('evolution_need')
                })
        entry['evolution_chain'] = evo_chain

        # 判断实装状态
        # 1. 测试精灵 → 永远未实装
        # 2. 进化链中任意一个已实装 → 已实装
        # 3. 自身满足已实装条件 → 已实装
        name = pet.get('name', '')
        if '测试' in name:
            is_released = False
        else:
            evo_id_for_release = pet.get('pet_evolution_id', [None])
            evo_id_for_release = evo_id_for_release[0] if evo_id_for_release else None
            is_released = False
            if evo_id_for_release and int(evo_id_for_release) in chain_released:
                is_released = chain_released[int(evo_id_for_release)]
            # 也检查自身是否已实装 (特殊获取精灵可能不在进化链判断范围内)
            if not is_released:
                is_released = is_pet_released(pet_id, pet)
        entry['released'] = is_released

        level_skills = []
        lsc_id = pet.get('level_skill_conf_id')
        if lsc_id and level_skill and str(lsc_id) in level_skill:
            ls_data = level_skill[str(lsc_id)]
            for lv in ls_data.get('level', []):
                sid = lv.get('param')
                sname = skill_map.get(sid, {}).get('name', str(sid)) if sid else ''
                level_skills.append({
                    'skill_id': sid,
                    'name': sname,
                    'level': lv.get('level_point', 0)
                })
        entry['level_skills'] = level_skills

        blood_skills = []
        if lsc_id and level_skill and str(lsc_id) in level_skill:
            ls_data = level_skill[str(lsc_id)]
            bslp = ls_data.get('blood_skill_level_point', 15)
            blood_keys = [k for k in ls_data if k.startswith('blood_skill_') and k != 'blood_skill_level_point']
            for bk in blood_skills_keys(ls_data):
                sid = ls_data.get(bk)
                if not sid:
                    continue
                sname = skill_map.get(sid, {}).get('name', str(sid)) if sid else ''
                stype_num = skill_map.get(sid, {}).get('type', 0) if sid else 0
                blood_skills.append({
                    'skill_id': sid,
                    'name': sname,
                    'type': TYPE_MAP.get(stype_num, str(stype_num)),
                    'level': bslp
                })
        entry['blood_skills'] = blood_skills

        machine_skills = []
        if lsc_id and level_skill and str(lsc_id) in level_skill:
            ls_data = level_skill[str(lsc_id)]
            for ms in ls_data.get('machine_skill_group', []):
                machine_skills.append({
                    'skill_id': ms.get('machine_skill_id'),
                    'name': ms.get('machine_skill_name', '')
                })
        entry['machine_skills'] = machine_skills

        # 专属技能（如银月狼王的「月蚀」、翼王的「疾风连袭」、帕尔的「恶念交换」）
        legendary_skill = None
        if lsc_id and level_skill and str(lsc_id) in level_skill:
            ls_data = level_skill[str(lsc_id)]
            legend_id = ls_data.get('legendary_skill')
            if legend_id:
                sk = skill_map.get(int(legend_id), {})
                dt = sk.get('skill_dam_type', 0)
                legendary_skill = {
                    'skill_id': int(legend_id),
                    'name': sk.get('name', str(legend_id)),
                    'type': TYPE_MAP.get(dt, str(dt))
                }
        entry['legendary_skill'] = legendary_skill

        pets.append(entry)

    # 检测新精灵：
    # 1. 与上次的 pets.json 对比（完全新增的精灵）
    # 2. 有 season_version 的特殊获取精灵（新赛季精灵，无图鉴编号）
    new_pet_ids = []
    prev_pets_path = os.path.join(output_dir, 'pets.json')
    prev_ids_path = os.path.join(output_dir, '_prev_pet_ids.json')
    if os.path.exists(prev_ids_path):
        try:
            prev_ids = set(load_json(prev_ids_path))
            curr_ids = set(p['id'] for p in pets)
            new_pet_ids = sorted(list(curr_ids - prev_ids))
        except Exception:
            pass
    
    # 额外加入：有 season_version 且已实装的特殊获取精灵（新赛季精灵）
    # 排除系统/测试/首领/道馆等非玩家可获取的精灵
    SYSTEM_PATTERNS = ['测试', '变形用', '玩法用', '老师', '首领-', '道馆', '模板', '随机精灵', '幸运惊喜盒', '木桶', '木桩', '无敌', 'BUFF', 'boss战', 'booss战', '专用', '任务用', '小游戏', '搭配', '击退', '不死', '配置版', '技能', '占位']
    season_new_ids = []
    for p in pets:
        if not p.get('season_version'):
            continue
        if not p.get('released'):
            continue
        if p.get('pictorial_book_id'):
            continue  # 有图鉴编号的不算"新特殊获取"
        name = p.get('name', '')
        if any(pat in name for pat in SYSTEM_PATTERNS):
            continue
        if p['id'] not in new_pet_ids:
            season_new_ids.append(p['id'])
    
    season_new_ids.sort()
    new_pet_ids = sorted(list(set(new_pet_ids + season_new_ids)))
    
    # 保存当前 ID 列表供下次对比
    save_json([p['id'] for p in pets], prev_ids_path)
    save_json(new_pet_ids, os.path.join(output_dir, 'new_pets.json'))

    save_json(pets, prev_pets_path)
    print(f"  pets.json: {len(pets)} entries")
    if new_pet_ids:
        print(f"  new_pets.json: {len(new_pet_ids)} new pets (season_new: {len(season_new_ids)})")


def blood_skills_keys(ls_data):
    return [k for k in ls_data if k.startswith('blood_skill_') and k != 'blood_skill_level_point']


def convert_skills(bin_dir, output_dir):
    """Convert skill data to RocoTools skills.json format."""
    print("Converting skills...")
    skill_conf = load_table(bin_dir, 'BinDataCompressed', 'SKILL_CONF')
    if not skill_conf:
        print("  ERROR: SKILL_CONF not found")
        return

    skills = []
    for sid_str, sk in sorted(skill_conf.items(), key=lambda x: int(x[0])):
        entry = OrderedDict()
        entry['id'] = sk.get('id', int(sid_str))
        entry['name'] = sk.get('name', '')
        entry['desc'] = sk.get('desc', '')
        entry['flavor_text'] = sk.get('flavor_text', '')
        entry['type'] = TYPE_MAP.get(sk.get('type', 0), str(sk.get('type', '')))
        entry['skill_type'] = DAMAGE_TYPE_MAP.get(sk.get('damage_type'), '变化')
        entry['skill_dam_type'] = sk.get('skill_dam_type')
        entry['energy_cost'] = sk.get('energy_cost', [])
        entry['dam_para'] = sk.get('dam_para', [])
        entry['skill_priority'] = sk.get('skill_priority')
        entry['target_type'] = sk.get('target_type')
        entry['target_count'] = sk.get('target_count')
        entry['cd_round'] = sk.get('cd_round', [])
        entry['hit_para'] = sk.get('hit_para')
        entry['can_changed'] = sk.get('can_changed')
        entry['icon'] = sk.get('icon', '')
        skills.append(entry)

    save_json(skills, os.path.join(output_dir, 'skills.json'))
    print(f"  skills.json: {len(skills)} entries")


def convert_features(bin_dir, output_dir):
    """Convert feature/trait data."""
    print("Converting features...")
    features = load_table(bin_dir, 'BinDataCompressed', 'OWL_FEATURE_CONF')
    if not features:
        print("  OWL_FEATURE_CONF not found, skipping")
        return

    result = []
    for fid_str, ft in sorted(features.items(), key=lambda x: int(x[0])):
        entry = OrderedDict()
        entry['id'] = ft.get('id', int(fid_str))
        entry['name'] = ft.get('name', '')
        entry['desc'] = ft.get('desc', '')
        entry['type'] = ft.get('type')
        entry['icon'] = ft.get('icon', '')
        result.append(entry)

    save_json(result, os.path.join(output_dir, 'features.json'))
    print(f"  features.json: {len(result)} entries")


def convert_type_relations(bin_dir, output_dir):
    """Convert type effectiveness data."""
    print("Converting type relations...")
    type_dict = load_table(bin_dir, 'BinDataCompressed', 'TYPE_DICTIONARY')
    if not type_dict:
        print("  TYPE_DICTIONARY not found, skipping")
        return

    relations = []
    for tid_str, td in sorted(type_dict.items(), key=lambda x: int(x[0])):
        tid = int(tid_str)
        entry = OrderedDict()
        entry['id'] = tid
        entry['name'] = td.get('type_name', '')
        entry['short_name'] = td.get('short_name', '')

        restrain = {}
        for k, v in td.items():
            if k.startswith('type_restraint'):
                target_type = int(k.replace('type_restraint', ''))
                if v != 0:
                    restrain[str(target_type)] = v
        entry['restraint'] = restrain
        relations.append(entry)

    save_json(relations, os.path.join(output_dir, 'type_relations.json'))
    print(f"  type_relations.json: {len(relations)} entries")

    type_id_map = {str(int(k)): v.get('short_name', v.get('type_name', '')) for k, v in type_dict.items()}
    save_json(type_id_map, os.path.join(output_dir, 'type_id_map.json'))
    print(f"  type_id_map.json: {len(type_id_map)} entries")


def convert_natures(bin_dir, output_dir):
    """Convert nature data."""
    print("Converting natures...")
    natures = load_table(bin_dir, 'BinDataCompressed', 'NATURE_CONF')
    if not natures:
        print("  NATURE_CONF not found, skipping")
        return

    STAT_MAP = {80: 'hp_max', 81: 'phy_attack', 82: 'spe_attack', 83: 'phy_defence', 84: 'spe_defence', 85: 'speed'}

    result = []
    for nid_str, nat in sorted(natures.items(), key=lambda x: int(x[0])):
        if not nat.get('is_player_pet_nature', False):
            continue
        entry = OrderedDict()
        entry['id'] = nat.get('id', int(nid_str))
        entry['name'] = nat.get('name', '')
        pos = nat.get('positive_effect')
        neg = nat.get('negative_effect')
        entry['positive_effect'] = STAT_MAP.get(pos, str(pos) if pos else None)
        entry['negative_effect'] = STAT_MAP.get(neg, str(neg) if neg else None)
        entry['positive_effect_proportion'] = nat.get('positive_effect_proportion')
        entry['negative_effect_proportion'] = nat.get('negative_effect_proportion')
        result.append(entry)

    save_json(result, os.path.join(output_dir, 'natures.json'))
    print(f"  natures.json: {len(result)} entries")


def convert_egg_conf(bin_dir, output_dir):
    """Convert egg group config."""
    print("Converting egg conf...")
    egg_type = load_table(bin_dir, 'BinDataCompressed', 'EGG_TYPE_CONF')
    pet_egg = load_table(bin_dir, 'BinDataCompressed', 'PET_EGG_CONF')
    random_egg = load_table(bin_dir, 'BinDataCompressed', 'PET_RANDOM_EGG_CONF')

    EGG_GROUP_NAMES = {
        1: '动物组', 2: '妖精组', 3: '天空组', 4: '巨灵组', 5: '两栖组',
        6: '拟人组', 7: '植物组', 8: '海洋组', 9: '魔力组', 10: '软体组',
        11: '大地组', 12: '昆虫组', 13: '机械组', 14: '龙组', 15: '无法孵蛋',
    }
    # 游戏客户端 PETBASE_CONF.egg_group 存的是 PET_LIKE_ELEMENT_CONF 的 ID（1~15），
    # 与 RocoTools 自编的 EGG_GROUP_NAMES 顺序不同，回退读原表时必须先做编号映射
    GAME_TO_ROCOTOOLS_EGG_GROUP = {
        1: 15,  # 未发现 -> 无法孵蛋
        2: 4,   # 巨灵 -> 巨灵组
        3: 5,   # 两栖 -> 两栖组
        4: 12,  # 昆虫 -> 昆虫组
        5: 3,   # 天空 -> 天空组
        6: 1,   # 动物 -> 动物组
        7: 2,   # 妖精 -> 妖精组
        8: 7,   # 植物 -> 植物组
        9: 6,   # 拟人 -> 拟人组
        10: 10, # 软体 -> 软体组
        11: 11, # 大地 -> 大地组
        12: 9,  # 魔力 -> 魔力组
        13: 8,  # 海洋 -> 海洋组
        14: 14, # 龙 -> 龙组
        15: 13, # 机械 -> 机械组
    }

    result = {
        'egg_groups': [],
        'egg_pets': []
    }

    for gid in sorted(EGG_GROUP_NAMES.keys()):
        result['egg_groups'].append({
            'id': gid,
            'name': EGG_GROUP_NAMES[gid],
            'desc': ''
        })

    if pet_egg:
        for pid_str, pe in sorted(pet_egg.items(), key=lambda x: int(x[0])):
            result['egg_pets'].append({
                'id': int(pid_str),
                'name': pe.get('name', ''),
                'pet_egg_id': pe.get('pet_egg_id'),
                'egg_group': pe.get('egg_group', [])
            })

    if random_egg:
        result['random_egg'] = []
        for rid_str, re in sorted(random_egg.items(), key=lambda x: int(x[0])):
            result['random_egg'].append(re)

    save_json(result, os.path.join(output_dir, 'egg_conf.json'))
    print(f"  egg_conf.json: {len(result.get('egg_groups', []))} groups, {len(result.get('egg_pets', []))} pets")


def convert_bloods(bin_dir, output_dir):
    """Convert bloodline data."""
    print("Converting bloods...")
    blood = load_table(bin_dir, 'BinDataCompressed', 'PET_BLOOD_CONF')
    if not blood:
        print("  PET_BLOOD_CONF not found, skipping")
        return

    result = []
    for bid_str, bd in sorted(blood.items(), key=lambda x: int(x[0])):
        entry = OrderedDict()
        entry['id'] = bd.get('id', int(bid_str))
        entry['name'] = bd.get('name', '')
        entry['desc'] = bd.get('desc', '')
        result.append(entry)

    save_json(result, os.path.join(output_dir, 'bloods.json'))
    print(f"  bloods.json: {len(result)} entries")


def main():
    if len(sys.argv) < 3:
        print("Usage: python convert_to_rocotools.py <bin_dir> <output_dir>")
        print("  bin_dir:   path to the Bin directory (containing BinDataCompressed, BinConf, etc.)")
        print("  output_dir: path to RocoTools src/assets/data directory")
        sys.exit(1)

    bin_dir = sys.argv[1]
    output_dir = sys.argv[2]

    if not os.path.isdir(bin_dir):
        print(f"ERROR: Bin directory not found: {bin_dir}")
        sys.exit(1)

    os.makedirs(output_dir, exist_ok=True)

    print(f"Source: {bin_dir}")
    print(f"Output: {output_dir}")
    print()

    convert_pets(bin_dir, output_dir)
    convert_skills(bin_dir, output_dir)
    convert_features(bin_dir, output_dir)
    convert_type_relations(bin_dir, output_dir)
    convert_natures(bin_dir, output_dir)
    convert_egg_conf(bin_dir, output_dir)
    convert_bloods(bin_dir, output_dir)

    print("\nDone! All JSON files generated.")


if __name__ == '__main__':
    main()

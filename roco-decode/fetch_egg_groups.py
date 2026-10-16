"""Fetch official egg group data from the Roco Kingdom World compendium page."""

import json
import os
import re
import urllib.request

URL = 'https://static.gamecenter.qq.com/xgame/roco-kingdom/compendium/egg.html'
OUTPUT_PATH = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'official_egg_groups.json')


def main():
    req = urllib.request.Request(URL, headers={'User-Agent': 'Mozilla/5.0'})
    resp = urllib.request.urlopen(req, timeout=15)
    html = resp.read().decode('utf-8')

    m = re.search(r'async function init\(\)\{const data = (\{.*?\});', html, re.DOTALL)
    if not m:
        print('  [ERROR] 未找到蛋组数据')
        return 1

    data = json.loads(m.group(1))
    spirits = data.get('s', [])

    pet_egg_groups = {}
    for s in spirits:
        name = s.get('nm', '')
        egg_groups = s.get('eg', [])
        if name and egg_groups:
            pet_egg_groups[name] = egg_groups

    with open(OUTPUT_PATH, 'w', encoding='utf-8') as f:
        json.dump(pet_egg_groups, f, ensure_ascii=False, indent=2)

    print('  官方蛋组数据: {} 只精灵'.format(len(pet_egg_groups)))
    return 0


if __name__ == '__main__':
    exit(main())

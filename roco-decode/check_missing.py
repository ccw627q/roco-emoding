import json

with open(r'E:\rocom-capture\roco-decode\official_egg_groups.json', 'r', encoding='utf-8') as f:
    official = json.load(f)

with open(r'E:\rocom-capture\RocoTools\src\assets\data\pets.json', 'r', encoding='utf-8') as f:
    pets = json.load(f)

check_names = ['霹雳迪迪', '火羽', '飞飞钥', '森豆丁', '迪莫', '喵喵', '火花', '帕尔萨斯', '绒绒']
print('=== 关键宠物验证 ===')
for name in check_names:
    pet = next((p for p in pets if name in p.get('name', '')), None)
    if pet:
        egs = [g['name'] for g in pet.get('egg_groups', [])]
        print(name + ' (ID:' + str(pet.get('id','?')) + '): ' + str(egs))
    else:
        print(name + ': NOT FOUND')

print('\n=== 蛋组分布 ===')
group_counts = {}
for p in pets:
    for g in p.get('egg_groups', []):
        gn = g['name']
        if gn not in group_counts:
            group_counts[gn] = 0
        group_counts[gn] += 1

for gn, c in sorted(group_counts.items(), key=lambda x: -x[1]):
    print('  ' + gn + ': ' + str(c))

print('\n=== 仍为无法孵蛋的已实装宠物 ===')
cant_breed = [p for p in pets if p.get('pictorial_book_id') and len(p.get('egg_groups',[])) == 1 and p['egg_groups'][0]['name'] == '无法孵蛋']
print('共 ' + str(len(cant_breed)) + ' 只')
for p in cant_breed[:20]:
    print('  ' + p['name'] + ' (ID:' + str(p.get('id','?')) + ')')

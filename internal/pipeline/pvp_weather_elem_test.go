package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

func TestPvpWeatherElementSkill(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	cases := map[int32]int32{
		0: 6, 1: 6, // 无天气/晴天:天光本身光系
		3: 5, 4: 5, // 雨天→水
		5: 9, 9: 9, // 暴风雪/小雪→冰
		6:  8,  // 沙暴→地
		14: 11, // 雷鸣→电
	}
	for weather, want := range cases {
		if got := pvpEffectiveElem(&pvpState{weather: weather}, 7060220, 6); got != want {
			t.Fatalf("weather %d: elem=%d, want %d", weather, got, want)
		}
	}
	if got := pvpEffectiveElem(&pvpState{weather: 3}, 7040390, 4); got != 4 {
		t.Fatalf("normal skill elem changed: %d", got)
	}

	// 雨天水系天光:对火系目标获得本系 + 克制 + 雨天 75%,应明显高于晴天光系。
	u := &pvpPet{PetID: 1, Base: 3002, Lv: 60, Hp: 600, Matk: 300, Patk: 300,
		Buffs: []pvpBuff{}}
	tgtPet := &pvpPet{PetID: 2, Base: 3003, Hp: 600, Pdef: 150, Mdef: 150}
	tgt := p.pvpDmgTarget(tgtPet, 600)
	clear, _, _ := p.pvpEstDamage(&pvpState{}, u, 7060220, tgt)
	rain, _, _ := p.pvpEstDamage(&pvpState{weather: 3}, u, 7060220, tgt)
	if clear <= 0 || rain <= clear*3 {
		t.Fatalf("天光 rain=%d clear=%d, want rain much higher", rain, clear)
	}
}

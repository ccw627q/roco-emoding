package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

func TestPvpSpeedBuffs(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}

	// 速度码 6:<100 是固定点数,>=100 是万分比。
	if e, ok := db.BuffEffectOf(20010090); !ok || e.SpdAdd != -10 || e.SpdU != 0 {
		t.Fatalf("减速印记 = %+v, ok=%v", e, ok)
	}
	if e, ok := db.BuffEffectOf(20010100); !ok || e.SpdAdd != 10 || e.SpdU != 0 {
		t.Fatalf("速度提升 = %+v, ok=%v", e, ok)
	}
	if e, ok := db.BuffEffectOf(20010330); !ok || e.SpdU != 3000 || e.SpdAdd != 0 {
		t.Fatalf("速度等级提升 = %+v, ok=%v", e, ok)
	}

	// 减速印记 2 层:200-20=180;速度提升 13 层:198+130-20=308。
	slow := &pvpPet{PetID: 1, Spd: 200, Buffs: []pvpBuff{{ID: 20010090, Stack: 2}}}
	if got := p.pvpEffectiveSpeed(slow); got != 180 {
		t.Fatalf("减速印记 effective speed = %d, want 180", got)
	}
	fast := &pvpPet{PetID: 2, Spd: 198, Buffs: []pvpBuff{{ID: 20010100, Stack: 13}, {ID: 20010090, Stack: 2}}}
	if got := p.pvpEffectiveSpeed(fast); got != 308 {
		t.Fatalf("速度提升 effective speed = %d, want 308", got)
	}
	// 百分比:先加固定值再乘百分比。
	mix := &pvpPet{PetID: 3, Spd: 200, Buffs: []pvpBuff{{ID: 20010090, Stack: 2}, {ID: 20010330, Stack: 1}}}
	if got := p.pvpEffectiveSpeed(mix); got != 234 {
		t.Fatalf("混合速度 effective = %d, want 234", got)
	}
	// pvpDmgTarget 也只拿实际速度。
	if tgt := p.pvpDmgTarget(slow, 1000); tgt.spd != 180 {
		t.Fatalf("target speed = %d, want 180", tgt.spd)
	}
	// 卡片展示实际速度。
	if brief := p.pvpPetBrief(slow, nil); brief["spd"] != int32(180) || brief["spdBase"] != int32(200) {
		t.Fatalf("speed payload = %#v", brief)
	}
	badges, _ := p.pvpPetBrief(slow, nil)["buffs"].([]map[string]any)
	if len(badges) != 1 || badges[0]["k"] != "s-" || badges[0]["n"] != "减速印记" {
		t.Fatalf("减速印记 badge = %#v", badges)
	}

	// 服务器未下发实际速度时,用 speed_min/speed_max 显示可能范围,不再显示 —。
	unknown := &pvpPet{PetID: 5, Spd: 0, SpdMin: 173, SpdMax: 254}
	if brief := p.pvpPetBrief(unknown, nil); brief["spd"] != int32(0) || brief["spdRange"] != "173~254" {
		t.Fatalf("speed range payload = %#v", brief)
	}
	team := pvpTeam{Pets: []pvpPet{{PetID: 5}}}
	mergePvpTeam(&team, pvpTeam{Pets: []pvpPet{{PetID: 5, SpdMin: 173, SpdMax: 254}}})
	if team.Pets[0].SpdMin != 173 || team.Pets[0].SpdMax != 254 {
		t.Fatalf("speed range merge = %+v", team.Pets[0])
	}

	// 闪击的速度差按实际速度:200 vs 190 有 +20 档,减速后 180 vs 190 没有。
	atk := &pvpPet{PetID: 4, Lv: 60, Patk: 300, Spd: 200}
	tgt := &pvpDmgTarget{pdef: 200, spd: 190, curHp: 100000}
	noDebuff, _, _ := p.pvpEstDamage(&pvpState{}, atk, 7150250, tgt)
	atk.Buffs = []pvpBuff{{ID: 20010090, Stack: 2}}
	debuffed, _, _ := p.pvpEstDamage(&pvpState{}, atk, 7150250, tgt)
	if noDebuff <= debuffed {
		t.Fatalf("闪击 speed tier should drop after 减速: no=%d debuffed=%d", noDebuff, debuffed)
	}
}

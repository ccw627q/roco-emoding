package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

// 饮雪狂兽:冰雪魂魄(暴风雪时冰系技能威力+100%) + 雪原狩猎(暴风雪时本次技能威力+50)。
func TestPvpBlizzardTraitSkill(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	be, ok := db.BuffEffectOf(20231260)
	if !ok || be.Weather != 5 || be.ElemPowPct[9] != 10000 {
		t.Fatalf("冰雪魂魄 effect = %+v, ok=%v", be, ok)
	}
	sb, ok := db.SkillBattleOf(7090460)
	if !ok || sb.Weather != 5 || sb.WeatherPower != 50 {
		t.Fatalf("雪原狩猎 battle = %+v, ok=%v", sb, ok)
	}
	pc, ok := db.PetCombatOf(3343)
	if !ok || pc.FeatureName != "冰雪魂魄" {
		t.Fatalf("饮雪狂兽 feature = %q, ok=%v", pc.FeatureName, ok)
	}

	u := &pvpPet{PetID: 1, Base: 3343, Lv: 60, Patk: 300, Matk: 100, Spd: 200,
		Buffs: []pvpBuff{{ID: 20231260, Stack: 1}}}
	tgt := p.pvpDmgTarget(&pvpPet{Base: 3003, Pdef: 120, Mdef: 100, Spd: 100, Hp: 500}, 500)
	sunny, _, _ := p.pvpEstDamage(&pvpState{weather: 1}, u, 7090460, tgt)
	blizzard, _, _ := p.pvpEstDamage(&pvpState{weather: 5}, u, 7090460, tgt)
	if blizzard <= sunny {
		t.Fatalf("blizzard damage = %d, sunny = %d", blizzard, sunny)
	}
	// 85→135 威力(+50),冰系再 +100%,理论约 3.18 倍;取整后允许 3.0~3.3。
	if blizzard < sunny*30/10 || blizzard > sunny*33/10 {
		t.Fatalf("blizzard trait+skill mismatch: sunny=%d blizzard=%d", sunny, blizzard)
	}
}

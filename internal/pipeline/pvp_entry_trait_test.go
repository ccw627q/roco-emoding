package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

// 音速犬特性专注力:每次入场首回合物攻+100%(10层×10%),用一次即消失,
// 换下再上场才重新触发。服务器快照没带 buff 时静态补入;
// 目标物防 166 时 跌落(120,恶克水/幽2×)=665。
func TestPvpEntryTrait(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}

	pc, ok := db.PetCombatOf(3071)
	if !ok || len(pc.FeatureEntry) != 1 || pc.FeatureEntry[0][0] != 20010014 || pc.FeatureEntry[0][1] != 10 {
		t.Fatalf("音速犬 feature entry = %+v, ok=%v", pc.FeatureEntry, ok)
	}

	u := &pvpPet{PetID: 6, Base: 3071, Lv: 60, Patk: 255, Matk: 97, Spd: 225,
		Pdef: 171, Mdef: 150, Energy: 7, HasEnergy: true}
	tgt := p.pvpDmgTarget(&pvpPet{Base: 3433, Pdef: 166, Mdef: 184, Spd: 260, Hp: 374}, 374)

	// 入场回合、尚未行动:专注力 +100% 生效,恶系克制 2× → 665。
	entry := &pvpState{round: 5, entryRound: map[int32]int32{6: 5}, burstPending: map[int32]bool{6: true}}
	if dmg, _, _ := p.pvpEstDamage(entry, u, 7180290, tgt); dmg != 665 {
		t.Fatalf("专注力入场伤害 = %d, want 665", dmg)
	}
	// 同一回合已经行动过(burstPending 被消耗)→ 特性立即失效,不再按 665 算。
	used := &pvpState{round: 5, entryRound: map[int32]int32{6: 5}, burstPending: map[int32]bool{6: false}}
	if dmg, _, _ := p.pvpEstDamage(used, u, 7180290, tgt); dmg != 332 {
		t.Fatalf("专注力用一次后伤害 = %d, want 332", dmg)
	}
	// 入场回合没行动就过去了:特性过期。
	expired := &pvpState{round: 6, entryRound: map[int32]int32{6: 5}, burstPending: map[int32]bool{6: true}}
	if dmg, _, _ := p.pvpEstDamage(expired, u, 7180290, tgt); dmg != 332 {
		t.Fatalf("专注力过期伤害 = %d, want 332", dmg)
	}
	// 换下再上:新入场回合重新触发(用一次后同样失效)。
	reenter := &pvpState{round: 7, entryRound: map[int32]int32{6: 7}, burstPending: map[int32]bool{6: true}}
	if dmg, _, _ := p.pvpEstDamage(reenter, u, 7180290, tgt); dmg != 665 {
		t.Fatalf("再次入场伤害 = %d, want 665", dmg)
	}
	if dmg, _, _ := p.pvpEstDamage(&pvpState{round: 7, entryRound: map[int32]int32{6: 7}, burstPending: map[int32]bool{6: false}}, u, 7180290, tgt); dmg != 332 {
		t.Fatalf("再次入场用一次后伤害 = %d, want 332", dmg)
	}
	// 只有 burstPending(入场信号)且回合未知时也要生效。
	if dmg, _, _ := p.pvpEstDamage(&pvpState{burstPending: map[int32]bool{6: true}}, u, 7180290, tgt); dmg != 665 {
		t.Fatalf("burstPending 入场伤害 = %d, want 665", dmg)
	}
	// 服务器已下发专注力时不重复叠加;这是服务器状态,即使本地已消耗仍以服务器为准。
	withBuff := *u
	withBuff.Buffs = []pvpBuff{{ID: 20010014, Stack: 10}}
	if dmg, _, _ := p.pvpEstDamage(entry, &withBuff, 7180290, tgt); dmg != 665 {
		t.Fatalf("服务器已带专注力时伤害 = %d, want 665", dmg)
	}
	if dmg, _, _ := p.pvpEstDamage(used, &withBuff, 7180290, tgt); dmg != 665 {
		t.Fatalf("服务器仍带专注力时伤害 = %d, want 665", dmg)
	}
	// 任意其他宠物没有该特性,入场也不加攻。
	other := &pvpPet{PetID: 9, Base: 3005, Lv: 60, Patk: 255, Matk: 97}
	if dmg, _, _ := p.pvpEstDamage(entry, other, 7180290, tgt); dmg != 332 {
		t.Fatalf("无入场特性伤害 = %d, want 332", dmg)
	}

	// 卡片徽章:入场回合补出专注力×10,行动后/过期不再补。
	briefPet := p.pvpEntryBuffPet(entry, u)
	if len(briefPet.Buffs) != 1 || briefPet.Buffs[0].ID != 20010014 || briefPet.Buffs[0].Stack != 10 {
		t.Fatalf("entry brief buffs = %+v", briefPet.Buffs)
	}
	if len(u.Buffs) != 0 {
		t.Fatalf("entry brief mutated original pet: %+v", u.Buffs)
	}
	for name, st := range map[string]*pvpState{"used": used, "expired": expired} {
		if got := p.pvpEntryBuffPet(st, u); len(got.Buffs) != 0 {
			t.Fatalf("%s brief buffs = %+v", name, got.Buffs)
		}
	}
}

package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

// 雨天(小雨/大雨):水系技能威力 +75%,与其他威力百分比相加后再算本系/克制。
func TestPvpRainWeather(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	u := &pvpPet{PetID: 1, Base: 3005, Lv: 60, Matk: 300, Patk: 100, Spd: 200}
	tgt := p.pvpDmgTarget(&pvpPet{Base: 3003, Pdef: 120, Mdef: 100, Hp: 500, Spd: 100}, 500)

	sunny := &pvpState{weather: 1}
	rain := &pvpState{weather: 3}
	heavyRain := &pvpState{weather: 4}
	waterNo, _, _ := p.pvpEstDamage(sunny, u, 7050210, tgt) // 天洪,水系
	waterRain, _, _ := p.pvpEstDamage(rain, u, 7050210, tgt)
	waterHeavy, _, _ := p.pvpEstDamage(heavyRain, u, 7050210, tgt)
	if waterRain <= waterNo || waterHeavy != waterRain {
		t.Fatalf("rain water damage = %d/%d, sunny=%d", waterRain, waterHeavy, waterNo)
	}
	if waterRain < waterNo*17/10 || waterRain > waterNo*18/10 {
		t.Fatalf("rain +75%% mismatch: sunny=%d rain=%d", waterNo, waterRain)
	}

	// 非水系技能不受雨天影响。
	ghostNo, _, _ := p.pvpEstDamage(sunny, u, 7170220, tgt) // 灵媒,幽系
	ghostRain, _, _ := p.pvpEstDamage(rain, u, 7170220, tgt)
	if ghostNo != ghostRain {
		t.Fatalf("non-water skill changed by rain: %d -> %d", ghostNo, ghostRain)
	}

	if !pvpIsRain(3) || !pvpIsRain(4) || pvpIsRain(1) ||
		pvpWeatherName(3) != "雨天" || pvpWeatherName(5) != "暴风雪" ||
		pvpWeatherName(6) != "沙暴" || pvpWeatherName(14) != "雷鸣" ||
		pvpWeatherName(1) != "" || pvpWeatherName(2) != "" || pvpWeatherName(9) != "" {
		t.Fatalf("weather mapping mismatch")
	}
}

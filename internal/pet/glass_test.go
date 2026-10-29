package pet

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

func TestFillGlass(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pet{GlassType: gamedata.GlassCommon, GlassValue: 1048611}
	FillGlass(db, p)
	if p.Glass == nil || p.Glass.Particle != "四角星" || p.Glass.Name != "亮X暗 - 浅红紫" ||
		p.Glass.Color1 != "#fdcdd3" || p.Glass.Color2 != "#b869ed" ||
		p.Glass.ParticleID != 1 || p.Glass.ColorID != 35 {
		t.Fatalf("glass = %+v", p.Glass)
	}
	// 赛季炫彩:type=2/value=2/3 的岚鸟分别是 S2 狂欢怪谈 / S3 铅字幻梦。
	season2 := &Pet{GlassType: gamedata.GlassHidden, GlassValue: 2, BaseConfID: 3037}
	FillGlass(db, season2)
	if season2.Glass == nil || season2.Glass.Particle != "" ||
		season2.Glass.Name != "狂欢怪谈" || season2.Glass.Season != 2 ||
		season2.Glass.HiddenID != 2 {
		t.Fatalf("season2 = %+v", season2.Glass)
	}
	season3 := &Pet{GlassType: gamedata.GlassHidden, GlassValue: 3, BaseConfID: 3037}
	FillGlass(db, season3)
	if season3.Glass == nil || season3.Glass.Particle != "" ||
		season3.Glass.Name != "铅字幻梦" || season3.Glass.Season != 3 {
		t.Fatalf("season3 = %+v", season3.Glass)
	}
	// 同 type=2/value=1 无论什么 base 都是 S1 暗夜拾光。
	season1 := &Pet{GlassType: gamedata.GlassHidden, GlassValue: 1, BaseConfID: 3437}
	FillGlass(db, season1)
	if season1.Glass == nil || season1.Glass.Name != "暗夜拾光" || season1.Glass.Season != 1 {
		t.Fatalf("season1 = %+v", season1.Glass)
	}
	plain := &Pet{}
	FillGlass(db, plain)
	if plain.Glass != nil {
		t.Fatalf("plain glass = %+v", plain.Glass)
	}
}

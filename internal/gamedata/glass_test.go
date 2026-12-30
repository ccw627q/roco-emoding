package gamedata

import "testing"

func TestGlassStyleOf(t *testing.T) {
	db, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	// 普通炫彩:glass_value = (粒子1 << 20) | 配色35。
	st, particle, ok := db.GlassStyleOf(GlassCommon, 1048611)
	if !ok || particle != "四角星" || st.Name != "亮X暗 - 浅红紫" ||
		st.Color1 != "#fdcdd3" || st.Color2 != "#b869ed" {
		t.Fatalf("common glass = %+v particle=%q ok=%v", st, particle, ok)
	}
	if got := db.GlassDesc(GlassCommon, 1048611); got != "四角星·亮X暗 - 浅红紫" {
		t.Fatalf("common desc = %q", got)
	}
	// 隐藏炫彩:glass_value 直接是 HIDDEN_GLASS_CONF.id。
	st, particle, ok = db.GlassStyleOf(GlassHidden, 1)
	if !ok || particle != "" || st.Name != "暗夜拾光" ||
		st.Color1 != "#120826" || st.Color2 != "#e6d14c" {
		t.Fatalf("hidden glass = %+v particle=%q ok=%v", st, particle, ok)
	}
	if got := db.GlassDesc(GlassHidden, 1); got != "暗夜拾光" {
		t.Fatalf("hidden desc = %q", got)
	}
	if _, _, ok := db.GlassStyleOf(GlassNull, 0); ok {
		t.Fatal("null glass should be unknown")
	}
	// 赛季炫彩按隐藏表解释,与 petbase 无关。
	st, particle, ok = db.GlassStyleForBase(GlassHidden, 1, 3437) // 燃薪虫同样带 S1
	if !ok || particle != "" || st.Name != "暗夜拾光" || st.Season != 1 {
		t.Fatalf("season S1 = %+v particle=%q ok=%v", st, particle, ok)
	}
	if st, _, ok := db.GlassStyleForBase(GlassHidden, 2, 3037); !ok || st.Name != "狂欢怪谈" || st.Season != 2 {
		t.Fatalf("season S2 = %+v ok=%v", st, ok) // 岚鸟 gid 50045
	}
	if st, _, ok := db.GlassStyleForBase(GlassHidden, 3, 3037); !ok || st.Name != "铅字幻梦" || st.Season != 3 {
		t.Fatalf("season S3 = %+v ok=%v", st, ok) // 岚鸟 gid 70071
	}
	if st, _, ok := db.GlassStyleForBase(GlassHidden, 4, 0); !ok || st.Name != "月涌狂想" || st.Season != 4 {
		t.Fatalf("season S4 = %+v ok=%v", st, ok)
	}
	if st, particle, ok := db.GlassStyleForBase(GlassHidden, 5, 0); !ok || particle != "" ||
		st.Name != "圣龙宝藏" || st.Season != 5 {
		t.Fatalf("season S5 = %+v particle=%q ok=%v", st, particle, ok)
	}
	if st, particle, ok := db.GlassStyleForBase(GlassHidden, 6, 0); !ok || particle != "" ||
		st.Name != "共绘祈愿" || st.Season != 6 {
		t.Fatalf("season S6 = %+v particle=%q ok=%v", st, particle, ok)
	}
	// 隐藏表没有的 type=2 value 才是新格式爱心 + 色卡。
	if st, particle, ok := db.GlassStyleForBase(GlassHidden, 10, 0); !ok || particle != "爱心" ||
		st.Name != "亮X亮 - 青紫" {
		t.Fatalf("direct heart = %+v particle=%q ok=%v", st, particle, ok)
	}
	// 新格式其他粒子:3=方块,4=镂空五角星。
	if _, particle, ok := db.GlassStyleForBase(3, 24, 0); !ok || particle != "方块" {
		t.Fatalf("direct square particle = %q ok=%v", particle, ok)
	}
	if _, particle, ok := db.GlassStyleForBase(4, 2, 0); !ok || particle != "镂空五角星" {
		t.Fatalf("direct hollow particle = %q ok=%v", particle, ok)
	}
	// 隐藏黑白(1000)没有赛季宠物限制,任何 base 都按隐藏。
	if st, _, ok := db.GlassStyleForBase(GlassHidden, 1000, 1); !ok || st.Name != "黑白" {
		t.Fatalf("hidden black/white = %+v ok=%v", st, ok)
	}
}

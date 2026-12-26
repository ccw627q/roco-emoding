package pipeline

import (
	"testing"
	"time"

	"github.com/ccw627q/roco-emoding/internal/scene"
)

func TestCloudKindMapping(t *testing.T) {
	cases := []struct {
		cfg  int32
		want string
	}{
		{296001, "white"},
		{296002, "dual"},
		{296003, "berry"},
		{296004, "rainbow"},
		{296005, "door"},
		{296006, "newyear"},
		{296007, "big_white"},
		{296008, "big_shiny"},
		{296009, ""},
		{29401, ""},
	}
	for _, tc := range cases {
		if got := cloudKind(tc.cfg); got != tc.want {
			t.Fatalf("cloudKind(%d) = %q, want %q", tc.cfg, got, tc.want)
		}
	}

	ts := newWildTracker(10003)
	now := time.Now()
	a := scene.NpcActor{ActorID: 1001, LogicID: 2001, CfgID: 296004, Lv: 50, Pos: scene.Position{X: 100, Y: 200, Z: 30}}
	if !isS6Cloud(a) {
		t.Fatal("expected 296004 to be S6 cloud")
	}
	trackCloud(ts, a, now)
	if c, ok := ts.clouds[1001]; !ok || c.kind != "rainbow" || c.cfgID != 296004 {
		t.Fatalf("unexpected tracked cloud: %+v", c)
	}
}

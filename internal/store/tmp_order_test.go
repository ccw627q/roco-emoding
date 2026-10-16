package store

import "testing"

func TestTmpBuildOrderMulti(t *testing.T) {
	cases := []Filter{
		{Sort: "voice,height", Order: "desc,asc"},
		{Sort: "height", Order: "asc"},
		{Sort: "", Order: ""},
		{Sort: "voice,height,weight", Order: "desc"},
		{Sort: "boxpos,voice", Order: "asc,desc"},
		{Sort: "voice,voice", Order: "desc,asc"},
		{Sort: "bogus,height", Order: "asc,desc"},
	}
	for _, c := range cases {
		t.Logf("sort=%q order=%q -> %s", c.Sort, c.Order, buildOrder(c))
	}
}
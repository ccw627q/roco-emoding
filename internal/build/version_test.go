package build

import (
	"encoding/json"
	"os"
	"testing"
)

// TestWinresVersionMatches 保证 exe 属性里显示的版本和代码里的真源不飘。
// winres.json 的结构是 RT_VERSION -> "#1" -> "0000" -> {fixed, info}。
func TestWinresVersionMatches(t *testing.T) {
	b, err := os.ReadFile("../../winres/winres.json")
	if err != nil {
		t.Skip("winres.json 不可读:", err)
	}
	var res struct {
		RTVersion map[string]map[string]struct {
			Fixed struct {
				FileVersion    string `json:"file_version"`
				ProductVersion string `json:"product_version"`
			} `json:"fixed"`
			Info map[string]map[string]string `json:"info"`
		} `json:"RT_VERSION"`
	}
	if err := json.Unmarshal(b, &res); err != nil {
		t.Fatalf("解析 winres.json: %v", err)
	}
	v := res.RTVersion["#1"]["0000"]
	want := Version + ".0"
	if v.Fixed.FileVersion != want || v.Fixed.ProductVersion != want {
		t.Fatalf("winres fixed 版本 = %q/%q, want %q(改版本要同时改 winres/winres.json)",
			v.Fixed.FileVersion, v.Fixed.ProductVersion, want)
	}
	s := v.Info["0409"]
	if s["FileVersion"] != want || s["ProductVersion"] != want {
		t.Fatalf("winres string 表 = %q/%q, want %q", s["FileVersion"], s["ProductVersion"], want)
	}
}

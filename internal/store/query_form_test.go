package store

import (
	"path/filepath"
	"testing"
)

// 搜索时未指定形态:物种有默认形态则只返回默认形态;物种只有非默认形态时仍返回,
// 避免雪绒鸟这类全是季节形态的精灵按名称搜索得到空列表。
func TestListPetsSearchFormFallback(t *testing.T) {
	st, err := New(filepath.Join(t.TempDir(), "form.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.db.Close()
	sc := st.For("UID:1")
	ins := func(gid int, species, name, form string) {
		if _, err := sc.db.Exec(
			`INSERT INTO pets(account,gid,conf_id,species,name,form,data) VALUES(?,?,?,?,?,?,'{}')`,
			sc.account, gid, gid, species, name, form,
		); err != nil {
			t.Fatal(err)
		}
	}
	ins(1, "雪绒鸟", "雪绒鸟", "春天的样子")
	ins(2, "雪绒鸟", "雪绒鸟", "秋天的样子")
	ins(3, "多灵", "多灵", "")
	ins(4, "多灵", "多灵", "海神球形态")

	list := func(f Filter) int {
		f.Page, f.PageSize = 1, 20
		pets, total, err := sc.ListPets(f)
		if err != nil {
			t.Fatal(err)
		}
		if int(total) != len(pets) {
			t.Fatalf("total=%d pets=%d", total, len(pets))
		}
		return len(pets)
	}
	if n := list(Filter{Search: "雪绒鸟"}); n != 2 {
		t.Fatalf("雪绒鸟 search = %d, want 2", n)
	}
	if n := list(Filter{Search: "多灵"}); n != 1 {
		t.Fatalf("多灵 search = %d, want default only 1", n)
	}
	if n := list(Filter{Search: "雪绒鸟", Form: "秋天的样子"}); n != 1 {
		t.Fatalf("雪绒鸟 form search = %d, want 1", n)
	}
}

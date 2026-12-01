package merge

import (
	"testing"

	"github.com/duongnhatkhoa04/difflikegit/internal/domain"
)

var billMeta = &domain.TableMeta{
	Name: "Bill", SQL: "CREATE TABLE Bill(id INTEGER PRIMARY KEY, total REAL, note TEXT)",
	Columns: []domain.Column{{Name: "id", PK: 1}, {Name: "total"}, {Name: "note"}},
	Key:     []string{"id"}, KeySource: "pk",
}

func snap(rows ...domain.Row) *domain.Snapshot {
	s := domain.NewSnapshot()
	t := domain.NewTableSnap(billMeta)
	for _, r := range rows {
		t.AddRow(r, r[0].I, true)
	}
	s.Tables["Bill"] = t
	return s
}

func row(id int64, total float64, note string) domain.Row {
	return domain.Row{domain.IntV(id), domain.RealV(total), domain.TextV(note)}
}

func get(t *testing.T, s *domain.Snapshot, id int64) domain.Row {
	t.Helper()
	r, ok, err := s.Tables["Bill"].Row(domain.EncodeKey([]domain.Value{domain.IntV(id)}))
	if err != nil || !ok {
		return nil
	}
	return r
}

func TestAutoMerge(t *testing.T) {
	base := snap(row(1, 10, "{}"), row(2, 20, "{}"), row(3, 30, "{}"))
	ours := snap(row(1, 11, "{}"), row(2, 20, "{}"), row(3, 30, "{}"), row(4, 40, "{}")) // sửa 1, thêm 4
	theirs := snap(row(1, 10, "{}"), row(2, 20, `{"x":1}`))                              // sửa note 2, xoá 3
	res, err := Merge(base, ours, theirs)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Conflicts) != 0 {
		t.Fatalf("không mong đợi conflict: %+v", res.Conflicts[0])
	}
	out, _ := res.Build()
	if get(t, out, 1)[1].F != 11 || get(t, out, 2)[2].S != `{"x":1}` || get(t, out, 3) != nil || get(t, out, 4) == nil {
		t.Fatal("kết quả merge sai")
	}
}

func TestCellMergeAndJSON(t *testing.T) {
	base := snap(row(1, 10, `{"a":0,"b":0}`))
	ours := snap(row(1, 15, `{"a":1,"b":0}`))
	theirs := snap(row(1, 10, `{"a":0,"b":2}`))
	res, _ := Merge(base, ours, theirs)
	if len(res.Conflicts) != 0 || res.Stats.JSONMerged != 1 {
		t.Fatalf("conflicts=%d stats=%+v", len(res.Conflicts), res.Stats)
	}
	out, _ := res.Build()
	if r := get(t, out, 1); r[1].F != 15 || r[2].S != `{"a":1,"b":2}` {
		t.Fatalf("got %v", r)
	}
}

func TestConflictsAndResolutions(t *testing.T) {
	base := snap(row(1, 10, ""), row(2, 20, ""))
	ours := snap(row(1, 11, ""), row(3, 30, "ours"))                // sửa 1, xoá 2, thêm 3
	theirs := snap(row(1, 12, ""), row(2, 21, ""), row(3, 31, "t")) // sửa 1 khác, sửa 2, thêm 3 khác
	res, _ := Merge(base, ours, theirs)
	kinds := map[Kind]*Conflict{}
	for _, c := range res.Conflicts {
		kinds[c.Kind] = c
	}
	if kinds[CellConflict] == nil || kinds[DeleteModify] == nil || kinds[AddAdd] == nil {
		t.Fatalf("thiếu loại conflict: %v", kinds)
	}
	custom := domain.RealV(99)
	must(t, res.Resolve(kinds[CellConflict].ID, Resolution{Choice: Custom, Value: &custom}))
	must(t, res.Resolve(kinds[DeleteModify].ID, Resolution{Choice: Theirs}))
	must(t, res.Resolve(kinds[AddAdd].ID, Resolution{Choice: Both}))
	if res.Unresolved() != 0 {
		t.Fatal("còn conflict")
	}
	out, _ := res.Build()
	if get(t, out, 1)[1].F != 99 || get(t, out, 2)[1].F != 21 || get(t, out, 3)[2].S != "ours" || get(t, out, 4)[2].S != "t" {
		t.Fatal("áp quyết định sai")
	}
	if err := res.Resolve(kinds[DeleteModify].ID, Resolution{Choice: Both}); err == nil {
		t.Fatal("'both' không hợp lệ cho del_mod")
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

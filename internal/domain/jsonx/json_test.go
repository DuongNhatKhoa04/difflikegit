package jsonx

import (
	"reflect"
	"testing"
)

func TestDiff(t *testing.T) {
	tests := []struct {
		name string
		a, b string
		want []Change
	}{
		{"không đổi", `{"a":1}`, `{"a":1}`, nil},
		{"sửa key", `{"a":1,"b":"x"}`, `{"a":2,"b":"x"}`, []Change{{Path: "a", Op: "mod", Old: "1", New: "2"}}},
		{"thêm/xoá key", `{"a":1}`, `{"b":2}`, []Change{{Path: "a", Op: "del", Old: "1"}, {Path: "b", Op: "add", New: "2"}}},
		{"key lồng nhau + key số", `{"card":{"1":"1.03"}}`, `{"card":{"1":"1.03","2":"9.99"}}`, []Change{{Path: `card["2"]`, Op: "add", New: `"9.99"`}}},
		{"mảng thêm phần tử", `[1,2,3]`, `[1,2,4,3]`, []Change{{Path: "[2]", Op: "add", New: "4"}}},
		{"mảng object sửa field", `[{"n":"A","p":1},{"n":"B","p":2}]`, `[{"n":"A","p":1},{"n":"B","p":3}]`, []Change{{Path: "[1].p", Op: "mod", Old: "2", New: "3"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := Diff(tt.a, tt.b)
			if !ok {
				t.Fatal("ok=false")
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestDiffNotJSON(t *testing.T) {
	if _, ok := Diff("abc", `{"a":1}`); ok {
		t.Fatal("chuỗi thường không được coi là JSON")
	}
}

func TestMerge3(t *testing.T) {
	base := `{"note":"","tax":0.0,"employee":{"OWNER":1}}`
	ours := `{"note":"khách quen","tax":1.5,"employee":{"OWNER":1}}`
	theirs := `{"note":"","tax":0.0,"employee":{"OWNER":2},"new":true}`
	got, conf, ok := Merge3(base, ours, theirs)
	if !ok || len(conf) != 0 {
		t.Fatalf("ok=%v conf=%v", ok, conf)
	}
	want := `{"note":"khách quen","tax":1.5,"employee":{"OWNER":2},"new":true}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestMerge3Conflict(t *testing.T) {
	_, conf, ok := Merge3(`{"a":1,"b":1}`, `{"a":2,"b":1}`, `{"a":3,"b":5}`)
	if !ok || !reflect.DeepEqual(conf, []string{"a"}) {
		t.Fatalf("conf=%v", conf)
	}
	got, _ := Merge3Prefer(`{"a":1,"b":1}`, `{"a":2,"b":1}`, `{"a":3,"b":5}`, true)
	if got != `{"a":3,"b":5}` {
		t.Fatalf("prefer theirs: %s", got)
	}
	got, _ = Merge3Prefer(`{"a":1,"b":1}`, `{"a":2,"b":1}`, `{"a":3,"b":5}`, false)
	if got != `{"a":2,"b":5}` {
		t.Fatalf("prefer ours: %s", got)
	}
}

// Dữ liệu từ app Android dùng `\/` và giữ số nguyên văn — merge phải giữ đúng kiểu đó.
func TestMergeKeepsStyle(t *testing.T) {
	base := `{"date":"06\/22\/2026","price":100.0,"x":1}`
	ours := `{"date":"06\/22\/2026","price":100.0,"x":2}`
	theirs := `{"date":"06\/22\/2026","price":100.50,"x":1}`
	got, _, _ := Merge3(base, ours, theirs)
	want := `{"date":"06\/22\/2026","price":100.50,"x":2}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestIsJSON(t *testing.T) {
	for s, want := range map[string]bool{`{}`: true, `[1]`: true, `{"a":`: false, `12`: false, ``: false} {
		if IsJSON(s) != want {
			t.Errorf("IsJSON(%q) != %v", s, want)
		}
	}
}

// Mảng object có trường định danh: đổi thứ tự + sửa field phải hiện là "sửa", không phải xoá rồi thêm.
func TestDiffArrayByIdentity(t *testing.T) {
	a := `[{"name":"Pedicure","price":30.0,"children":[{"name":"Gel","price":10.0}]},{"name":"Wax","price":15.0}]`
	b := `[{"name":"Wax","price":15.0},{"name":"Pedicure","price":35.0,"children":[{"name":"Gel","price":12.0}]}]`
	got, _ := Diff(a, b)
	want := []Change{
		{Path: "[name=Pedicure].price", Op: "mod", Old: "30.0", New: "35.0"},
		{Path: "[name=Pedicure].children[name=Gel].price", Op: "mod", Old: "10.0", New: "12.0"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func TestFieldsFlatten(t *testing.T) {
	got, ok := Fields(`{"a":1,"b":{"c":"x"},"d":[]}`, `{"a":1,"b":{"c":"y"},"e":true}`)
	if !ok {
		t.Fatal("ok=false")
	}
	want := []Change{
		{Path: "a", Op: "same", Old: "1", New: "1"},
		{Path: "b.c", Op: "mod", Old: `"x"`, New: `"y"`},
		{Path: "d", Op: "del", Old: "[]"},
		{Path: "e", Op: "add", New: "true"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	// dòng mới: chỉ có phía sau
	if f, _ := Fields("", `{"x":{"y":2}}`); len(f) != 1 || f[0].Path != "x.y" || f[0].Op != "add" {
		t.Fatalf("one-sided: %+v", f)
	}
}

func TestMergeArrayByIdentity(t *testing.T) {
	base := `[{"name":"A","price":1},{"name":"B","price":2}]`
	ours := `[{"name":"A","price":5},{"name":"B","price":2}]`
	theirs := `[{"name":"A","price":1},{"name":"B","price":9},{"name":"C","price":3}]`
	got, conf, ok := Merge3(base, ours, theirs)
	if !ok || len(conf) != 0 {
		t.Fatalf("conf=%v", conf)
	}
	if want := `[{"name":"A","price":5},{"name":"B","price":9},{"name":"C","price":3}]`; got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	_, conf, _ = Merge3(base, `[{"name":"A","price":5},{"name":"B","price":2}]`, `[{"name":"A","price":7},{"name":"B","price":2}]`)
	if !reflect.DeepEqual(conf, []string{"[name=A].price"}) {
		t.Fatalf("conflict path: %v", conf)
	}
}

func TestPick(t *testing.T) {
	a := `{"x":1,"y":2,"list":[{"name":"A","p":1},{"name":"C","p":3}]}`
	b := `{"x":9,"y":8,"z":7,"list":[{"name":"A","p":5},{"name":"B","p":2},{"name":"C","p":3}]}`
	cases := []struct {
		paths []string
		want  string
	}{
		{nil, a},
		{[]string{"x"}, `{"x":9,"y":2,"list":[{"name":"A","p":1},{"name":"C","p":3}]}`},
		{[]string{"z"}, `{"x":1,"y":2,"list":[{"name":"A","p":1},{"name":"C","p":3}],"z":7}`},
		{[]string{"list[name=B]"}, `{"x":1,"y":2,"list":[{"name":"A","p":1},{"name":"B","p":2},{"name":"C","p":3}]}`},
		{[]string{"list[name=A].p"}, `{"x":1,"y":2,"list":[{"name":"A","p":5},{"name":"C","p":3}]}`},
		{[]string{"$"}, b},
	}
	for _, c := range cases {
		got, ok := Pick(a, b, c.paths)
		if !ok || got != c.want {
			t.Errorf("Pick(%v)\n got  %s\n want %s", c.paths, got, c.want)
		}
	}
	// bỏ phần tử: a có, b không có
	got, _ := Pick(`[{"name":"A"},{"name":"B"}]`, `[{"name":"A"}]`, []string{"[name=B]"})
	if got != `[{"name":"A"}]` {
		t.Errorf("xoá phần tử: %s", got)
	}
}

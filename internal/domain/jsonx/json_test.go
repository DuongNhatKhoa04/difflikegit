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

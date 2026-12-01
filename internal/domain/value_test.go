package domain

import "testing"

func TestRowEncodingRoundTrip(t *testing.T) {
	r := Row{NullV(), IntV(-42), RealV(60), TextV("khách quen"), BlobV([]byte{0, 1, 2})}
	got, err := DecodeRow(EncodeRow(r))
	if err != nil {
		t.Fatal(err)
	}
	for i := range r {
		if !r[i].Equal(got[i]) {
			t.Fatalf("cột %d: %v != %v", i, r[i], got[i])
		}
	}
}

func TestIntAndRealDiffer(t *testing.T) {
	if IntV(60).Equal(RealV(60)) {
		t.Fatal("INTEGER 60 và REAL 60.0 phải khác nhau (giữ đúng kiểu lưu trữ)")
	}
	if IntV(5).MatchKey() != TextV("5").MatchKey() || RealV(5).MatchKey() != "5" {
		t.Fatal("MatchKey phải chuẩn hoá để so khớp liên kết")
	}
}

func TestKeyResolverChain(t *testing.T) {
	cols := []Column{{Name: "Id", PK: 0, NotNull: true}, {Name: "table_id", PK: 1}, {Name: "code", NotNull: true}}
	r := DefaultKeyResolver(nil)
	if k, src := r.Resolve(TableInfo{Name: "Bill", Columns: cols}); src != "pk" || k[0] != "table_id" {
		t.Fatalf("pk: %v %s", k, src)
	}
	noPK := []Column{{Name: "account_id", NotNull: true}, {Name: "image"}}
	if k, src := r.Resolve(TableInfo{Name: "Account_Image", Columns: noPK, UniqueIndexes: [][]string{{"account_id"}}}); src != "unique" || k[0] != "account_id" {
		t.Fatalf("unique: %v %s", k, src)
	}
	if k, src := r.Resolve(TableInfo{Name: "Info", Columns: []Column{{Name: "name"}}}); src != "rowid" || k != nil {
		t.Fatalf("rowid: %v %s", k, src)
	}
	if _, src := r.Resolve(TableInfo{Name: "W", Columns: []Column{{Name: "name"}}, WithoutRowid: true}); src != "content" {
		t.Fatalf("content: %s", src)
	}
	s := NewSettings("x.db", "")
	s.KeyOverrides = map[string][]string{"bill": {"Id"}}
	if k, src := DefaultKeyResolver(s).Resolve(TableInfo{Name: "Bill", Columns: cols}); src != "config" || k[0] != "Id" {
		t.Fatalf("config: %v %s", k, src)
	}
}

func TestContentKeyedMultiset(t *testing.T) {
	ts := NewTableSnap(&TableMeta{Name: "Info", Columns: []Column{{Name: "name"}}})
	ts.AddRow(Row{TextV("a")}, 1, true)
	ts.AddRow(Row{TextV("a")}, 2, true)
	if len(ts.Entries) != 2 {
		t.Fatalf("dòng trùng nội dung phải được giữ cả hai, có %d", len(ts.Entries))
	}
}

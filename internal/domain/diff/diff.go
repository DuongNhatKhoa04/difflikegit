// Package diff so sánh hai snapshot ở mức bảng, dòng, ô và đường dẫn JSON.
package diff

import (
	"sort"
	"strings"

	"github.com/duongnhatkhoa04/difflikegit/internal/domain"
	"github.com/duongnhatkhoa04/difflikegit/internal/domain/jsonx"
)

// Options: bảng/cột bỏ qua khi so sánh.
type Options struct {
	IgnoreTables map[string]bool
	IgnoreCols   map[string]map[string]bool // table(lower) -> col(lower)
}

func (o *Options) tableIgnored(t string) bool {
	return o != nil && o.IgnoreTables[strings.ToLower(t)]
}

func (o *Options) colIgnored(t, c string) bool {
	if o == nil || o.IgnoreCols == nil {
		return false
	}
	return o.IgnoreCols[strings.ToLower(t)][strings.ToLower(c)]
}

// Table là khác biệt của một bảng giữa 2 snapshot.
type Table struct {
	Name          string            `json:"name"`
	Status        string            `json:"status"` // added | removed | modified
	Old           *domain.TableMeta `json:"-"`
	New           *domain.TableMeta `json:"-"`
	SchemaChanged bool              `json:"schema_changed"`
	OldSQL        string            `json:"old_sql,omitempty"`
	NewSQL        string            `json:"new_sql,omitempty"`
	AddedCols     []string          `json:"added_cols,omitempty"`
	RemovedCols   []string          `json:"removed_cols,omitempty"`
	Added         int               `json:"added"`
	Removed       int               `json:"removed"`
	Modified      int               `json:"modified"`
	OldRows       int               `json:"old_rows"`
	NewRows       int               `json:"new_rows"`
	Key           []string          `json:"key"`
	KeySource     string            `json:"key_source"`
	AddKeys       []string          `json:"-"`
	DelKeys       []string          `json:"-"`
	ModKeys       []string          `json:"-"`
}

func (d *Table) Total() int { return d.Added + d.Removed + d.Modified }

// Meta trả về cấu trúc phía mới (hoặc cũ nếu bảng bị xoá).
func (d *Table) Meta() *domain.TableMeta {
	if d.New != nil {
		return d.New
	}
	return d.Old
}

// Object là khác biệt index/trigger/view.
type Object struct {
	Type   string `json:"type"`
	Name   string `json:"name"`
	Status string `json:"status"`
	OldSQL string `json:"old_sql,omitempty"`
	NewSQL string `json:"new_sql,omitempty"`
}

// Result là kết quả diff toàn DB.
type Result struct {
	Tables  []*Table         `json:"tables"`
	Objects []Object         `json:"objects"`
	A, B    *domain.Snapshot `json:"-"`
	Opts    *Options         `json:"-"`
}

func (s *Result) Table(name string) *Table {
	for _, t := range s.Tables {
		if strings.EqualFold(t.Name, name) {
			return t
		}
	}
	return nil
}

func (s *Result) Empty() bool { return len(s.Tables) == 0 && len(s.Objects) == 0 }

func (s *Result) Counts() (add, del, mod int) {
	for _, t := range s.Tables {
		add += t.Added
		del += t.Removed
		mod += t.Modified
	}
	return
}

// Compare so sánh snapshot a (cũ) với b (mới).
func Compare(a, b *domain.Snapshot, opts *Options) (*Result, error) {
	if a == nil {
		a = domain.NewSnapshot()
	}
	if b == nil {
		b = domain.NewSnapshot()
	}
	out := &Result{A: a, B: b, Opts: opts}
	names := map[string]bool{}
	for n := range a.Tables {
		names[n] = true
	}
	for n := range b.Tables {
		names[n] = true
	}
	order := make([]string, 0, len(names))
	for n := range names {
		order = append(order, n)
	}
	sort.Slice(order, func(i, j int) bool {
		oi, oj := tableOrder(a, b, order[i]), tableOrder(a, b, order[j])
		if oi != oj {
			return oi < oj
		}
		return order[i] < order[j]
	})
	for _, n := range order {
		if opts.tableIgnored(n) {
			continue
		}
		td, err := diffTable(n, a.Tables[n], b.Tables[n], opts)
		if err != nil {
			return nil, err
		}
		if td != nil {
			out.Tables = append(out.Tables, td)
		}
	}
	out.Objects = diffObjects(a.Objects, b.Objects)
	return out, nil
}

func tableOrder(a, b *domain.Snapshot, n string) int {
	if t, ok := b.Tables[n]; ok {
		return t.Meta.Order
	}
	if t, ok := a.Tables[n]; ok {
		return t.Meta.Order + 100000
	}
	return 1 << 30
}

func diffObjects(a, b []domain.SchemaObj) []Object {
	am := map[string]domain.SchemaObj{}
	for _, o := range a {
		am[o.Type+"/"+o.Name] = o
	}
	var out []Object
	seen := map[string]bool{}
	for _, o := range b {
		k := o.Type + "/" + o.Name
		seen[k] = true
		if old, ok := am[k]; !ok {
			out = append(out, Object{Type: o.Type, Name: o.Name, Status: "added", NewSQL: o.SQL})
		} else if normSQL(old.SQL) != normSQL(o.SQL) {
			out = append(out, Object{Type: o.Type, Name: o.Name, Status: "modified", OldSQL: old.SQL, NewSQL: o.SQL})
		}
	}
	for _, o := range a {
		if !seen[o.Type+"/"+o.Name] {
			out = append(out, Object{Type: o.Type, Name: o.Name, Status: "removed", OldSQL: o.SQL})
		}
	}
	return out
}

func normSQL(s string) string { return strings.Join(strings.Fields(s), " ") }

func diffTable(name string, ta, tb *domain.TableSnap, opts *Options) (*Table, error) {
	td := &Table{Name: name}
	switch {
	case ta == nil && tb == nil:
		return nil, nil
	case ta == nil:
		td.Status, td.New, td.NewSQL = "added", tb.Meta, tb.Meta.SQL
		td.AddKeys = tb.SortedKeys()
		td.Added, td.NewRows = len(td.AddKeys), len(tb.Entries)
		td.SchemaChanged = true
		td.Key, td.KeySource = tb.Meta.Key, tb.Meta.KeySource
		return td, nil
	case tb == nil:
		td.Status, td.Old, td.OldSQL = "removed", ta.Meta, ta.Meta.SQL
		td.DelKeys = ta.SortedKeys()
		td.Removed, td.OldRows = len(td.DelKeys), len(ta.Entries)
		td.SchemaChanged = true
		td.Key, td.KeySource = ta.Meta.Key, ta.Meta.KeySource
		return td, nil
	}
	td.Status, td.Old, td.New = "modified", ta.Meta, tb.Meta
	td.Key, td.KeySource = tb.Meta.Key, tb.Meta.KeySource
	td.OldRows, td.NewRows = len(ta.Entries), len(tb.Entries)
	if normSQL(ta.Meta.SQL) != normSQL(tb.Meta.SQL) {
		td.SchemaChanged = true
		td.OldSQL, td.NewSQL = ta.Meta.SQL, tb.Meta.SQL
		for _, c := range tb.Meta.Columns {
			if ta.Meta.ColIndex(c.Name) < 0 {
				td.AddedCols = append(td.AddedCols, c.Name)
			}
		}
		for _, c := range ta.Meta.Columns {
			if tb.Meta.ColIndex(c.Name) < 0 {
				td.RemovedCols = append(td.RemovedCols, c.Name)
			}
		}
	}
	// Nếu khoá khác nhau giữa 2 phía thì khoá lại phía cũ theo khoá mới.
	if strings.Join(ta.Meta.Key, "\x00") != strings.Join(tb.Meta.Key, "\x00") {
		var err error
		ta, err = ta.Rekey(tb.Meta)
		if err != nil {
			return nil, err
		}
	}
	fast := ta.Meta.SameShape(tb.Meta) && !hasIgnoredCols(name, tb.Meta, opts)
	for _, k := range tb.SortedKeys() {
		eb := tb.Entries[k]
		ea, ok := ta.Entries[k]
		if !ok {
			td.AddKeys = append(td.AddKeys, k)
			continue
		}
		if ea.Hash == eb.Hash {
			continue
		}
		if !fast {
			ra, _, err := ta.Row(k)
			if err != nil {
				return nil, err
			}
			rb, _, err := tb.Row(k)
			if err != nil {
				return nil, err
			}
			if len(CellChanges(name, ta.Meta, tb.Meta, ra, rb, opts, false)) == 0 {
				continue
			}
		}
		td.ModKeys = append(td.ModKeys, k)
	}
	for _, k := range ta.SortedKeys() {
		if _, ok := tb.Entries[k]; !ok {
			td.DelKeys = append(td.DelKeys, k)
		}
	}
	td.Added, td.Removed, td.Modified = len(td.AddKeys), len(td.DelKeys), len(td.ModKeys)
	if td.Total() == 0 && !td.SchemaChanged {
		return nil, nil
	}
	return td, nil
}

func hasIgnoredCols(table string, m *domain.TableMeta, opts *Options) bool {
	for _, c := range m.Columns {
		if opts.colIgnored(table, c.Name) {
			return true
		}
	}
	return false
}

// Cell là thay đổi của một ô.
type Cell struct {
	Col    string         `json:"col"`
	Old    domain.Value   `json:"-"`
	New    domain.Value   `json:"-"`
	IsJSON bool           `json:"is_json"`
	JSON   []jsonx.Change `json:"json,omitempty"`
}

// CellChanges liệt kê các ô khác nhau (theo tên cột chung của 2 phía).
func CellChanges(table string, ma, mb *domain.TableMeta, ra, rb domain.Row, opts *Options, withJSON bool) []Cell {
	var out []Cell
	for j, c := range mb.Columns {
		i := ma.ColIndex(c.Name)
		if i < 0 || opts.colIgnored(table, c.Name) || i >= len(ra) || j >= len(rb) {
			continue
		}
		if ra[i].Equal(rb[j]) {
			continue
		}
		cc := Cell{Col: c.Name, Old: ra[i], New: rb[j]}
		if withJSON && ra[i].K == domain.Text && rb[j].K == domain.Text {
			if js, ok := jsonx.Diff(ra[i].S, rb[j].S); ok {
				cc.IsJSON, cc.JSON = true, js
			}
		}
		out = append(out, cc)
	}
	return out
}

// Row là chi tiết thay đổi của một dòng.
type Row struct {
	Key   string
	Kind  string     // add | del | mod
	Old   domain.Row // theo cấu trúc cũ
	New   domain.Row // theo cấu trúc mới
	Cells []Cell
}

// RowChanges trả về chi tiết cho danh sách khoá (theo loại).
func RowChanges(sd *Result, td *Table, kind string, keys []string) ([]Row, error) {
	ta, tb := sd.A.Tables[td.Name], sd.B.Tables[td.Name]
	if ta != nil && tb != nil && strings.Join(ta.Meta.Key, "\x00") != strings.Join(tb.Meta.Key, "\x00") {
		var err error
		if ta, err = ta.Rekey(tb.Meta); err != nil {
			return nil, err
		}
	}
	out := make([]Row, 0, len(keys))
	for _, k := range keys {
		rc := Row{Key: k, Kind: kind}
		if kind != "add" && ta != nil {
			r, _, err := ta.Row(k)
			if err != nil {
				return nil, err
			}
			rc.Old = r
		}
		if kind != "del" && tb != nil {
			r, _, err := tb.Row(k)
			if err != nil {
				return nil, err
			}
			rc.New = r
		}
		if kind == "mod" {
			rc.Cells = CellChanges(td.Name, ta.Meta, tb.Meta, rc.Old, rc.New, sd.Opts, true)
		}
		out = append(out, rc)
	}
	return out, nil
}

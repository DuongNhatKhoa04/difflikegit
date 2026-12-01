package usecase

import (
	"encoding/base64"
	"fmt"
	"sort"
	"strings"

	"github.com/duongnhatkhoa04/difflikegit/internal/domain"
	"github.com/duongnhatkhoa04/difflikegit/internal/domain/diff"
	"github.com/duongnhatkhoa04/difflikegit/internal/domain/jsonx"
	"github.com/duongnhatkhoa04/difflikegit/internal/domain/relation"
)

// DiffView là tóm tắt diff giữa 2 revision (output DTO cho tầng giao diện).
type DiffView struct {
	From      string                 `json:"from"`
	To        string                 `json:"to"`
	FromLabel string                 `json:"from_label"`
	ToLabel   string                 `json:"to_label"`
	Tables    []*diff.Table          `json:"tables"`
	Objects   []diff.Object          `json:"objects"`
	Added     int                    `json:"added"`
	Removed   int                    `json:"removed"`
	Modified  int                    `json:"modified"`
	Unchanged int                    `json:"unchanged_tables"`
	Impact    []relation.TableImpact `json:"impact,omitempty"`
}

func newDiffView(d *diff.Result, from, to, fromLabel, toLabel string) *DiffView {
	v := &DiffView{From: from, To: to, FromLabel: fromLabel, ToLabel: toLabel, Tables: d.Tables, Objects: d.Objects}
	if v.Tables == nil {
		v.Tables = []*diff.Table{}
	}
	if v.Objects == nil {
		v.Objects = []diff.Object{}
	}
	v.Added, v.Removed, v.Modified = d.Counts()
	v.Unchanged = len(d.B.Tables) - len(d.Tables)
	if v.Unchanged < 0 {
		v.Unchanged = 0
	}
	return v
}

// CellView là một ô trong lưới diff.
type CellView struct {
	Col     string         `json:"col"`
	Old     *domain.Value  `json:"old,omitempty"`
	New     *domain.Value  `json:"new,omitempty"`
	Changed bool           `json:"changed,omitempty"`
	IsJSON  bool           `json:"is_json,omitempty"`
	JSON    []jsonx.Change `json:"json,omitempty"`
	// Fields: ô JSON trải phẳng thành từng trường (op same/mod/add/del) để so như các cột.
	Fields []jsonx.Change `json:"fields,omitempty"`
}

// jsonFields trải phẳng ô JSON (một trong hai phía có thể không có).
func jsonFields(old, new *domain.Value) []jsonx.Change {
	text := func(v *domain.Value) (string, bool) {
		if v == nil || v.K == domain.Null {
			return "", true
		}
		if v.K != domain.Text || !jsonx.IsJSON(v.S) {
			return "", false
		}
		return v.S, true
	}
	a, okA := text(old)
	b, okB := text(new)
	if !okA || !okB || (a == "" && b == "") {
		return nil
	}
	f, _ := jsonx.Fields(a, b)
	return f
}

// RowView là một dòng trong lưới diff.
type RowView struct {
	ID     string            `json:"id"` // khoá mã hoá base64 (dùng trong URL)
	Key    string            `json:"key"`
	Kind   string            `json:"kind"` // add | del | mod | same
	Cells  []CellView        `json:"cells"`
	Impact []relation.Effect `json:"impact,omitempty"`
	Commit string            `json:"commit,omitempty"` // blame
}

// RowPage là một trang dòng.
type RowPage struct {
	Table       string    `json:"table"`
	Columns     []string  `json:"columns"`
	Key         []string  `json:"key"`
	KeySource   string    `json:"key_source"`
	Total       int       `json:"total"`
	Offset      int       `json:"offset"`
	Rows        []RowView `json:"rows"`
	ChangedCols []string  `json:"changed_cols,omitempty"`
}

// RowQuery là tham số lấy trang dòng.
type RowQuery struct {
	Table  string
	Kind   string // all | add | del | mod
	Offset int
	Limit  int
	Filter string // lọc theo chuỗi con
	Impact bool
	Key    string // chỉ lấy một dòng (id từ EncodeRowID)
	Fields bool   // trải phẳng các ô JSON thành danh sách trường
}

func (q *RowQuery) normalize() {
	if q.Limit <= 0 || q.Limit > 1000 {
		q.Limit = 100
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	if q.Kind == "" {
		q.Kind = "all"
	}
}

// EncodeRowID / DecodeRowID chuyển khoá nội bộ ↔ chuỗi an toàn cho URL.
func EncodeRowID(key string) string { return base64.RawURLEncoding.EncodeToString([]byte(key)) }

func DecodeRowID(id string) (string, error) {
	b, err := base64.RawURLEncoding.DecodeString(id)
	if err != nil {
		return "", fmt.Errorf("id dòng không hợp lệ")
	}
	return string(b), nil
}

func valPtr(v domain.Value) *domain.Value { return &v }

// buildRowPage dựng trang dòng thay đổi của một bảng (Presenter dùng chung).
func buildRowPage(d *diff.Result, q RowQuery, an *relation.Analyzer) (*RowPage, error) {
	q.normalize()
	if q.Key != "" {
		k, err := DecodeRowID(q.Key)
		if err != nil {
			return nil, err
		}
		q.Key = k
	}
	td := d.Table(q.Table)
	if td == nil {
		return &RowPage{Table: q.Table, Rows: []RowView{}}, nil
	}
	meta := td.Meta()
	page := &RowPage{Table: td.Name, Key: meta.KeyCols(), KeySource: meta.KeySource, Offset: q.Offset, Rows: []RowView{}}
	page.Columns = meta.ColNames()
	if td.Old != nil && td.New != nil {
		for _, c := range td.Old.Columns {
			if td.New.ColIndex(c.Name) < 0 {
				page.Columns = append(page.Columns, c.Name)
			}
		}
	}
	type item struct{ kind, key string }
	var items []item
	add := func(kind string, keys []string) {
		if q.Kind != "all" && q.Kind != kind {
			return
		}
		for _, k := range keys {
			if q.Key == "" || k == q.Key {
				items = append(items, item{kind, k})
			}
		}
	}
	add("mod", td.ModKeys)
	add("del", td.DelKeys)
	add("add", td.AddKeys)

	changed := map[string]bool{}
	build := func(it item) (RowView, error) {
		rcs, err := diff.RowChanges(d, td, it.kind, []string{it.key})
		if err != nil {
			return RowView{}, err
		}
		rc := rcs[0]
		rv := RowView{ID: EncodeRowID(rc.Key), Key: domain.KeyLabel(rc.Key, meta.ContentKeyed()), Kind: rc.Kind}
		cellByCol := map[string]diff.Cell{}
		for _, c := range rc.Cells {
			cellByCol[c.Col] = c
			changed[c.Col] = true
		}
		for _, col := range page.Columns {
			cv := CellView{Col: col}
			if rc.Old != nil && td.Old != nil {
				if i := td.Old.ColIndex(col); i >= 0 && i < len(rc.Old) {
					cv.Old = valPtr(rc.Old[i])
				}
			}
			if rc.New != nil && td.New != nil {
				if i := td.New.ColIndex(col); i >= 0 && i < len(rc.New) {
					cv.New = valPtr(rc.New[i])
				}
			}
			if c, ok := cellByCol[col]; ok {
				cv.Changed, cv.IsJSON, cv.JSON = true, c.IsJSON, c.JSON
			}
			if q.Fields {
				cv.Fields = jsonFields(cv.Old, cv.New)
			}
			rv.Cells = append(rv.Cells, cv)
		}
		if an != nil {
			rv.Impact = an.RowImpact(td.Name, rc.Kind, td.Old, td.New, rc.Old, rc.New)
		}
		return rv, nil
	}

	if q.Filter != "" {
		// lọc: cần dựng từng dòng để so chuỗi
		f := strings.ToLower(q.Filter)
		var kept []RowView
		for _, it := range items {
			rv, err := build(it)
			if err != nil {
				return nil, err
			}
			if rowMatches(rv, f) {
				kept = append(kept, rv)
			}
		}
		page.Total = len(kept)
		end := min(q.Offset+q.Limit, len(kept))
		if q.Offset < end {
			page.Rows = kept[q.Offset:end]
		}
	} else {
		page.Total = len(items)
		end := min(q.Offset+q.Limit, len(items))
		for i := q.Offset; i < end; i++ {
			rv, err := build(items[i])
			if err != nil {
				return nil, err
			}
			page.Rows = append(page.Rows, rv)
		}
	}
	if !q.Impact {
		for i := range page.Rows {
			page.Rows[i].Impact = nil
		}
	}
	for c := range changed {
		page.ChangedCols = append(page.ChangedCols, c)
	}
	sort.Strings(page.ChangedCols)
	return page, nil
}

func rowMatches(rv RowView, f string) bool {
	if strings.Contains(strings.ToLower(rv.Key), f) {
		return true
	}
	for _, c := range rv.Cells {
		for _, v := range []*domain.Value{c.Old, c.New} {
			if v != nil && strings.Contains(strings.ToLower(v.Display()), f) {
				return true
			}
		}
	}
	return false
}

// buildDataPage dựng trang dữ liệu (không diff) của một bảng trong snapshot.
func buildDataPage(s *domain.Snapshot, q RowQuery) (*RowPage, error) {
	q.normalize()
	if q.Key != "" {
		k, err := DecodeRowID(q.Key)
		if err != nil {
			return nil, err
		}
		q.Key = k
	}
	t := s.Table(q.Table)
	if t == nil {
		return nil, fmt.Errorf("bảng %q: %w", q.Table, domain.ErrNotFound)
	}
	page := &RowPage{Table: t.Meta.Name, Columns: t.Meta.ColNames(), Key: t.Meta.KeyCols(), KeySource: t.Meta.KeySource, Offset: q.Offset, Rows: []RowView{}}
	keys := t.SortedKeys()
	f := strings.ToLower(q.Filter)
	var matched []string
	var rowsCache = map[string]domain.Row{}
	for _, k := range keys {
		if q.Key != "" && k != q.Key {
			continue
		}
		if f == "" {
			matched = append(matched, k)
			continue
		}
		r, _, err := t.Row(k)
		if err != nil {
			return nil, err
		}
		for _, v := range r {
			if strings.Contains(strings.ToLower(v.Display()), f) {
				matched = append(matched, k)
				rowsCache[k] = r
				break
			}
		}
	}
	page.Total = len(matched)
	end := min(q.Offset+q.Limit, len(matched))
	for i := q.Offset; i < end; i++ {
		k := matched[i]
		r, ok := rowsCache[k]
		if !ok {
			var err error
			if r, _, err = t.Row(k); err != nil {
				return nil, err
			}
		}
		rv := RowView{ID: EncodeRowID(k), Key: domain.KeyLabel(k, t.Meta.ContentKeyed()), Kind: "same"}
		for j, c := range t.Meta.Columns {
			cv := CellView{Col: c.Name, New: valPtr(r[j])}
			if q.Fields {
				cv.Fields = jsonFields(nil, cv.New)
			}
			rv.Cells = append(rv.Cells, cv)
		}
		page.Rows = append(page.Rows, rv)
	}
	return page, nil
}

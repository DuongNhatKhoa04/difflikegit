package relation

import (
	"fmt"
	"sort"
	"strings"

	"github.com/duongnhatkhoa04/difflikegit/internal/domain"
	"github.com/duongnhatkhoa04/difflikegit/internal/domain/diff"
)

// Severity mức độ của một ảnh hưởng.
type Severity string

const (
	Info Severity = "info"
	Warn Severity = "warn"
)

// Effect là một ảnh hưởng cụ thể của một thay đổi lên bảng khác.
type Effect struct {
	Table    string   `json:"table"`
	Relation string   `json:"relation"`
	Count    int      `json:"count"`
	Severity Severity `json:"severity"`
	Message  string   `json:"message"`
	Sample   []string `json:"sample,omitempty"` // khoá mẫu của các dòng liên quan
}

// Analyzer đánh giá ảnh hưởng của thay đổi từ snapshot `old` sang `new`.
type Analyzer struct {
	old, new *domain.Snapshot
	rels     []Relation
	index    map[string]map[string][]string // side|table|cols -> tuple -> keys
}

// NewAnalyzer tạo analyzer; old có thể nil. Các quan hệ bị tắt được bỏ qua.
func NewAnalyzer(old, new *domain.Snapshot, rels []Relation) *Analyzer {
	if old == nil {
		old = domain.NewSnapshot()
	}
	var active []Relation
	for _, r := range rels {
		if !r.Disabled {
			active = append(active, r)
		}
	}
	return &Analyzer{old: old, new: new, rels: active, index: map[string]map[string][]string{}}
}

// Relations trả về các quan hệ đang dùng.
func (a *Analyzer) Relations() []Relation { return a.rels }

// lookup trả về khoá các dòng trong `table` (phía old/new) có `cols` = tuple (có cache).
func (a *Analyzer) lookup(s *domain.Snapshot, table string, cols []string, tuple string) []string {
	side := "n"
	if s == a.old {
		side = "o"
	}
	id := side + "|" + strings.ToLower(table+"|"+strings.Join(cols, ","))
	idx, ok := a.index[id]
	if !ok {
		idx = map[string][]string{}
		if t := s.Table(table); t != nil {
			if ci := colIndexes(t.Meta, cols); ci != nil {
				for k, e := range t.Entries {
					if r, err := t.RowByHash(e.Hash); err == nil {
						if tk := tupleKey(r, ci); tk != "" {
							idx[tk] = append(idx[tk], k)
						}
					}
				}
			}
		}
		a.index[id] = idx
	}
	return idx[tuple]
}

func sample(t *domain.TableSnap, keys []string) []string {
	keys = append([]string{}, keys...)
	sort.Strings(keys)
	out := []string{}
	for i, k := range keys {
		if i == 5 {
			break
		}
		out = append(out, domain.KeyLabel(k, t == nil || t.Meta.ContentKeyed()))
	}
	return out
}

func tupleOf(m *domain.TableMeta, r domain.Row, cols []string) string {
	if m == nil || r == nil {
		return ""
	}
	ci := colIndexes(m, cols)
	if ci == nil {
		return ""
	}
	return tupleKey(r, ci)
}

func showTuple(t string) string { return strings.ReplaceAll(t, "\x1f", ", ") }

// RowImpact phân tích ảnh hưởng khi một dòng của `table` thay đổi (kind: add | del | mod).
func (a *Analyzer) RowImpact(table, kind string, oldMeta, newMeta *domain.TableMeta, old, new domain.Row) []Effect {
	var out []Effect
	for _, r := range a.rels {
		if strings.EqualFold(r.To, table) { // dòng này là CHA
			out = append(out, a.asParent(r, kind, tupleOf(oldMeta, old, r.ToCols), tupleOf(newMeta, new, r.ToCols))...)
		}
		if strings.EqualFold(r.From, table) { // dòng này là CON
			ot, nt := tupleOf(oldMeta, old, r.FromCols), tupleOf(newMeta, new, r.FromCols)
			if len(r.FromCols) > 0 {
				if oldMeta != nil && old != nil && isNullRef(firstOf(oldMeta, old, r.FromCols[0])) {
					ot = ""
				}
				if newMeta != nil && new != nil && isNullRef(firstOf(newMeta, new, r.FromCols[0])) {
					nt = ""
				}
			}
			out = append(out, a.asChild(r, kind, ot, nt)...)
		}
	}
	return out
}

func firstOf(m *domain.TableMeta, r domain.Row, col string) string {
	i := m.ColIndex(col)
	if i < 0 || i >= len(r) {
		return ""
	}
	return r[i].MatchKey()
}

func (a *Analyzer) asParent(r Relation, kind, oldT, newT string) []Effect {
	childNew, childOld := a.new.Table(r.From), a.old.Table(r.From)
	var out []Effect
	switch kind {
	case "del":
		if oldT == "" {
			return nil
		}
		if keys := a.lookup(a.new, r.From, r.FromCols, oldT); len(keys) > 0 {
			e := Effect{Table: r.From, Relation: r.Describe(), Count: len(keys), Severity: Warn, Sample: sample(childNew, keys),
				Message: fmt.Sprintf("%d dòng %s vẫn trỏ tới dòng đã xoá (mồ côi)", len(keys), r.From)}
			if r.Cascade == "delete" {
				e.Message = fmt.Sprintf("Trigger %s: nếu xoá trong app sẽ xoá luôn %d dòng %s", r.Trigger, len(keys), r.From)
			}
			out = append(out, e)
		}
		if gone := a.missingIn(a.new, r.From, a.lookup(a.old, r.From, r.FromCols, oldT)); len(gone) > 0 {
			msg := fmt.Sprintf("%d dòng %s liên kết cũng bị xoá theo", len(gone), r.From)
			if r.Cascade == "delete" {
				msg = fmt.Sprintf("Trigger %s đã xoá kèm %d dòng %s", r.Trigger, len(gone), r.From)
			}
			out = append(out, Effect{Table: r.From, Relation: r.Describe(), Count: len(gone), Severity: Info, Sample: sample(childOld, gone), Message: msg})
		}
	case "mod":
		if oldT != "" && newT != "" && oldT != newT {
			if keys := a.lookup(a.new, r.From, r.FromCols, oldT); len(keys) > 0 {
				out = append(out, Effect{Table: r.From, Relation: r.Describe(), Count: len(keys), Severity: Warn, Sample: sample(childNew, keys),
					Message: fmt.Sprintf("Đổi giá trị liên kết (%s): %d dòng %s mất liên kết", strings.Join(r.ToCols, ", "), len(keys), r.From)})
			}
		}
		if newT != "" {
			if keys := a.lookup(a.new, r.From, r.FromCols, newT); len(keys) > 0 {
				out = append(out, Effect{Table: r.From, Relation: r.Describe(), Count: len(keys), Severity: Info, Sample: sample(childNew, keys),
					Message: fmt.Sprintf("%d dòng %s liên quan tới dòng này", len(keys), r.From)})
			}
		}
	case "add":
		if newT != "" {
			if keys := a.lookup(a.new, r.From, r.FromCols, newT); len(keys) > 0 {
				out = append(out, Effect{Table: r.From, Relation: r.Describe(), Count: len(keys), Severity: Info, Sample: sample(childNew, keys),
					Message: fmt.Sprintf("%d dòng %s tham chiếu tới dòng mới này", len(keys), r.From)})
			}
		}
	}
	return out
}

func (a *Analyzer) asChild(r Relation, kind, oldT, newT string) []Effect {
	if kind == "del" {
		if oldT == "" {
			return nil
		}
		parentOld := a.old.Table(r.To)
		pk := a.lookup(a.old, r.To, r.ToCols, oldT)
		if len(pk) == 0 {
			return nil
		}
		if gone := a.missingIn(a.new, r.To, pk); len(gone) > 0 {
			return []Effect{{Table: r.To, Relation: r.Describe(), Count: len(gone), Severity: Info, Sample: sample(parentOld, gone),
				Message: fmt.Sprintf("Bị xoá cùng %s %s", r.To, strings.Join(sample(parentOld, gone), "; "))}}
		}
		return []Effect{{Table: r.To, Relation: r.Describe(), Count: len(pk), Severity: Info, Sample: sample(parentOld, pk),
			Message: fmt.Sprintf("Thuộc về %s %s (vẫn còn)", r.To, strings.Join(sample(parentOld, pk), "; "))}}
	}
	if newT == "" || (kind == "mod" && oldT == newT) {
		return nil
	}
	parent := a.new.Table(r.To)
	keys := a.lookup(a.new, r.To, r.ToCols, newT)
	if len(keys) == 0 {
		return []Effect{{Table: r.To, Relation: r.Describe(), Severity: Warn,
			Message: fmt.Sprintf("Trỏ tới %s (%s = %s) nhưng dòng đó không tồn tại", r.To, strings.Join(r.ToCols, ", "), showTuple(newT))}}
	}
	return []Effect{{Table: r.To, Relation: r.Describe(), Count: len(keys), Severity: Info, Sample: sample(parent, keys),
		Message: fmt.Sprintf("Thuộc về %s %s", r.To, strings.Join(sample(parent, keys), "; "))}}
}

// missingIn trả về các khoá không còn trong bảng của snapshot s.
func (a *Analyzer) missingIn(s *domain.Snapshot, table string, keys []string) []string {
	t := s.Table(table)
	var out []string
	for _, k := range keys {
		if t == nil {
			out = append(out, k)
			continue
		}
		if _, ok := t.Entries[k]; !ok {
			out = append(out, k)
		}
	}
	return out
}

// TableImpact tổng hợp ảnh hưởng ở mức bảng cho cả một diff.
type TableImpact struct {
	Table    string   `json:"table"`
	Via      []string `json:"via"`      // các bảng thay đổi gây ảnh hưởng
	Rows     int      `json:"rows"`     // số dòng liên quan
	Warnings int      `json:"warnings"` // số cảnh báo (mồ côi, cascade...)
	Changed  bool     `json:"changed"`  // bảng này cũng thay đổi trong diff
	Messages []string `json:"messages,omitempty"`
}

// DiffImpact tính ảnh hưởng của toàn bộ diff (giới hạn `limit` dòng mỗi loại/bảng để nhanh).
func (a *Analyzer) DiffImpact(d *diff.Result, limit int) ([]TableImpact, error) {
	agg := map[string]*TableImpact{}
	changed := map[string]bool{}
	for _, td := range d.Tables {
		changed[strings.ToLower(td.Name)] = true
	}
	for _, td := range d.Tables {
		for _, part := range []struct {
			kind string
			keys []string
		}{{"del", td.DelKeys}, {"mod", td.ModKeys}, {"add", td.AddKeys}} {
			keys := part.keys
			if limit > 0 && len(keys) > limit {
				keys = keys[:limit]
			}
			rcs, err := diff.RowChanges(d, td, part.kind, keys)
			if err != nil {
				return nil, err
			}
			for _, rc := range rcs {
				for _, e := range a.RowImpact(td.Name, rc.Kind, td.Old, td.New, rc.Old, rc.New) {
					ti := agg[e.Table]
					if ti == nil {
						ti = &TableImpact{Table: e.Table, Changed: changed[strings.ToLower(e.Table)]}
						agg[e.Table] = ti
					}
					if !contains(ti.Via, td.Name) {
						ti.Via = append(ti.Via, td.Name)
					}
					ti.Rows += e.Count
					if e.Severity == Warn {
						ti.Warnings++
					}
					if len(ti.Messages) < 5 && !contains(ti.Messages, e.Message) {
						ti.Messages = append(ti.Messages, td.Name+": "+e.Message)
					}
				}
			}
		}
	}
	out := make([]TableImpact, 0, len(agg))
	for _, v := range agg {
		out = append(out, *v)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Warnings != out[j].Warnings {
			return out[i].Warnings > out[j].Warnings
		}
		return out[i].Table < out[j].Table
	})
	return out, nil
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

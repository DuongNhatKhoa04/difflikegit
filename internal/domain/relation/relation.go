// Package relation suy luận quan hệ giữa các bảng (kể cả khi DB không khai báo
// FOREIGN KEY) và phân tích ảnh hưởng của một thay đổi lên các bảng liên quan.
package relation

import (
	"sort"
	"strings"

	"github.com/duongnhatkhoa04/difflikegit/internal/domain"
)

// Source cho biết quan hệ được phát hiện bằng cách nào.
type Source string

const (
	FromForeignKey Source = "fk"      // FOREIGN KEY khai báo trong schema
	FromName       Source = "auto"    // tên cột + dữ liệu khớp
	FromTrigger    Source = "trigger" // suy ra từ trigger
	FromConfig     Source = "config"  // người dùng khai báo
)

// Relation: From.FromCols tham chiếu tới To.ToCols (con → cha).
type Relation struct {
	From       string   `json:"from"`
	FromCols   []string `json:"from_cols"`
	To         string   `json:"to"`
	ToCols     []string `json:"to_cols"`
	Sources    []Source `json:"sources"`
	Confidence float64  `json:"confidence"`
	Trigger    string   `json:"trigger,omitempty"` // tên trigger (nếu có)
	Cascade    string   `json:"cascade,omitempty"` // delete | update: trigger tự sửa bảng con
	Disabled   bool     `json:"disabled,omitempty"`

	score float64 // dùng nội bộ khi chọn ứng viên tốt nhất
}

// ID là khoá ổn định của quan hệ.
func (r Relation) ID() string {
	return domain.RelationRule{From: r.From, FromCols: r.FromCols, To: r.To, ToCols: r.ToCols}.ID()
}

// Describe mô tả quan hệ cho người đọc.
func (r Relation) Describe() string {
	return r.From + "(" + strings.Join(r.FromCols, ", ") + ") → " + r.To + "(" + strings.Join(r.ToCols, ", ") + ")"
}

// Inferrer là một chiến lược phát hiện quan hệ (Strategy pattern).
type Inferrer interface {
	Infer(s *domain.Snapshot) []Relation
}

// Detect chạy tất cả chiến lược, gộp các quan hệ trùng nhau và áp cấu hình người dùng.
func Detect(s *domain.Snapshot, settings *domain.Settings, inferrers ...Inferrer) []Relation {
	byID := map[string]*Relation{}
	var order []string
	add := func(r Relation) {
		id := r.ID()
		if cur, ok := byID[id]; ok {
			cur.Sources = appendUnique(cur.Sources, r.Sources...)
			if r.Confidence > cur.Confidence {
				cur.Confidence = r.Confidence
			}
			if r.Trigger != "" {
				cur.Trigger, cur.Cascade = r.Trigger, r.Cascade
			}
			return
		}
		rr := r
		byID[id] = &rr
		order = append(order, id)
	}
	for _, inf := range inferrers {
		for _, r := range inf.Infer(s) {
			add(r)
		}
	}
	if settings != nil {
		for _, rule := range settings.Relations {
			if rule.Disabled {
				if cur, ok := byID[rule.ID()]; ok {
					cur.Disabled = true
				}
				continue
			}
			add(Relation{From: rule.From, FromCols: rule.FromCols, To: rule.To, ToCols: rule.ToCols,
				Sources: []Source{FromConfig}, Confidence: 1})
		}
	}
	out := make([]Relation, 0, len(order))
	for _, id := range order {
		out = append(out, *byID[id])
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].To != out[j].To {
			return out[i].To < out[j].To
		}
		return out[i].From < out[j].From
	})
	return out
}

// DefaultInferrers trả về các chiến lược mặc định.
func DefaultInferrers() []Inferrer {
	return []Inferrer{ForeignKeyInferrer{}, TriggerInferrer{}, NameInferrer{MinMatch: 0.6}}
}

func appendUnique(a []Source, b ...Source) []Source {
	for _, x := range b {
		found := false
		for _, y := range a {
			if x == y {
				found = true
				break
			}
		}
		if !found {
			a = append(a, x)
		}
	}
	return a
}

// tupleKey ghép các giá trị đã chuẩn hoá thành khoá so khớp; rỗng nếu thiếu giá trị.
func tupleKey(r domain.Row, idx []int) string {
	parts := make([]string, len(idx))
	for i, j := range idx {
		if j < 0 || j >= len(r) {
			return ""
		}
		k := r[j].MatchKey()
		if k == "" {
			return ""
		}
		parts[i] = k
	}
	return strings.Join(parts, "\x1f")
}

func colIndexes(m *domain.TableMeta, cols []string) []int {
	idx := make([]int, len(cols))
	for i, c := range cols {
		idx[i] = m.ColIndex(c)
		if idx[i] < 0 {
			return nil
		}
	}
	return idx
}

// rows duyệt mọi dòng của bảng.
func rows(t *domain.TableSnap, fn func(domain.Row)) {
	for _, e := range t.Entries {
		if r, err := t.RowByHash(e.Hash); err == nil {
			fn(r)
		}
	}
}

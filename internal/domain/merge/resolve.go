package merge

import (
	"fmt"

	"github.com/duongnhatkhoa04/difflikegit/internal/domain"
	"github.com/duongnhatkhoa04/difflikegit/internal/domain/jsonx"
)

// rowSink là nơi resolver ghi dòng kết quả.
type rowSink struct {
	out     *domain.TableSnap
	key     string
	o, t, b *domain.TableSnap
	put     func(domain.Row, *domain.TableSnap)
}

// resolver áp dụng một lựa chọn cho conflict (Strategy pattern).
type resolver interface {
	Validate(c *Conflict, res Resolution) error
	CellValue(c *Conflict, res Resolution) domain.Value
	ApplyRow(c *Conflict, res Resolution, s rowSink) error
}

func resolverFor(kind Kind, ch Choice) resolver {
	switch ch {
	case Theirs:
		return sideResolver{side: Theirs}
	case Base:
		return sideResolver{side: Base}
	case Custom:
		return customResolver{}
	case Both:
		return bothResolver{}
	case JSONOurs:
		return jsonResolver{preferTheirs: false}
	case JSONTheirs:
		return jsonResolver{preferTheirs: true}
	}
	return sideResolver{side: Ours}
}

// allowed liệt kê lựa chọn hợp lệ theo loại conflict.
var allowed = map[Kind][]Choice{
	CellConflict:   {Ours, Theirs, Base, Custom},
	DeleteModify:   {Ours, Theirs, Base},
	AddAdd:         {Ours, Theirs, Both},
	SchemaConflict: {Ours, Theirs},
	TableDelete:    {Ours, Theirs},
}

// Allowed trả về các lựa chọn hợp lệ cho conflict.
func (c *Conflict) Allowed() []Choice {
	out := append([]Choice{}, allowed[c.Kind]...)
	if c.Kind == AddAdd && !singleIntKey(c.Meta, c.Key) {
		out = out[:2]
	}
	if c.Kind == CellConflict && len(c.JSONPaths) > 0 {
		out = append([]Choice{JSONOurs, JSONTheirs}, out...)
	}
	return out
}

func validateChoice(c *Conflict, ch Choice) error {
	for _, a := range c.Allowed() {
		if a == ch {
			return nil
		}
	}
	return fmt.Errorf("lựa chọn %q không áp dụng được cho conflict loại %s", ch, c.Kind)
}

// sideResolver chọn nguyên giá trị của một phía (ours/theirs/base).
type sideResolver struct{ side Choice }

func (r sideResolver) Validate(c *Conflict, res Resolution) error {
	return validateChoice(c, res.Choice)
}

func (r sideResolver) CellValue(c *Conflict, _ Resolution) domain.Value {
	switch r.side {
	case Theirs:
		return c.Theirs
	case Base:
		return c.Base
	}
	return c.Ours
}

func (r sideResolver) ApplyRow(c *Conflict, _ Resolution, s rowSink) error {
	row, from := c.OursRow, s.o
	switch r.side {
	case Theirs:
		row, from = c.TheirsRow, s.t
	case Base:
		row, from = c.BaseRow, s.b
	}
	if row != nil { // nil = phía đó đã xoá dòng
		s.put(row, from)
	}
	return nil
}

// customResolver dùng giá trị người dùng nhập.
type customResolver struct{}

func (customResolver) Validate(c *Conflict, res Resolution) error {
	if err := validateChoice(c, res.Choice); err != nil {
		return err
	}
	if res.Value == nil {
		return fmt.Errorf("cần nhập giá trị tuỳ chỉnh")
	}
	return nil
}

func (customResolver) CellValue(c *Conflict, res Resolution) domain.Value {
	if res.Value == nil {
		return c.Ours
	}
	return *res.Value
}

func (customResolver) ApplyRow(c *Conflict, res Resolution, s rowSink) error {
	return sideResolver{side: Ours}.ApplyRow(c, res, s)
}

// bothResolver giữ cả hai dòng add_add: dòng theirs được cấp khoá mới = max+1.
type bothResolver struct{}

func (bothResolver) Validate(c *Conflict, res Resolution) error { return validateChoice(c, res.Choice) }

func (bothResolver) CellValue(c *Conflict, _ Resolution) domain.Value { return c.Ours }

func (bothResolver) ApplyRow(c *Conflict, _ Resolution, s rowSink) error {
	s.put(c.OursRow, s.o)
	next := maxIntKey(s.out, s.o, s.t) + 1
	row := append(domain.Row{}, c.TheirsRow...)
	row[s.out.Meta.ColIndex(s.out.Meta.Key[0])] = domain.IntV(next)
	h := domain.HashBytes(domain.EncodeRow(row))
	s.out.Rows[h] = row
	s.out.Entries[domain.EncodeKey([]domain.Value{domain.IntV(next)})] = domain.Entry{Hash: h}
	return nil
}

// NewKeyFor dự đoán khoá mới sẽ cấp cho dòng theirs khi chọn "both" (để hiển thị).
func (r *Result) NewKeyFor(c *Conflict) int64 {
	return maxIntKey(r.ours.Tables[c.Table], r.theirs.Tables[c.Table]) + 1
}

func singleIntKey(m *domain.TableMeta, key string) bool {
	if m == nil || len(m.Key) != 1 {
		return false
	}
	vals := domain.DecodeKey(key)
	return len(vals) == 1 && vals[0].K == domain.Int
}

func maxIntKey(ts ...*domain.TableSnap) int64 {
	var max int64
	for _, t := range ts {
		if t == nil {
			continue
		}
		for k := range t.Entries {
			if v := domain.DecodeKey(k); len(v) == 1 && v[0].K == domain.Int && v[0].I > max {
				max = v[0].I
			}
		}
	}
	return max
}

// jsonResolver gộp ô JSON theo key; tại key xung đột lấy một phía.
type jsonResolver struct{ preferTheirs bool }

func (jsonResolver) Validate(c *Conflict, res Resolution) error { return validateChoice(c, res.Choice) }

func (r jsonResolver) CellValue(c *Conflict, _ Resolution) domain.Value {
	if v, ok := jsonx.Merge3Prefer(c.Base.S, c.Ours.S, c.Theirs.S, r.preferTheirs); ok {
		return domain.TextV(v)
	}
	return c.Ours
}

func (jsonResolver) ApplyRow(c *Conflict, res Resolution, s rowSink) error {
	return sideResolver{side: Ours}.ApplyRow(c, res, s)
}

// Preview trả về giá trị ô sẽ nhận nếu chọn `choice` (để hiển thị trước).
func (c *Conflict) Preview(choice Choice) (domain.Value, bool) {
	if c.Kind != CellConflict {
		return domain.Value{}, false
	}
	return resolverFor(c.Kind, choice).CellValue(c, Resolution{Choice: choice}), true
}

package domain

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Column mô tả một cột.
type Column struct {
	Name    string  `json:"name"`
	Type    string  `json:"type"`
	NotNull bool    `json:"notnull,omitempty"`
	Default *string `json:"default,omitempty"`
	PK      int     `json:"pk,omitempty"`
}

// TableMeta là cấu trúc của một bảng tại một thời điểm.
type TableMeta struct {
	Name         string       `json:"name"`
	SQL          string       `json:"sql"`
	Columns      []Column     `json:"columns"`
	Key          []string     `json:"key,omitempty"` // rỗng => theo rowid (RowidKey) hoặc theo nội dung
	RowidKey     bool         `json:"rowid_key,omitempty"`
	KeySource    string       `json:"key_source"` // pk | unique | content | config
	WithoutRowid bool         `json:"without_rowid,omitempty"`
	ForeignKeys  []ForeignKey `json:"fks,omitempty"`
	Order        int          `json:"order"`
}

// ForeignKey là FOREIGN KEY khai báo trong schema.
type ForeignKey struct {
	FromCols []string `json:"from"`
	Table    string   `json:"table"`
	ToCols   []string `json:"to"`
}

// ContentKeyed: bảng không khoá và không có rowid → nhận diện dòng theo nội dung.
func (t *TableMeta) ContentKeyed() bool { return len(t.Key) == 0 && !t.RowidKey }

// KeySig mô tả cách nhận diện dòng (để biết 2 phiên bản có cùng kiểu khoá không).
func (t *TableMeta) KeySig() string {
	switch {
	case t.RowidKey:
		return "\x01rowid"
	case len(t.Key) == 0:
		return "\x01content"
	}
	return strings.Join(t.Key, "\x00")
}

// KeyCols trả về tên khoá để hiển thị.
func (t *TableMeta) KeyCols() []string {
	if t.RowidKey {
		return []string{"rowid"}
	}
	return t.Key
}

func (t *TableMeta) ColIndex(name string) int {
	for i, c := range t.Columns {
		if strings.EqualFold(c.Name, name) {
			return i
		}
	}
	return -1
}

func (t *TableMeta) ColNames() []string {
	out := make([]string, len(t.Columns))
	for i, c := range t.Columns {
		out[i] = c.Name
	}
	return out
}

// SameShape: cùng danh sách cột (tên + thứ tự) → hash dòng so sánh được trực tiếp.
func (t *TableMeta) SameShape(o *TableMeta) bool {
	if len(t.Columns) != len(o.Columns) {
		return false
	}
	for i := range t.Columns {
		if t.Columns[i].Name != o.Columns[i].Name {
			return false
		}
	}
	return t.KeySig() == o.KeySig()
}

// SchemaObj là index / trigger / view.
type SchemaObj struct {
	Type  string `json:"type"`
	Name  string `json:"name"`
	Table string `json:"table"`
	SQL   string `json:"sql"`
}

// Entry là một dòng trong cây bảng: hash nội dung + rowid gốc (để giữ thứ tự).
type Entry struct {
	Hash  Hash
	Rowid int64
	HasID bool
}

// RowLoader nạp dòng theo hash (từ kho object).
type RowLoader func(h Hash) (Row, error)

// TableSnap là một bảng trong snapshot.
type TableSnap struct {
	Meta    *TableMeta
	Entries map[string]Entry
	Rows    map[Hash]Row // dòng đã có sẵn trong bộ nhớ (có thể thiếu)
	Loader  RowLoader
}

func NewTableSnap(m *TableMeta) *TableSnap {
	return &TableSnap{Meta: m, Entries: map[string]Entry{}, Rows: map[Hash]Row{}}
}

func (t *TableSnap) RowByHash(h Hash) (Row, error) {
	if r, ok := t.Rows[h]; ok {
		return r, nil
	}
	if t.Loader == nil {
		return nil, fmt.Errorf("không tìm thấy dòng %s trong bảng %s", h.Hex()[:8], t.Meta.Name)
	}
	r, err := t.Loader(h)
	if err != nil {
		return nil, err
	}
	t.Rows[h] = r
	return r, nil
}

func (t *TableSnap) Row(key string) (Row, bool, error) {
	e, ok := t.Entries[key]
	if !ok {
		return nil, false, nil
	}
	r, err := t.RowByHash(e.Hash)
	return r, true, err
}

// SortedKeys trả về khoá sắp theo rowid (giữ thứ tự gốc), rồi theo khoá.
func (t *TableSnap) SortedKeys() []string {
	keys := make([]string, 0, len(t.Entries))
	for k := range t.Entries {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := t.Entries[keys[i]], t.Entries[keys[j]]
		if a.HasID && b.HasID && a.Rowid != b.Rowid {
			return a.Rowid < b.Rowid
		}
		if a.HasID != b.HasID {
			return a.HasID
		}
		return keys[i] < keys[j]
	})
	return keys
}

// AddRow thêm dòng (dùng khi đọc file DB / dựng kết quả merge).
func (t *TableSnap) AddRow(r Row, rowid int64, hasID bool) {
	h := HashBytes(EncodeRow(r))
	t.Rows[h] = r
	key := t.KeyOf(r, h, rowid, hasID)
	t.Entries[key] = Entry{Hash: h, Rowid: rowid, HasID: hasID}
}

// KeyOf tính khoá của dòng: theo cột khoá, theo rowid, hoặc (bảng không khoá,
// không rowid) theo nội dung: hash + "#n" (đa tập).
func (t *TableSnap) KeyOf(r Row, h Hash, rowid int64, hasID bool) string {
	if t.Meta.RowidKey && hasID {
		return RowidKey(rowid)
	}
	if len(t.Meta.Key) == 0 {
		base := h.Hex()
		for n := 0; ; n++ {
			k := base + "#" + strconv.Itoa(n)
			if _, exists := t.Entries[k]; !exists {
				return k
			}
		}
	}
	return KeyFromRow(t.Meta, r)
}

func KeyFromRow(m *TableMeta, r Row) string {
	vals := make([]Value, len(m.Key))
	for i, kc := range m.Key {
		idx := m.ColIndex(kc)
		if idx >= 0 && idx < len(r) {
			vals[i] = r[idx]
		}
	}
	return EncodeKey(vals)
}

// Snapshot là toàn bộ DB tại một thời điểm.
type Snapshot struct {
	Tables      map[string]*TableSnap
	Objects     []SchemaObj
	UserVersion int64
	Seq         map[string]int64 // sqlite_sequence
}

func NewSnapshot() *Snapshot {
	return &Snapshot{Tables: map[string]*TableSnap{}, Seq: map[string]int64{}}
}

func (s *Snapshot) TableNames() []string {
	names := make([]string, 0, len(s.Tables))
	for n := range s.Tables {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		a, b := s.Tables[names[i]].Meta.Order, s.Tables[names[j]].Meta.Order
		if a != b {
			return a < b
		}
		return names[i] < names[j]
	})
	return names
}

func (s *Snapshot) Table(name string) *TableSnap {
	if t, ok := s.Tables[name]; ok {
		return t
	}
	for n, t := range s.Tables {
		if strings.EqualFold(n, name) {
			return t
		}
	}
	return nil
}

func (s *Snapshot) RowCount() int {
	n := 0
	for _, t := range s.Tables {
		n += len(t.Entries)
	}
	return n
}

// Project chuyển một dòng từ cấu trúc `from` sang cấu trúc `to` theo tên cột.
func Project(r Row, from, to *TableMeta) Row {
	if from == to || from.SameShape(to) {
		return r
	}
	out := make(Row, len(to.Columns))
	for i, c := range to.Columns {
		j := from.ColIndex(c.Name)
		if j >= 0 && j < len(r) {
			out[i] = r[j]
		} else {
			out[i] = defaultValue(c)
		}
	}
	return out
}

func defaultValue(c Column) Value {
	if c.Default == nil {
		return NullV()
	}
	d := strings.TrimSpace(*c.Default)
	if strings.EqualFold(d, "null") {
		return NullV()
	}
	if len(d) >= 2 && (d[0] == '\'' || d[0] == '"') && d[len(d)-1] == d[0] {
		return TextV(strings.ReplaceAll(d[1:len(d)-1], string(d[0])+string(d[0]), string(d[0])))
	}
	if i, err := strconv.ParseInt(d, 10, 64); err == nil {
		return IntV(i)
	}
	if f, err := strconv.ParseFloat(d, 64); err == nil {
		return RealV(f)
	}
	return TextV(d)
}

// Rekey dựng lại bảng theo khoá của meta mới (khi định nghĩa khoá thay đổi).
func (t *TableSnap) Rekey(target *TableMeta) (*TableSnap, error) {
	m := *t.Meta
	m.Key, m.RowidKey = nil, target.RowidKey
	for _, k := range target.Key {
		if t.Meta.ColIndex(k) >= 0 {
			m.Key = append(m.Key, k)
		}
	}
	if len(m.Key) != len(target.Key) {
		m.Key = nil
	}
	nt := NewTableSnap(&m)
	nt.Loader = t.Loader
	for _, k := range t.SortedKeys() {
		e := t.Entries[k]
		r, err := t.RowByHash(e.Hash)
		if err != nil {
			return nil, err
		}
		nt.Rows[e.Hash] = r
		nk := nt.KeyOf(r, e.Hash, e.Rowid, e.HasID)
		nt.Entries[nk] = e
	}
	return nt, nil
}

// RowidKey là khoá của dòng theo rowid.
func RowidKey(rowid int64) string { return EncodeKey([]Value{IntV(rowid)}) }

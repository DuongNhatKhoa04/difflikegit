// Package merge thực hiện merge 3 chiều hai snapshot dựa trên tổ tiên chung,
// ở mức bảng → dòng → ô → đường dẫn JSON.
package merge

import (
	"fmt"
	"sort"
	"strings"

	"github.com/duongnhatkhoa04/difflikegit/internal/domain"
	"github.com/duongnhatkhoa04/difflikegit/internal/domain/jsonx"
)

// Kind phân loại conflict.
type Kind string

const (
	CellConflict   Kind = "cell"      // cùng một ô bị sửa khác nhau
	DeleteModify   Kind = "del_mod"   // một bên xoá dòng, bên kia sửa
	AddAdd         Kind = "add_add"   // cả hai bên thêm cùng khoá, nội dung khác
	SchemaConflict Kind = "schema"    // cấu trúc bảng đổi khác nhau
	TableDelete    Kind = "table_del" // một bên xoá bảng, bên kia sửa
)

// Choice là lựa chọn giải quyết conflict.
type Choice string

const (
	Ours   Choice = "ours"
	Theirs Choice = "theirs"
	Base   Choice = "base"
	Custom Choice = "custom" // chỉ dùng cho conflict ô
	Both   Choice = "both"   // add_add: giữ cả hai, đánh lại khoá bên theirs
	// Ô JSON: giữ mọi key đã gộp được, chỉ chọn một bên tại key xung đột.
	JSONOurs   Choice = "json_ours"
	JSONTheirs Choice = "json_theirs"
)

// Resolution là quyết định của người dùng cho một conflict.
type Resolution struct {
	Choice Choice        `json:"choice"`
	Value  *domain.Value `json:"-"`
}

// Conflict mô tả một xung đột.
type Conflict struct {
	ID        string
	Kind      Kind
	Table     string
	Key       string
	Column    string
	Base      domain.Value // conflict ô
	Ours      domain.Value
	Theirs    domain.Value
	BaseRow   domain.Row // conflict dòng (theo Meta)
	OursRow   domain.Row
	TheirsRow domain.Row
	Meta      *domain.TableMeta
	JSONPaths []string
	OursSQL   string // conflict schema
	TheirsSQL string
}

// Stats thống kê phần tự động gộp.
type Stats struct {
	FromOurs   int `json:"from_ours"`
	FromTheirs int `json:"from_theirs"`
	CellMerged int `json:"cell_merged"`
	JSONMerged int `json:"json_merged"`
}

// TableSummary tóm tắt kết quả theo bảng.
type TableSummary struct {
	Name      string `json:"name"`
	Auto      int    `json:"auto"`
	Conflicts int    `json:"conflicts"`
}

// Result là trạng thái của một lần merge: đầu vào + các quyết định.
type Result struct {
	base, ours, theirs *domain.Snapshot
	Conflicts          []*Conflict
	Resolutions        map[string]Resolution
	Stats              Stats
	Tables             []TableSummary
}

// Merge chạy merge 3 chiều. Kết quả mặc định nghiêng về "ours" cho mọi conflict.
func Merge(base, ours, theirs *domain.Snapshot) (*Result, error) {
	if base == nil {
		base = domain.NewSnapshot()
	}
	r := &Result{base: base, ours: ours, theirs: theirs, Resolutions: map[string]Resolution{}}
	if _, err := r.run(true); err != nil {
		return nil, err
	}
	return r, nil
}

// Conflict tìm conflict theo ID.
func (r *Result) Conflict(id string) *Conflict {
	for _, c := range r.Conflicts {
		if c.ID == id {
			return c
		}
	}
	return nil
}

// Resolve ghi nhận quyết định cho một conflict.
func (r *Result) Resolve(id string, res Resolution) error {
	c := r.Conflict(id)
	if c == nil {
		return fmt.Errorf("conflict %q: %w", id, domain.ErrNotFound)
	}
	if err := resolverFor(c.Kind, res.Choice).Validate(c, res); err != nil {
		return err
	}
	r.Resolutions[id] = res
	return nil
}

// Unresolved đếm conflict chưa có quyết định.
func (r *Result) Unresolved() int {
	n := 0
	for _, c := range r.Conflicts {
		if _, ok := r.Resolutions[c.ID]; !ok {
			n++
		}
	}
	return n
}

// ResolveAll áp cùng một lựa chọn cho mọi conflict (vd. --ours / --theirs), có thể lọc theo bảng.
func (r *Result) ResolveAll(choice Choice, table string) int {
	n := 0
	for _, c := range r.Conflicts {
		if table != "" && !strings.EqualFold(c.Table, table) {
			continue
		}
		if resolverFor(c.Kind, choice).Validate(c, Resolution{Choice: choice}) == nil {
			r.Resolutions[c.ID] = Resolution{Choice: choice}
			n++
		}
	}
	return n
}

// Build dựng snapshot kết quả, áp tất cả quyết định đã ghi nhận.
func (r *Result) Build() (*domain.Snapshot, error) {
	return r.run(false)
}

// Inputs trả về 3 snapshot đầu vào.
func (r *Result) Inputs() (base, ours, theirs *domain.Snapshot) { return r.base, r.ours, r.theirs }

// run thực hiện merge; collect=true thì ghi nhận danh sách conflict + thống kê.
func (r *Result) run(collect bool) (*domain.Snapshot, error) {
	out := domain.NewSnapshot()
	if collect {
		r.Conflicts, r.Stats, r.Tables = nil, Stats{}, nil
	}
	names := unionNames(r.base, r.ours, r.theirs)
	for _, name := range names {
		m := &tableMerger{r: r, name: name, collect: collect,
			b: r.base.Tables[name], o: r.ours.Tables[name], t: r.theirs.Tables[name]}
		before := len(r.Conflicts)
		ts, err := m.merge()
		if err != nil {
			return nil, fmt.Errorf("bảng %s: %w", name, err)
		}
		if ts != nil {
			out.Tables[name] = ts
		}
		if collect && (m.auto > 0 || len(r.Conflicts) > before) {
			r.Tables = append(r.Tables, TableSummary{Name: name, Auto: m.auto, Conflicts: len(r.Conflicts) - before})
		}
	}
	out.Objects = mergeObjects(r.base.Objects, r.ours.Objects, r.theirs.Objects)
	out.UserVersion = maxI(r.ours.UserVersion, r.theirs.UserVersion)
	for _, s := range []*domain.Snapshot{r.ours, r.theirs} {
		for k, v := range s.Seq {
			if v > out.Seq[k] {
				out.Seq[k] = v
			}
		}
	}
	return out, nil
}

func unionNames(ss ...*domain.Snapshot) []string {
	set := map[string]int{}
	for _, s := range ss {
		for n, t := range s.Tables {
			o := t.Meta.Order
			if cur, ok := set[n]; !ok || o < cur {
				set[n] = o
			}
		}
	}
	names := make([]string, 0, len(set))
	for n := range set {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		if set[names[i]] != set[names[j]] {
			return set[names[i]] < set[names[j]]
		}
		return names[i] < names[j]
	})
	return names
}

func maxI(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

// ---- merge một bảng ----

type tableMerger struct {
	r       *Result
	name    string
	collect bool
	b, o, t *domain.TableSnap
	auto    int
}

func (m *tableMerger) conflict(c *Conflict) (Resolution, bool) {
	c.Table = m.name
	if m.collect {
		m.r.Conflicts = append(m.r.Conflicts, c)
	}
	res, ok := m.r.Resolutions[c.ID]
	return res, ok
}

func sameTable(a, b *domain.TableSnap) bool {
	if a == nil || b == nil {
		return a == b
	}
	if normSQL(a.Meta.SQL) != normSQL(b.Meta.SQL) || len(a.Entries) != len(b.Entries) {
		return false
	}
	for k, e := range a.Entries {
		if f, ok := b.Entries[k]; !ok || f.Hash != e.Hash {
			return false
		}
	}
	return true
}

func normSQL(s string) string { return strings.Join(strings.Fields(s), " ") }

func (m *tableMerger) merge() (*domain.TableSnap, error) {
	b, o, t := m.b, m.o, m.t
	// --- mức bảng ---
	switch {
	case o == nil && t == nil:
		return nil, nil
	case o == nil || t == nil:
		if b == nil { // một bên thêm bảng mới
			if o != nil {
				return o, nil
			}
			m.auto += len(t.Entries)
			return t, nil
		}
		present, side := o, Ours
		if o == nil {
			present, side = t, Theirs
		}
		if sameTable(present, b) { // bên còn lại xoá, bên này không đổi → xoá
			return nil, nil
		}
		c := &Conflict{ID: "table_del/" + m.name, Kind: TableDelete, OursSQL: sqlOf(o), TheirsSQL: sqlOf(t)}
		res, ok := m.conflict(c)
		choice := Ours
		if ok {
			choice = res.Choice
		}
		if choice == side {
			return present, nil
		}
		return nil, nil
	}
	// --- chọn cấu trúc ---
	meta := o.Meta
	so, st := normSQL(o.Meta.SQL), normSQL(t.Meta.SQL)
	if so != st {
		sb := ""
		if b != nil {
			sb = normSQL(b.Meta.SQL)
		}
		switch {
		case so == sb:
			meta = t.Meta
		case st == sb:
			meta = o.Meta
		default:
			c := &Conflict{ID: "schema/" + m.name, Kind: SchemaConflict, OursSQL: o.Meta.SQL, TheirsSQL: t.Meta.SQL}
			if res, ok := m.conflict(c); ok && res.Choice == Theirs {
				meta = t.Meta
			}
		}
	}
	var err error
	if b, err = conform(b, meta); err != nil {
		return nil, err
	}
	if o, err = conform(o, meta); err != nil {
		return nil, err
	}
	if t, err = conform(t, meta); err != nil {
		return nil, err
	}
	out := domain.NewTableSnap(meta)
	out.Loader = firstLoader(o, t, b)
	// Mọi snapshot đã commit dùng chung kho object nên loader nào cũng nạp được mọi hash;
	// dòng chỉ có trong bộ nhớ thì được chép sang.
	take := func(key string, from *domain.TableSnap) error {
		e := from.Entries[key]
		if r, ok := from.Rows[e.Hash]; ok {
			out.Rows[e.Hash] = r
		} else if out.Loader == nil {
			r, err := from.RowByHash(e.Hash)
			if err != nil {
				return err
			}
			out.Rows[e.Hash] = r
		}
		out.Entries[key] = e
		return nil
	}
	for _, key := range unionKeys(b, o, t) {
		eb, inB := entry(b, key)
		eo, inO := entry(o, key)
		et, inT := entry(t, key)
		switch {
		case inO == inT && (!inO || eo.Hash == et.Hash):
			if inO {
				if err := take(key, o); err != nil {
					return nil, err
				}
			}
		case inO == inB && (!inO || eo.Hash == eb.Hash): // chỉ theirs đổi
			m.auto++
			if m.collect {
				m.r.Stats.FromTheirs++
			}
			if inT {
				if err := take(key, t); err != nil {
					return nil, err
				}
			}
		case inT == inB && (!inT || et.Hash == eb.Hash): // chỉ ours đổi
			if m.collect {
				m.r.Stats.FromOurs++
			}
			if inO {
				if err := take(key, o); err != nil {
					return nil, err
				}
			}
		default:
			if err := m.mergeRow(out, key, b, o, t, inB, inO, inT); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

func (m *tableMerger) mergeRow(out *domain.TableSnap, key string, b, o, t *domain.TableSnap, inB, inO, inT bool) error {
	meta := out.Meta
	var rb, ro, rt domain.Row
	var err error
	if inB {
		if rb, _, err = b.Row(key); err != nil {
			return err
		}
	}
	if inO {
		if ro, _, err = o.Row(key); err != nil {
			return err
		}
	}
	if inT {
		if rt, _, err = t.Row(key); err != nil {
			return err
		}
	}
	put := func(r domain.Row, from *domain.TableSnap) {
		e := from.Entries[key]
		h := domain.HashBytes(domain.EncodeRow(r))
		out.Rows[h] = r
		out.Entries[key] = domain.Entry{Hash: h, Rowid: e.Rowid, HasID: e.HasID}
	}
	rowConflict := func(kind Kind) error {
		c := &Conflict{ID: string(kind) + "/" + m.name + "/" + encodeID(key), Kind: kind, Key: key,
			BaseRow: rb, OursRow: ro, TheirsRow: rt, Meta: meta}
		res, ok := m.conflict(c)
		if !ok {
			res = Resolution{Choice: Ours}
		}
		return resolverFor(kind, res.Choice).ApplyRow(c, res, rowSink{out: out, key: key, o: o, t: t, b: b, put: put})
	}
	if !inO || !inT {
		return rowConflict(DeleteModify)
	}
	if !inB {
		return rowConflict(AddAdd)
	}
	// cả 3 đều có: gộp từng ô
	res := make(domain.Row, len(meta.Columns))
	for i := range meta.Columns {
		vb, vo, vt := rb[i], ro[i], rt[i]
		switch {
		case vo.Equal(vt):
			res[i] = vo
		case vo.Equal(vb):
			res[i] = vt
			if m.collect {
				m.r.Stats.CellMerged++
			}
		case vt.Equal(vb):
			res[i] = vo
			if m.collect {
				m.r.Stats.CellMerged++
			}
		default:
			var paths []string
			if vb.K == domain.Text && vo.K == domain.Text && vt.K == domain.Text {
				if merged, conf, ok := jsonx.Merge3(vb.S, vo.S, vt.S); ok {
					if len(conf) == 0 {
						res[i] = domain.TextV(merged)
						if m.collect {
							m.r.Stats.JSONMerged++
						}
						continue
					}
					paths = conf
				}
			}
			col := meta.Columns[i].Name
			c := &Conflict{ID: "cell/" + m.name + "/" + encodeID(key) + "/" + col, Kind: CellConflict,
				Key: key, Column: col, Base: vb, Ours: vo, Theirs: vt, JSONPaths: paths, Meta: meta,
				BaseRow: rb, OursRow: ro, TheirsRow: rt}
			r, ok := m.conflict(c)
			if !ok {
				r = Resolution{Choice: Ours}
			}
			res[i] = resolverFor(CellConflict, r.Choice).CellValue(c, r)
		}
	}
	m.auto++
	put(res, o)
	return nil
}

// conform đưa bảng về đúng cấu trúc/khoá của meta (chiếu cột + khoá lại).
func conform(t *domain.TableSnap, meta *domain.TableMeta) (*domain.TableSnap, error) {
	if t == nil || t.Meta == meta || t.Meta.SameShape(meta) {
		return t, nil
	}
	out := domain.NewTableSnap(meta)
	out.Loader = t.Loader
	for _, k := range t.SortedKeys() {
		e := t.Entries[k]
		r, err := t.RowByHash(e.Hash)
		if err != nil {
			return nil, err
		}
		out.AddRow(domain.Project(r, t.Meta, meta), e.Rowid, e.HasID)
	}
	return out, nil
}

func firstLoader(ts ...*domain.TableSnap) domain.RowLoader {
	for _, t := range ts {
		if t != nil && t.Loader != nil {
			return t.Loader
		}
	}
	return nil
}

func entry(t *domain.TableSnap, key string) (domain.Entry, bool) {
	if t == nil {
		return domain.Entry{}, false
	}
	e, ok := t.Entries[key]
	return e, ok
}

func unionKeys(ts ...*domain.TableSnap) []string {
	seen := map[string]bool{}
	var keys []string
	for _, t := range ts {
		if t == nil {
			continue
		}
		for _, k := range t.SortedKeys() {
			if !seen[k] {
				seen[k] = true
				keys = append(keys, k)
			}
		}
	}
	return keys
}

func sqlOf(t *domain.TableSnap) string {
	if t == nil {
		return ""
	}
	return t.Meta.SQL
}

func encodeID(key string) string { return fmt.Sprintf("%x", key) }

// mergeObjects gộp index/trigger/view theo tên (không tạo conflict; ưu tiên ours).
func mergeObjects(b, o, t []domain.SchemaObj) []domain.SchemaObj {
	idx := func(l []domain.SchemaObj) map[string]domain.SchemaObj {
		m := map[string]domain.SchemaObj{}
		for _, x := range l {
			m[x.Type+"/"+x.Name] = x
		}
		return m
	}
	bm, om, tm := idx(b), idx(o), idx(t)
	var out []domain.SchemaObj
	for _, x := range o {
		k := x.Type + "/" + x.Name
		bx, inB := bm[k]
		tx, inT := tm[k]
		switch {
		case !inT && inB && normSQL(bx.SQL) == normSQL(x.SQL): // theirs xoá
		case inT && inB && normSQL(bx.SQL) == normSQL(x.SQL):
			out = append(out, tx)
		default:
			out = append(out, x)
		}
	}
	for _, x := range t {
		k := x.Type + "/" + x.Name
		if _, inO := om[k]; inO {
			continue
		}
		if _, inB := bm[k]; !inB { // theirs thêm mới
			out = append(out, x)
		}
	}
	return out
}

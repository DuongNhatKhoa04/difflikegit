package usecase

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/duongnhatkhoa04/difflikegit/internal/domain"
	"github.com/duongnhatkhoa04/difflikegit/internal/domain/jsonx"
	"github.com/duongnhatkhoa04/difflikegit/internal/domain/merge"
	"github.com/duongnhatkhoa04/difflikegit/internal/domain/relation"
)

// MergeService: gộp branch hoặc file .db khác vào branch hiện tại.
type MergeService struct{ ws *Workspace }

// mergeSession là cache kết quả merge trong bộ nhớ (tính lại từ MergeState khi cần).
type mergeSession struct {
	key    string
	result *merge.Result
	merged *domain.Snapshot
}

// MergeOutcome là kết quả khi bắt đầu merge.
type MergeOutcome struct {
	Status string     `json:"status"` // up_to_date | fast_forward | merging
	Backup string     `json:"backup,omitempty"`
	View   *MergeView `json:"view,omitempty"`
}

// BaseCandidate là commit gợi ý làm tổ tiên chung khi merge file.
type BaseCandidate struct {
	Commit *domain.Commit `json:"commit"`
	Score  int            `json:"score"`
}

// SuggestBases chấm điểm các commit của HEAD để làm base khi merge một file .db.
func (m *MergeService) SuggestBases(path string, limit int) ([]BaseCandidate, error) {
	w := m.ws
	file, err := w.ReadFile(path)
	if err != nil {
		return nil, err
	}
	log, err := (&HistoryService{ws: w}).Log(LogQuery{Rev: RevHead, Limit: 60})
	if err != nil {
		return nil, err
	}
	var out []BaseCandidate
	for _, e := range log {
		s, err := w.CommitSnapshot(e.Commit)
		if err != nil {
			return nil, err
		}
		out = append(out, BaseCandidate{Commit: e.Commit, Score: merge.BaseScore(s, file)})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// StartMerge bắt đầu merge `theirs` (branch / tag / ID / file:<path>) vào branch hiện tại.
// base chỉ dùng khi merge file: ID commit làm tổ tiên chung, "" = tự gợi ý, "none" = không có.
func (m *MergeService) StartMerge(theirs, base, author string) (*MergeOutcome, error) {
	w := m.ws
	if ms, _ := w.st.MergeState().Load(); ms != nil {
		return nil, domain.ErrMergeActive
	}
	if err := w.requireClean(); err != nil {
		return nil, err
	}
	head, err := w.HeadCommit()
	if err != nil {
		return nil, err
	}
	if head == nil {
		return nil, fmt.Errorf("branch hiện tại chưa có commit")
	}
	label := theirs
	var tc *domain.Commit
	if strings.HasPrefix(theirs, filePrefix) {
		if tc, err = m.importFile(strings.TrimPrefix(theirs, filePrefix), base, author); err != nil {
			return nil, err
		}
		label = filepath.Base(strings.TrimPrefix(theirs, filePrefix))
	} else if tc, err = w.ResolveCommit(theirs); err != nil {
		return nil, err
	}
	baseID, err := w.MergeBase(head.ID, tc.ID)
	if err != nil {
		return nil, err
	}
	switch baseID {
	case tc.ID:
		return &MergeOutcome{Status: "up_to_date"}, nil
	case head.ID: // fast-forward
		s, err := w.CommitSnapshot(tc)
		if err != nil {
			return nil, err
		}
		backup, err := w.writeDB(s)
		if err != nil {
			return nil, err
		}
		return &MergeOutcome{Status: "fast_forward", Backup: backup}, w.advanceBranch(tc)
	}
	st := &MergeState{Ours: head.ID, Theirs: tc.ID, Base: baseID, TheirsLabel: label,
		Resolutions: map[string]StoredResolution{}, Started: w.deps.Clock.Now()}
	if err := w.st.MergeState().Save(st); err != nil {
		return nil, err
	}
	v, err := m.View(true)
	if err != nil {
		return nil, err
	}
	return &MergeOutcome{Status: "merging", View: v}, nil
}

// importFile lưu file .db thành commit trên branch import/<tên>, parent = base.
func (m *MergeService) importFile(path, base, author string) (*domain.Commit, error) {
	w := m.ws
	snap, err := w.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var parents []domain.CommitID
	switch base {
	case "none":
	case "":
		cands, err := m.SuggestBases(path, 1)
		if err != nil {
			return nil, err
		}
		if len(cands) > 0 && cands[0].Score > 0 {
			parents = []domain.CommitID{cands[0].Commit.ID}
		}
	default:
		bc, err := w.ResolveCommit(base)
		if err != nil {
			return nil, err
		}
		parents = []domain.CommitID{bc.ID}
	}
	c, err := w.saveCommit(snap, parents, "Nhập file "+filepath.Base(path), author)
	if err != nil {
		return nil, err
	}
	name := "import/" + sanitizeRef(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)))
	final := name
	for i := 2; ; i++ {
		if _, err := w.st.Refs().Get(domain.BranchRef, final); err != nil {
			break
		}
		final = fmt.Sprintf("%s-%d", name, i)
	}
	return c, w.st.Refs().Set(domain.Ref{Name: final, Kind: domain.BranchRef, Target: c.ID})
}

func sanitizeRef(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	if b.Len() == 0 {
		return "file"
	}
	return b.String()
}

// session nạp (hoặc dùng cache) kết quả merge cho trạng thái hiện tại.
func (m *MergeService) session() (*MergeState, *mergeSession, error) {
	w := m.ws
	st, err := w.st.MergeState().Load()
	if err != nil {
		return nil, nil, err
	}
	if st == nil {
		return nil, nil, domain.ErrNoMerge
	}
	key := string(st.Ours) + "|" + string(st.Theirs) + "|" + string(st.Base)
	w.mu.Lock()
	sess := w.mergeSess
	w.mu.Unlock()
	if sess == nil || sess.key != key {
		load := func(id domain.CommitID) (*domain.Snapshot, error) {
			if id == "" {
				return domain.NewSnapshot(), nil
			}
			c, err := w.st.Commits().Get(id)
			if err != nil {
				return nil, err
			}
			return w.CommitSnapshot(c)
		}
		b, err := load(st.Base)
		if err != nil {
			return nil, nil, err
		}
		o, err := load(st.Ours)
		if err != nil {
			return nil, nil, err
		}
		t, err := load(st.Theirs)
		if err != nil {
			return nil, nil, err
		}
		res, err := merge.Merge(b, o, t)
		if err != nil {
			return nil, nil, err
		}
		sess = &mergeSession{key: key, result: res}
		w.mu.Lock()
		w.mergeSess = sess
		w.mu.Unlock()
	}
	// đồng bộ quyết định đã lưu
	sess.result.Resolutions = map[string]merge.Resolution{}
	for id, r := range st.Resolutions {
		if sess.result.Conflict(id) != nil {
			sess.result.Resolutions[id] = merge.Resolution{Choice: merge.Choice(r.Choice), Value: r.Value}
		}
	}
	return st, sess, nil
}

// MergeView là trạng thái merge cho giao diện.
type MergeView struct {
	Ours        string               `json:"ours"`
	Theirs      string               `json:"theirs"`
	Base        string               `json:"base"`
	OursLabel   string               `json:"ours_label"`
	TheirsLabel string               `json:"theirs_label"`
	BaseLabel   string               `json:"base_label"`
	Branch      string               `json:"branch"`
	Stats       merge.Stats          `json:"stats"`
	Tables      []merge.TableSummary `json:"tables"`
	Conflicts   []ConflictView       `json:"conflicts"`
	Unresolved  int                  `json:"unresolved"`
	Total       int                  `json:"total"`
}

// ConflictView là một conflict cho giao diện.
type ConflictView struct {
	ID         string                       `json:"id"`
	Kind       merge.Kind                   `json:"kind"`
	Table      string                       `json:"table"`
	Key        string                       `json:"key,omitempty"`
	Column     string                       `json:"column,omitempty"`
	Columns    []string                     `json:"columns,omitempty"`
	Base       *domain.Value                `json:"base,omitempty"`
	Ours       *domain.Value                `json:"ours,omitempty"`
	Theirs     *domain.Value                `json:"theirs,omitempty"`
	BaseRow    []domain.Value               `json:"base_row,omitempty"`
	OursRow    []domain.Value               `json:"ours_row,omitempty"`
	TheirsRow  []domain.Value               `json:"theirs_row,omitempty"`
	JSONPaths  []string                     `json:"json_paths,omitempty"`
	OursJSON   []jsonx.Change               `json:"ours_json,omitempty"`
	TheirsJSON []jsonx.Change               `json:"theirs_json,omitempty"`
	OursSQL    string                       `json:"ours_sql,omitempty"`
	TheirsSQL  string                       `json:"theirs_sql,omitempty"`
	Allowed    []merge.Choice               `json:"allowed"`
	Resolution *StoredResolution            `json:"resolution,omitempty"`
	NewKey     int64                        `json:"new_key,omitempty"`
	Impact     map[string][]relation.Effect `json:"impact,omitempty"`   // theo lựa chọn
	Previews   map[string]domain.Value      `json:"previews,omitempty"` // giá trị gộp JSON xem trước
	JSONFields []JSONField3                 `json:"json_fields,omitempty"`
}

// JSONField3 là một trường trong ô JSON bị conflict: giá trị ở Base / Ours / Theirs.
type JSONField3 struct {
	Path     string  `json:"path"`
	Base     *string `json:"base"` // nil = không có trường này
	Ours     *string `json:"ours"`
	Theirs   *string `json:"theirs"`
	Conflict bool    `json:"conflict"`
}

// jsonFields3 liệt kê các trường bị ít nhất một bên đổi so với base.
func jsonFields3(base, ours, theirs string, conflictPaths []string) []JSONField3 {
	fo, ok1 := jsonx.Fields(base, ours)
	ft, ok2 := jsonx.Fields(base, theirs)
	if !ok1 || !ok2 {
		return nil
	}
	type side struct{ base, val *string }
	conv := func(c jsonx.Change) side {
		var s side
		if c.Op != "add" {
			v := c.Old
			s.base = &v
		}
		if c.Op != "del" {
			v := c.New
			s.val = &v
		}
		return s
	}
	om, tm := map[string]jsonx.Change{}, map[string]jsonx.Change{}
	var order []string
	for _, c := range fo {
		om[c.Path] = c
		order = append(order, c.Path)
	}
	for _, c := range ft {
		if _, ok := om[c.Path]; !ok {
			order = append(order, c.Path)
		}
		tm[c.Path] = c
	}
	var out []JSONField3
	for _, p := range order {
		co, inO := om[p]
		ct, inT := tm[p]
		if (!inO || co.Op == "same") && (!inT || ct.Op == "same") {
			continue
		}
		f := JSONField3{Path: p}
		if inO {
			s := conv(co)
			f.Base, f.Ours = s.base, s.val
		}
		if inT {
			s := conv(ct)
			if f.Base == nil {
				f.Base = s.base
			}
			f.Theirs = s.val
		}
		if !inO { // ours không có trường này nhưng base có → ours đã xoá cả nhánh cha
			f.Ours = nil
		}
		if !inT {
			f.Theirs = nil
		}
		for _, cp := range conflictPaths {
			if cp == "$" || p == cp || strings.HasPrefix(p, cp+".") || strings.HasPrefix(p, cp+"[") {
				f.Conflict = true
			}
		}
		out = append(out, f)
	}
	return out
}

// View trả về trạng thái merge hiện tại.
func (m *MergeService) View(withImpact bool) (*MergeView, error) {
	w := m.ws
	st, sess, err := m.session()
	if err != nil {
		return nil, err
	}
	res := sess.result
	branch, _ := w.Branch()
	v := &MergeView{Ours: string(st.Ours), Theirs: string(st.Theirs), Base: string(st.Base), Branch: branch,
		OursLabel: w.Label(string(st.Ours)), TheirsLabel: st.TheirsLabel, BaseLabel: "(không có tổ tiên chung)",
		Stats: res.Stats, Tables: res.Tables, Conflicts: []ConflictView{}, Unresolved: res.Unresolved(), Total: len(res.Conflicts)}
	if st.Base != "" {
		v.BaseLabel = w.Label(string(st.Base))
	}
	if v.Tables == nil {
		v.Tables = []merge.TableSummary{}
	}
	var an *relation.Analyzer
	if withImpact {
		base, _, _ := res.Inputs()
		built, err := res.Build()
		if err != nil {
			return nil, err
		}
		if an, err = w.Analyzer(base, built); err != nil {
			return nil, err
		}
	}
	for i, c := range res.Conflicts {
		cv := ConflictView{ID: c.ID, Kind: c.Kind, Table: c.Table, Column: c.Column, JSONPaths: c.JSONPaths,
			OursSQL: c.OursSQL, TheirsSQL: c.TheirsSQL, Allowed: c.Allowed()}
		if c.Meta != nil {
			cv.Key = domain.KeyLabel(c.Key, c.Meta.ContentKeyed())
			cv.Columns = c.Meta.ColNames()
			cv.BaseRow, cv.OursRow, cv.TheirsRow = c.BaseRow, c.OursRow, c.TheirsRow
		}
		if c.Kind == merge.CellConflict {
			cv.Base, cv.Ours, cv.Theirs = valPtr(c.Base), valPtr(c.Ours), valPtr(c.Theirs)
			if c.Base.K == domain.Text && c.Ours.K == domain.Text && c.Theirs.K == domain.Text {
				cv.OursJSON, _ = jsonx.Diff(c.Base.S, c.Ours.S)
				cv.TheirsJSON, _ = jsonx.Diff(c.Base.S, c.Theirs.S)
			}
			if len(c.JSONPaths) > 0 {
				cv.JSONFields = jsonFields3(c.Base.S, c.Ours.S, c.Theirs.S, c.JSONPaths)
				cv.Previews = map[string]domain.Value{}
				for _, ch := range []merge.Choice{merge.JSONOurs, merge.JSONTheirs} {
					if v, ok := c.Preview(ch); ok {
						cv.Previews[string(ch)] = v
					}
				}
			}
		}
		if c.Kind == merge.AddAdd {
			cv.NewKey = res.NewKeyFor(c)
		}
		if r, ok := st.Resolutions[c.ID]; ok {
			rr := r
			cv.Resolution = &rr
		}
		if an != nil && c.Meta != nil && i < 300 {
			cv.Impact = conflictImpact(an, c)
		}
		v.Conflicts = append(v.Conflicts, cv)
	}
	return v, nil
}

// conflictImpact: với mỗi lựa chọn, thay đổi so với base sẽ tác động tới bảng nào.
func conflictImpact(an *relation.Analyzer, c *merge.Conflict) map[string][]relation.Effect {
	out := map[string][]relation.Effect{}
	kindOf := func(r domain.Row) string {
		switch {
		case c.BaseRow == nil && r != nil:
			return "add"
		case c.BaseRow != nil && r == nil:
			return "del"
		case r == nil:
			return ""
		}
		return "mod"
	}
	for choice, row := range map[string]domain.Row{"ours": c.OursRow, "theirs": c.TheirsRow} {
		k := kindOf(row)
		if k == "" {
			continue
		}
		if eff := an.RowImpact(c.Table, k, c.Meta, c.Meta, c.BaseRow, row); len(eff) > 0 {
			out[choice] = eff
		}
	}
	return out
}

// Resolve ghi nhận lựa chọn cho một conflict.
func (m *MergeService) Resolve(id string, choice string, value *domain.Value) error {
	st, sess, err := m.session()
	if err != nil {
		return err
	}
	if err := sess.result.Resolve(id, merge.Resolution{Choice: merge.Choice(choice), Value: value}); err != nil {
		return err
	}
	st.Resolutions[id] = StoredResolution{Choice: choice, Value: value}
	return m.ws.st.MergeState().Save(st)
}

// Unresolve bỏ quyết định của một conflict.
func (m *MergeService) Unresolve(id string) error {
	st, _, err := m.session()
	if err != nil {
		return err
	}
	delete(st.Resolutions, id)
	return m.ws.st.MergeState().Save(st)
}

// ResolveAll áp một lựa chọn cho mọi conflict (lọc theo bảng nếu có).
func (m *MergeService) ResolveAll(choice, table string) (int, error) {
	st, sess, err := m.session()
	if err != nil {
		return 0, err
	}
	n := sess.result.ResolveAll(merge.Choice(choice), table)
	for id, r := range sess.result.Resolutions {
		st.Resolutions[id] = StoredResolution{Choice: string(r.Choice), Value: r.Value}
	}
	return n, m.ws.st.MergeState().Save(st)
}

// Finish ghi kết quả merge vào file DB và tạo merge commit.
func (m *MergeService) Finish(message, author string) (*domain.Commit, string, error) {
	w := m.ws
	st, sess, err := m.session()
	if err != nil {
		return nil, "", err
	}
	if n := sess.result.Unresolved(); n > 0 {
		return nil, "", fmt.Errorf("%w (%d)", domain.ErrUnresolved, n)
	}
	snap, err := sess.result.Build()
	if err != nil {
		return nil, "", err
	}
	backup, err := w.writeDB(snap)
	if err != nil {
		return nil, backup, err
	}
	if strings.TrimSpace(message) == "" {
		branch, _ := w.Branch()
		message = fmt.Sprintf("Merge %s vào %s", st.TheirsLabel, branch)
	}
	// Lưu đúng nội dung đã ghi ra file (đọc lại để đồng nhất kiểu dữ liệu).
	written, err := w.Working()
	if err != nil {
		return nil, backup, err
	}
	c, err := w.saveCommit(written, []domain.CommitID{st.Ours, st.Theirs}, message, author)
	if err != nil {
		return nil, backup, err
	}
	if err := w.advanceBranch(c); err != nil {
		return nil, backup, err
	}
	return c, backup, m.Abort()
}

// Abort huỷ merge (file DB chưa bị thay đổi nên không cần khôi phục).
func (m *MergeService) Abort() error {
	m.ws.mu.Lock()
	m.ws.mergeSess = nil
	m.ws.mu.Unlock()
	return m.ws.st.MergeState().Clear()
}

// Active cho biết có merge đang diễn ra.
func (m *MergeService) Active() bool {
	st, _ := m.ws.st.MergeState().Load()
	return st != nil
}

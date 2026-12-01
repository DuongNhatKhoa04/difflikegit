package usecase

import (
	"sort"
	"strings"

	"github.com/duongnhatkhoa04/difflikegit/internal/domain"
	"github.com/duongnhatkhoa04/difflikegit/internal/domain/diff"
)

// HistoryService: lịch sử commit, diff giữa 2 revision, duyệt dữ liệu, blame.
type HistoryService struct{ ws *Workspace }

// LogEntry là một commit kèm các ref trỏ vào nó.
type LogEntry struct {
	*domain.Commit
	Refs []domain.Ref `json:"refs"`
	Head bool         `json:"head"`
}

// LogQuery là tham số xem lịch sử.
type LogQuery struct {
	Rev    string // rỗng = mọi branch
	Table  string // chỉ commit có đổi bảng này
	Search string
	Limit  int
}

// Log liệt kê commit, mới nhất trước.
func (h *HistoryService) Log(q LogQuery) ([]LogEntry, error) {
	w := h.ws
	refs := map[domain.CommitID][]domain.Ref{}
	var starts []domain.CommitID
	for _, kind := range []domain.RefKind{domain.BranchRef, domain.TagRef} {
		list, err := w.st.Refs().List(kind)
		if err != nil {
			return nil, err
		}
		for _, r := range list {
			refs[r.Target] = append(refs[r.Target], r)
			if q.Rev == "" {
				starts = append(starts, r.Target)
			}
		}
	}
	if q.Rev != "" {
		c, err := w.ResolveCommit(q.Rev)
		if err != nil {
			return nil, err
		}
		starts = []domain.CommitID{c.ID}
	}
	headID := domain.CommitID("")
	if hc, _ := w.HeadCommit(); hc != nil {
		headID = hc.ID
	}
	seen := map[domain.CommitID]bool{}
	var all []*domain.Commit
	queue := append([]domain.CommitID{}, starts...)
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if seen[id] {
			continue
		}
		seen[id] = true
		c, err := w.st.Commits().Get(id)
		if err != nil {
			return nil, err
		}
		all = append(all, c)
		queue = append(queue, c.Parents...)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].Time.After(all[j].Time) })
	search := strings.ToLower(q.Search)
	out := []LogEntry{}
	for _, c := range all {
		if q.Table != "" && !containsFold(c.Tables, q.Table) {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(c.Message+" "+c.Author+" "+string(c.ID)+" "+strings.Join(c.Tables, " ")), search) {
			continue
		}
		out = append(out, LogEntry{Commit: c, Refs: refs[c.ID], Head: c.ID == headID})
		if q.Limit > 0 && len(out) >= q.Limit {
			break
		}
	}
	return out, nil
}

func containsFold(l []string, s string) bool {
	for _, x := range l {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

// CommitDetail là chi tiết một commit.
type CommitDetail struct {
	Commit *domain.Commit `json:"commit"`
	Parent string         `json:"parent"`
	Diff   *DiffView      `json:"diff"`
}

// Show trả về chi tiết commit và diff so với parent đầu tiên.
func (h *HistoryService) Show(rev string, withImpact bool) (*CommitDetail, error) {
	c, err := h.ws.ResolveCommit(rev)
	if err != nil {
		return nil, err
	}
	parent := ""
	if len(c.Parents) > 0 {
		parent = string(c.Parents[0])
	}
	d, err := h.Diff(parent, string(c.ID), withImpact)
	if err != nil {
		return nil, err
	}
	return &CommitDetail{Commit: c, Parent: parent, Diff: d}, nil
}

// snapshotOrEmpty: revision rỗng = snapshot rỗng (trước commit đầu tiên).
func (h *HistoryService) snapshotOrEmpty(rev string) (*domain.Snapshot, error) {
	if rev == "" {
		return domain.NewSnapshot(), nil
	}
	return h.ws.Snapshot(rev)
}

func (h *HistoryService) compare(from, to string) (*diff.Result, error) {
	a, err := h.snapshotOrEmpty(from)
	if err != nil {
		return nil, err
	}
	b, err := h.snapshotOrEmpty(to)
	if err != nil {
		return nil, err
	}
	return diff.Compare(a, b, h.ws.diffOptions())
}

// Diff so sánh 2 revision bất kỳ (WORKING, file:..., branch, tag, ID).
func (h *HistoryService) Diff(from, to string, withImpact bool) (*DiffView, error) {
	d, err := h.compare(from, to)
	if err != nil {
		return nil, err
	}
	fromLabel := "(trống)"
	if from != "" {
		fromLabel = h.ws.Label(from)
	}
	v := newDiffView(d, from, to, fromLabel, h.ws.Label(to))
	if withImpact && from != "" {
		an, err := h.ws.Analyzer(d.A, d.B)
		if err != nil {
			return nil, err
		}
		if v.Impact, err = an.DiffImpact(d, 200); err != nil {
			return nil, err
		}
	}
	return v, nil
}

// DiffRows trả về trang dòng thay đổi của một bảng giữa 2 revision.
func (h *HistoryService) DiffRows(from, to string, q RowQuery) (*RowPage, error) {
	d, err := h.compare(from, to)
	if err != nil {
		return nil, err
	}
	an, err := h.ws.Analyzer(d.A, d.B)
	if err != nil {
		return nil, err
	}
	return buildRowPage(d, q, an)
}

// TableInfo là thông tin bảng tại một revision.
type TableInfo struct {
	Name      string          `json:"name"`
	Rows      int             `json:"rows"`
	Key       []string        `json:"key"`
	KeySource string          `json:"key_source"`
	Columns   []domain.Column `json:"columns"`
	SQL       string          `json:"sql"`
}

// Tables liệt kê bảng tại một revision.
func (h *HistoryService) Tables(rev string) ([]TableInfo, error) {
	s, err := h.ws.Snapshot(rev)
	if err != nil {
		return nil, err
	}
	out := []TableInfo{}
	for _, n := range s.TableNames() {
		t := s.Tables[n]
		out = append(out, TableInfo{Name: n, Rows: len(t.Entries), Key: t.Meta.KeyCols(), KeySource: t.Meta.KeySource, Columns: t.Meta.Columns, SQL: t.Meta.SQL})
	}
	return out, nil
}

// Browse trả về dữ liệu một bảng tại revision; blame=true để biết commit sửa gần nhất.
func (h *HistoryService) Browse(rev string, q RowQuery, blame bool) (*RowPage, error) {
	s, err := h.ws.Snapshot(rev)
	if err != nil {
		return nil, err
	}
	page, err := buildDataPage(s, q)
	if err != nil {
		return nil, err
	}
	if blame && !strings.EqualFold(rev, RevWorking) && !strings.HasPrefix(rev, filePrefix) {
		if err := h.blame(rev, page); err != nil {
			return nil, err
		}
	}
	return page, nil
}

// blame: với mỗi dòng trong trang, tìm commit gần nhất (theo parent đầu) đã tạo ra nội dung hiện tại.
func (h *HistoryService) blame(rev string, page *RowPage) error {
	c, err := h.ws.ResolveCommit(rev)
	if err != nil {
		return err
	}
	s, err := h.ws.CommitSnapshot(c)
	if err != nil {
		return err
	}
	t := s.Table(page.Table)
	pending := map[string]domain.Hash{}
	for _, r := range page.Rows {
		k, _ := DecodeRowID(r.ID)
		pending[k] = t.Entries[k].Hash
	}
	found := map[string]*domain.Commit{}
	cur := c
	for depth := 0; len(pending) > 0 && depth < 300; depth++ {
		if len(cur.Parents) == 0 {
			for k := range pending {
				found[k] = cur
			}
			break
		}
		pc, err := h.ws.st.Commits().Get(cur.Parents[0])
		if err != nil {
			return err
		}
		ps, err := h.ws.CommitSnapshot(pc)
		if err != nil {
			return err
		}
		pt := ps.Table(page.Table)
		for k, hsh := range pending {
			if pt == nil || pt.Entries[k].Hash != hsh {
				found[k] = cur
				delete(pending, k)
			}
		}
		cur = pc
	}
	for i := range page.Rows {
		k, _ := DecodeRowID(page.Rows[i].ID)
		if fc := found[k]; fc != nil {
			page.Rows[i].Commit = fc.ID.Short() + " · " + fc.Time.Format("02/01 15:04")
		}
	}
	return nil
}

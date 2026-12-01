package usecase

import (
	"fmt"
	"strings"

	"github.com/duongnhatkhoa04/difflikegit/internal/domain"
	"github.com/duongnhatkhoa04/difflikegit/internal/domain/diff"
)

// ChangesService: xem thay đổi của file DB so với HEAD, commit, bỏ thay đổi.
type ChangesService struct{ ws *Workspace }

// StatusView là trạng thái working copy.
type StatusView struct {
	Branch   string         `json:"branch"`
	Head     *domain.Commit `json:"head"`
	Database string         `json:"database"`
	Dir      string         `json:"dir"`
	Clean    bool           `json:"clean"`
	Merging  bool           `json:"merging"`
	Diff     *DiffView      `json:"diff"`
	Tables   int            `json:"tables"`
	Rows     int            `json:"rows"`
}

// Status so sánh file DB với HEAD.
func (s *ChangesService) Status(withImpact bool) (*StatusView, error) {
	w := s.ws
	branch, err := w.Branch()
	if err != nil {
		return nil, err
	}
	head, err := w.HeadCommit()
	if err != nil {
		return nil, err
	}
	hs, err := w.HeadSnapshot()
	if err != nil {
		return nil, err
	}
	ws, err := w.Working()
	if err != nil {
		return nil, err
	}
	d, err := diff.Compare(hs, ws, w.diffOptions())
	if err != nil {
		return nil, err
	}
	v := &StatusView{Branch: branch, Head: head, Database: w.settings.Database, Dir: w.Dir(), Clean: d.Empty(),
		Diff: newDiffView(d, RevHead, RevWorking, w.Label(RevHead), "Working copy"), Tables: len(ws.Tables), Rows: ws.RowCount()}
	if ms, _ := w.st.MergeState().Load(); ms != nil {
		v.Merging = true
	}
	if withImpact && !v.Clean {
		an, err := w.Analyzer(hs, ws)
		if err != nil {
			return nil, err
		}
		if v.Diff.Impact, err = an.DiffImpact(d, 200); err != nil {
			return nil, err
		}
	}
	return v, nil
}

// Rows trả về trang dòng thay đổi của một bảng (working so với HEAD).
func (s *ChangesService) Rows(q RowQuery) (*RowPage, error) {
	return (&HistoryService{ws: s.ws}).DiffRows(RevHead, RevWorking, q)
}

// Commit lưu working copy thành commit mới trên branch hiện tại.
func (s *ChangesService) Commit(message, author string) (*domain.Commit, error) {
	w := s.ws
	if strings.TrimSpace(message) == "" {
		return nil, fmt.Errorf("commit message không được để trống")
	}
	if ms, _ := w.st.MergeState().Load(); ms != nil {
		return nil, domain.ErrMergeActive
	}
	head, err := w.HeadCommit()
	if err != nil {
		return nil, err
	}
	ws, err := w.Working()
	if err != nil {
		return nil, err
	}
	var parents []domain.CommitID
	if head != nil {
		hs, err := w.CommitSnapshot(head)
		if err != nil {
			return nil, err
		}
		d, err := diff.Compare(hs, ws, nil)
		if err != nil {
			return nil, err
		}
		if d.Empty() {
			return nil, domain.ErrNothingToSave
		}
		parents = []domain.CommitID{head.ID}
	}
	c, err := w.saveCommit(ws, parents, message, author)
	if err != nil {
		return nil, err
	}
	return c, w.advanceBranch(c)
}

// Discard khôi phục file DB về HEAD; nếu tables khác rỗng chỉ khôi phục các bảng đó.
// Trả về đường dẫn file backup.
func (s *ChangesService) Discard(tables ...string) (string, error) {
	w := s.ws
	hs, err := w.HeadSnapshot()
	if err != nil {
		return "", err
	}
	if len(tables) == 0 {
		return w.writeDB(hs)
	}
	ws, err := w.Working()
	if err != nil {
		return "", err
	}
	out := cloneSnapshot(ws)
	for _, t := range tables {
		ht := hs.Table(t)
		wt := ws.Table(t)
		switch {
		case ht != nil:
			out.Tables[ht.Meta.Name] = ht
		case wt != nil:
			delete(out.Tables, wt.Meta.Name)
		}
	}
	return w.writeDB(out)
}

// Restore ghi nội dung của một revision vào file DB (chưa commit) — như `git restore --source`.
func (s *ChangesService) Restore(rev string) (string, error) {
	snap, err := s.ws.Snapshot(rev)
	if err != nil {
		return "", err
	}
	return s.ws.writeDB(snap)
}

func cloneSnapshot(s *domain.Snapshot) *domain.Snapshot {
	out := domain.NewSnapshot()
	for k, v := range s.Tables {
		out.Tables[k] = v
	}
	out.Objects = append(out.Objects, s.Objects...)
	out.UserVersion = s.UserVersion
	for k, v := range s.Seq {
		out.Seq[k] = v
	}
	return out
}

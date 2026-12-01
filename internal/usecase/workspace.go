package usecase

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/duongnhatkhoa04/difflikegit/internal/domain"
	"github.com/duongnhatkhoa04/difflikegit/internal/domain/diff"
	"github.com/duongnhatkhoa04/difflikegit/internal/domain/relation"
)

// Các revision đặc biệt.
const (
	RevWorking = "WORKING" // file DB hiện tại (chưa commit)
	RevHead    = "HEAD"
	filePrefix = "file:"
)

// Workspace là ngữ cảnh của một repo đang mở: storage, cấu hình và cache snapshot.
type Workspace struct {
	deps     Deps
	st       Storage
	settings *domain.Settings

	mu       sync.Mutex
	workFP   string
	workSnap *domain.Snapshot
	snaps    map[domain.Hash]*domain.Snapshot
	snapLRU  []domain.Hash
	files    map[string]fileSnap
	rels     []relation.Relation
	relsFP   string

	mergeSess *mergeSession
}

type fileSnap struct {
	fp   string
	snap *domain.Snapshot
}

func newWorkspace(deps Deps, st Storage) (*Workspace, error) {
	s, err := st.Settings().Load()
	if err != nil {
		return nil, err
	}
	return &Workspace{deps: deps, st: st, settings: s, snaps: map[domain.Hash]*domain.Snapshot{}, files: map[string]fileSnap{}}, nil
}

// Dir là thư mục chứa repo.
func (w *Workspace) Dir() string { return w.st.Dir() }

// Settings trả về cấu hình hiện tại.
func (w *Workspace) Settings() domain.Settings { return *w.settings }

// DBPath là đường dẫn tuyệt đối tới file DB được theo dõi.
func (w *Workspace) DBPath() string {
	if filepath.IsAbs(w.settings.Database) {
		return w.settings.Database
	}
	return filepath.Join(w.st.Dir(), w.settings.Database)
}

func (w *Workspace) keyResolver() *domain.KeyResolver { return domain.DefaultKeyResolver(w.settings) }

func (w *Workspace) diffOptions() *diff.Options {
	o := &diff.Options{IgnoreTables: map[string]bool{}, IgnoreCols: map[string]map[string]bool{}}
	for _, t := range w.settings.IgnoreTables {
		o.IgnoreTables[strings.ToLower(t)] = true
	}
	for t, cols := range w.settings.IgnoreCols {
		m := map[string]bool{}
		for _, c := range cols {
			m[strings.ToLower(c)] = true
		}
		o.IgnoreCols[strings.ToLower(t)] = m
	}
	return o
}

// invalidate xoá cache khi cấu hình hoặc file thay đổi.
func (w *Workspace) invalidate() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.workFP, w.workSnap, w.relsFP = "", nil, ""
	w.files = map[string]fileSnap{}
}

// Working đọc file DB hiện tại (có cache theo fingerprint).
func (w *Workspace) Working() (*domain.Snapshot, error) {
	path := w.DBPath()
	fp, err := w.deps.DB.Fingerprint(path)
	if err != nil {
		return nil, fmt.Errorf("không đọc được file DB %s: %w", path, err)
	}
	w.mu.Lock()
	if w.workSnap != nil && w.workFP == fp {
		s := w.workSnap
		w.mu.Unlock()
		return s, nil
	}
	w.mu.Unlock()
	s, err := w.deps.DB.Read(path, w.keyResolver())
	if err != nil {
		return nil, err
	}
	w.mu.Lock()
	w.workFP, w.workSnap = fp, s
	w.mu.Unlock()
	return s, nil
}

// ReadFile đọc một file .db khác bằng cùng quy tắc khoá của repo.
func (w *Workspace) ReadFile(path string) (*domain.Snapshot, error) {
	fp, err := w.deps.DB.Fingerprint(path)
	if err != nil {
		return nil, err
	}
	w.mu.Lock()
	if f, ok := w.files[path]; ok && f.fp == fp {
		w.mu.Unlock()
		return f.snap, nil
	}
	w.mu.Unlock()
	s, err := w.deps.DB.Read(path, w.keyResolver())
	if err != nil {
		return nil, err
	}
	w.mu.Lock()
	w.files[path] = fileSnap{fp: fp, snap: s}
	w.mu.Unlock()
	return s, nil
}

// CommitSnapshot nạp snapshot của commit (LRU 8 bản).
func (w *Workspace) CommitSnapshot(c *domain.Commit) (*domain.Snapshot, error) {
	w.mu.Lock()
	if s, ok := w.snaps[c.Root]; ok {
		w.mu.Unlock()
		return s, nil
	}
	w.mu.Unlock()
	s, err := w.st.Snapshots().Load(c.Root)
	if err != nil {
		return nil, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.snaps[c.Root] = s
	w.snapLRU = append(w.snapLRU, c.Root)
	if len(w.snapLRU) > 8 {
		delete(w.snaps, w.snapLRU[0])
		w.snapLRU = w.snapLRU[1:]
	}
	return s, nil
}

// Branch trả về tên branch hiện tại.
func (w *Workspace) Branch() (string, error) { return w.st.Refs().Head() }

// HeadCommit trả về commit HEAD (nil nếu branch chưa có commit nào).
func (w *Workspace) HeadCommit() (*domain.Commit, error) {
	b, err := w.Branch()
	if err != nil {
		return nil, err
	}
	ref, err := w.st.Refs().Get(domain.BranchRef, b)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return w.st.Commits().Get(ref.Target)
}

// HeadSnapshot trả về snapshot HEAD (rỗng nếu chưa có commit).
func (w *Workspace) HeadSnapshot() (*domain.Snapshot, error) {
	c, err := w.HeadCommit()
	if err != nil || c == nil {
		return domain.NewSnapshot(), err
	}
	return w.CommitSnapshot(c)
}

var ancestorRe = regexp.MustCompile(`^(.*?)~(\d+)$`)

// ResolveCommit chuyển tên branch/tag/ID (hỗ trợ `~n`) thành commit.
func (w *Workspace) ResolveCommit(rev string) (*domain.Commit, error) {
	rev = strings.TrimSpace(rev)
	if m := ancestorRe.FindStringSubmatch(rev); m != nil {
		c, err := w.ResolveCommit(m[1])
		if err != nil {
			return nil, err
		}
		n, _ := strconv.Atoi(m[2])
		for i := 0; i < n; i++ {
			if len(c.Parents) == 0 {
				return nil, fmt.Errorf("%s: vượt quá commit đầu tiên", rev)
			}
			if c, err = w.st.Commits().Get(c.Parents[0]); err != nil {
				return nil, err
			}
		}
		return c, nil
	}
	if rev == "" || strings.EqualFold(rev, RevHead) {
		c, err := w.HeadCommit()
		if err == nil && c == nil {
			return nil, fmt.Errorf("chưa có commit nào: %w", domain.ErrNotFound)
		}
		return c, err
	}
	for _, kind := range []domain.RefKind{domain.BranchRef, domain.TagRef} {
		if ref, err := w.st.Refs().Get(kind, rev); err == nil {
			return w.st.Commits().Get(ref.Target)
		}
	}
	c, err := w.st.Commits().FindByPrefix(rev)
	if err != nil {
		return nil, fmt.Errorf("không tìm thấy revision %q: %w", rev, err)
	}
	return c, nil
}

// Snapshot trả về snapshot cho một revision: WORKING, file:<path>, branch, tag, ID.
func (w *Workspace) Snapshot(rev string) (*domain.Snapshot, error) {
	switch {
	case strings.EqualFold(rev, RevWorking):
		return w.Working()
	case strings.HasPrefix(rev, filePrefix):
		return w.ReadFile(strings.TrimPrefix(rev, filePrefix))
	}
	c, err := w.ResolveCommit(rev)
	if err != nil {
		return nil, err
	}
	return w.CommitSnapshot(c)
}

// Label mô tả revision cho người đọc.
func (w *Workspace) Label(rev string) string {
	switch {
	case strings.EqualFold(rev, RevWorking):
		return "Working copy"
	case strings.HasPrefix(rev, filePrefix):
		return filepath.Base(strings.TrimPrefix(rev, filePrefix))
	}
	if c, err := w.ResolveCommit(rev); err == nil {
		return c.ID.Short() + " “" + firstLine(c.Message) + "”"
	}
	return rev
}

// saveCommit lưu snapshot và tạo commit mới.
func (w *Workspace) saveCommit(s *domain.Snapshot, parents []domain.CommitID, message, author string) (*domain.Commit, error) {
	root, err := w.st.Snapshots().Save(s)
	if err != nil {
		return nil, err
	}
	var parentSnap *domain.Snapshot
	if len(parents) > 0 {
		pc, err := w.st.Commits().Get(parents[0])
		if err != nil {
			return nil, err
		}
		if parentSnap, err = w.CommitSnapshot(pc); err != nil {
			return nil, err
		}
	}
	d, err := diff.Compare(parentSnap, s, nil)
	if err != nil {
		return nil, err
	}
	if author == "" {
		author = w.settings.Author
	}
	c := &domain.Commit{Parents: parents, Root: root, Message: strings.TrimSpace(message), Author: author, Time: w.deps.Clock.Now()}
	c.Stats.Added, c.Stats.Removed, c.Stats.Modified = d.Counts()
	c.Stats.Tables = len(d.Tables)
	c.Stats.Rows = s.RowCount()
	for _, t := range d.Tables {
		c.Tables = append(c.Tables, t.Name)
	}
	c.ID = domain.NewCommitID(c)
	if err := w.st.Commits().Save(c); err != nil {
		return nil, err
	}
	return c, nil
}

// advanceBranch trỏ branch hiện tại tới commit.
func (w *Workspace) advanceBranch(c *domain.Commit) error {
	b, err := w.Branch()
	if err != nil {
		return err
	}
	return w.st.Refs().Set(domain.Ref{Name: b, Kind: domain.BranchRef, Target: c.ID})
}

// writeDB sao lưu rồi ghi snapshot vào file DB.
func (w *Workspace) writeDB(s *domain.Snapshot) (string, error) {
	path := w.DBPath()
	var backup string
	if _, err := os.Stat(path); err == nil && w.deps.Backup != nil {
		var err error
		if backup, err = w.deps.Backup.Backup(path); err != nil {
			return "", fmt.Errorf("sao lưu thất bại: %w", err)
		}
	}
	if err := w.deps.DB.Write(path, s); err != nil {
		return backup, err
	}
	w.invalidate()
	return backup, nil
}

// requireClean báo lỗi nếu file DB khác HEAD.
func (w *Workspace) requireClean() error {
	head, err := w.HeadCommit()
	if err != nil {
		return err
	}
	if head == nil {
		return nil
	}
	hs, err := w.CommitSnapshot(head)
	if err != nil {
		return err
	}
	ws, err := w.Working()
	if err != nil {
		return err
	}
	d, err := diff.Compare(hs, ws, w.diffOptions())
	if err != nil {
		return err
	}
	if !d.Empty() {
		return domain.ErrDirty
	}
	return nil
}

// ancestors trả về tập tổ tiên (gồm cả chính nó) của một commit.
func (w *Workspace) ancestors(id domain.CommitID) (map[domain.CommitID]int, error) {
	dist := map[domain.CommitID]int{id: 0}
	queue := []domain.CommitID{id}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		c, err := w.st.Commits().Get(cur)
		if err != nil {
			return nil, err
		}
		for _, p := range c.Parents {
			if _, ok := dist[p]; !ok {
				dist[p] = dist[cur] + 1
				queue = append(queue, p)
			}
		}
	}
	return dist, nil
}

// MergeBase tìm tổ tiên chung gần nhất của 2 commit.
func (w *Workspace) MergeBase(a, b domain.CommitID) (domain.CommitID, error) {
	da, err := w.ancestors(a)
	if err != nil {
		return "", err
	}
	db, err := w.ancestors(b)
	if err != nil {
		return "", err
	}
	best, bestD := domain.CommitID(""), -1
	for id, d1 := range da {
		if d2, ok := db[id]; ok && (bestD < 0 || d1+d2 < bestD) {
			best, bestD = id, d1+d2
		}
	}
	return best, nil
}

// Relations phát hiện quan hệ giữa các bảng (cache theo file DB).
func (w *Workspace) Relations() ([]relation.Relation, error) {
	s, err := w.Working()
	if err != nil {
		if s, err = w.HeadSnapshot(); err != nil {
			return nil, err
		}
	}
	w.mu.Lock()
	fp := w.workFP
	if w.rels != nil && w.relsFP == fp && fp != "" {
		r := w.rels
		w.mu.Unlock()
		return r, nil
	}
	w.mu.Unlock()
	rels := relation.Detect(s, w.settings, relation.DefaultInferrers()...)
	w.mu.Lock()
	w.rels, w.relsFP = rels, fp
	w.mu.Unlock()
	return rels, nil
}

// Analyzer tạo bộ phân tích ảnh hưởng cho thay đổi old → new.
func (w *Workspace) Analyzer(old, new *domain.Snapshot) (*relation.Analyzer, error) {
	rels, err := w.Relations()
	if err != nil {
		return nil, err
	}
	return relation.NewAnalyzer(old, new, rels), nil
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

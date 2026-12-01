package usecase

import (
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/duongnhatkhoa04/difflikegit/internal/domain"
	"github.com/duongnhatkhoa04/difflikegit/internal/domain/diff"
	"github.com/duongnhatkhoa04/difflikegit/internal/domain/relation"
)

// ---------------- Cấu hình ----------------

// SettingsService: đọc/sửa cấu hình repo (khoá, bảng/cột bỏ qua, quan hệ).
type SettingsService struct{ ws *Workspace }

// Get trả về cấu hình hiện tại.
func (s *SettingsService) Get() domain.Settings { return s.ws.Settings() }

// Update lưu cấu hình mới; đường dẫn DB không được đổi qua đây.
func (s *SettingsService) Update(n domain.Settings) error {
	n.Database = s.ws.settings.Database
	if n.BackupKeep <= 0 {
		n.BackupKeep = s.ws.settings.BackupKeep
	}
	if err := s.ws.st.Settings().Save(&n); err != nil {
		return err
	}
	*s.ws.settings = n
	s.ws.invalidate()
	return nil
}

// Relations trả về quan hệ đã phát hiện (gồm cả quan hệ bị tắt).
func (s *SettingsService) Relations() ([]relation.Relation, error) { return s.ws.Relations() }

// SetRelation bật/tắt hoặc thêm quan hệ thủ công.
func (s *SettingsService) SetRelation(rule domain.RelationRule) error {
	n := s.ws.Settings()
	var rules []domain.RelationRule
	for _, r := range n.Relations {
		if r.ID() != rule.ID() {
			rules = append(rules, r)
		}
	}
	n.Relations = append(rules, rule)
	return s.Update(n)
}

// RemoveRelationRule xoá cấu hình thủ công của một quan hệ (trở về mặc định).
func (s *SettingsService) RemoveRelationRule(id string) error {
	n := s.ws.Settings()
	var rules []domain.RelationRule
	for _, r := range n.Relations {
		if r.ID() != id {
			rules = append(rules, r)
		}
	}
	n.Relations = rules
	return s.Update(n)
}

// ---------------- Xuất dữ liệu ----------------

// ExportService: xuất snapshot ra file .db hoặc diff ra SQL patch.
type ExportService struct{ ws *Workspace }

// ExportDB ghi nội dung của revision ra file .db mới.
func (e *ExportService) ExportDB(rev, out string) error {
	if strings.EqualFold(out, e.ws.DBPath()) {
		return fmt.Errorf("không được xuất đè lên file DB đang theo dõi (dùng restore)")
	}
	s, err := e.ws.Snapshot(rev)
	if err != nil {
		return err
	}
	return e.ws.deps.DB.Write(out, s)
}

// ExportSQL ghi SQL patch biến `from` thành `to`.
func (e *ExportService) ExportSQL(w io.Writer, from, to string) error {
	d, err := (&HistoryService{ws: e.ws}).compare(from, to)
	if err != nil {
		return err
	}
	return diff.WriteSQLPatch(w, d)
}

// ---------------- So sánh 2 file (không cần repo) ----------------

type fileCache struct {
	mu    sync.Mutex
	items map[string]fileSnap
}

var compareCache = &fileCache{items: map[string]fileSnap{}}

// CompareService so sánh 2 file .db bất kỳ.
type CompareService struct {
	deps  Deps
	cache *fileCache
}

func (c *CompareService) read(path string) (*domain.Snapshot, error) {
	fp, err := c.deps.DB.Fingerprint(path)
	if err != nil {
		return nil, fmt.Errorf("không đọc được %s: %w", path, err)
	}
	c.cache.mu.Lock()
	if it, ok := c.cache.items[path]; ok && it.fp == fp {
		c.cache.mu.Unlock()
		return it.snap, nil
	}
	c.cache.mu.Unlock()
	s, err := c.deps.DB.Read(path, domain.DefaultKeyResolver(nil))
	if err != nil {
		return nil, err
	}
	c.cache.mu.Lock()
	if len(c.cache.items) > 6 {
		c.cache.items = map[string]fileSnap{}
	}
	c.cache.items[path] = fileSnap{fp: fp, snap: s}
	c.cache.mu.Unlock()
	return s, nil
}

func (c *CompareService) compare(a, b string) (*diff.Result, error) {
	sa, err := c.read(a)
	if err != nil {
		return nil, err
	}
	sb, err := c.read(b)
	if err != nil {
		return nil, err
	}
	return diff.Compare(sa, sb, nil)
}

// Files so sánh 2 file và trả về tóm tắt.
func (c *CompareService) Files(a, b string, withImpact bool) (*DiffView, error) {
	d, err := c.compare(a, b)
	if err != nil {
		return nil, err
	}
	v := newDiffView(d, filePrefix+a, filePrefix+b, a, b)
	if withImpact {
		an := relation.NewAnalyzer(d.A, d.B, relation.Detect(d.B, nil, relation.DefaultInferrers()...))
		if v.Impact, err = an.DiffImpact(d, 200); err != nil {
			return nil, err
		}
	}
	return v, nil
}

// Rows trả về trang dòng thay đổi của một bảng giữa 2 file.
func (c *CompareService) Rows(a, b string, q RowQuery) (*RowPage, error) {
	d, err := c.compare(a, b)
	if err != nil {
		return nil, err
	}
	an := relation.NewAnalyzer(d.A, d.B, relation.Detect(d.B, nil, relation.DefaultInferrers()...))
	return buildRowPage(d, q, an)
}

// SQL xuất patch giữa 2 file.
func (c *CompareService) SQL(w io.Writer, a, b string) error {
	d, err := c.compare(a, b)
	if err != nil {
		return err
	}
	return diff.WriteSQLPatch(w, d)
}

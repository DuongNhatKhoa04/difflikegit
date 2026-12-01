package usecase

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/duongnhatkhoa04/difflikegit/internal/domain"
)

// App là facade mà tầng giao diện (CLI / Web) sử dụng. Nó giữ repo đang mở và
// cung cấp các service theo từng nhóm nghiệp vụ (Single Responsibility).
type App struct {
	deps Deps
	mu   sync.RWMutex
	ws   *Workspace
}

// NewApp tạo App với các phụ thuộc hạ tầng.
func NewApp(deps Deps) *App {
	if deps.Clock == nil {
		deps.Clock = SystemClock{}
	}
	return &App{deps: deps}
}

// Init tạo repo cạnh file DB và commit snapshot đầu tiên.
func (a *App) Init(dbPath, author string) (*domain.Commit, error) {
	abs, err := filepath.Abs(dbPath)
	if err != nil {
		return nil, err
	}
	if st, err := os.Stat(abs); err != nil || st.IsDir() {
		return nil, fmt.Errorf("không tìm thấy file DB %s", dbPath)
	}
	dir := filepath.Dir(abs)
	if author == "" {
		author = defaultAuthor()
	}
	st, err := a.deps.Storage.Init(dir, domain.NewSettings(filepath.Base(abs), author))
	if err != nil {
		return nil, err
	}
	ws, err := newWorkspace(a.deps, st)
	if err != nil {
		return nil, err
	}
	a.setWorkspace(ws)
	snap, err := ws.Working()
	if err != nil {
		return nil, err
	}
	c, err := ws.saveCommit(snap, nil, "Snapshot ban đầu", author)
	if err != nil {
		return nil, err
	}
	return c, ws.advanceBranch(c)
}

// Open mở repo chứa thư mục/file `start` (tìm ngược lên thư mục cha).
func (a *App) Open(start string) error {
	abs, err := filepath.Abs(start)
	if err != nil {
		return err
	}
	if fi, err := os.Stat(abs); err == nil && !fi.IsDir() {
		abs = filepath.Dir(abs)
	}
	dir, err := a.deps.Storage.Find(abs)
	if err != nil {
		return err
	}
	st, err := a.deps.Storage.Open(dir)
	if err != nil {
		return err
	}
	ws, err := newWorkspace(a.deps, st)
	if err != nil {
		st.Close()
		return err
	}
	a.setWorkspace(ws)
	return nil
}

func (a *App) setWorkspace(ws *Workspace) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ws != nil {
		a.ws.st.Close()
	}
	a.ws = ws
}

// Close đóng repo.
func (a *App) Close() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ws == nil {
		return nil
	}
	err := a.ws.st.Close()
	a.ws = nil
	return err
}

// Workspace trả về repo đang mở.
func (a *App) Workspace() (*Workspace, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.ws == nil {
		return nil, domain.ErrNotRepository
	}
	return a.ws, nil
}

// Opened cho biết đã mở repo chưa.
func (a *App) Opened() bool {
	_, err := a.Workspace()
	return err == nil
}

// Changes trả về service thay đổi/commit.
func (a *App) Changes() (*ChangesService, error) {
	ws, err := a.Workspace()
	return &ChangesService{ws: ws}, err
}

// History trả về service lịch sử.
func (a *App) History() (*HistoryService, error) {
	ws, err := a.Workspace()
	return &HistoryService{ws: ws}, err
}

// Branches trả về service branch/tag.
func (a *App) Branches() (*BranchService, error) {
	ws, err := a.Workspace()
	return &BranchService{ws: ws}, err
}

// Merges trả về service merge.
func (a *App) Merges() (*MergeService, error) {
	ws, err := a.Workspace()
	return &MergeService{ws: ws}, err
}

// SettingsSvc trả về service cấu hình.
func (a *App) SettingsSvc() (*SettingsService, error) {
	ws, err := a.Workspace()
	return &SettingsService{ws: ws}, err
}

// Exports trả về service xuất dữ liệu.
func (a *App) Exports() (*ExportService, error) {
	ws, err := a.Workspace()
	return &ExportService{ws: ws}, err
}

// Compare trả về service so sánh 2 file (không cần repo).
func (a *App) Compare() *CompareService {
	return &CompareService{deps: a.deps, cache: compareCache}
}

func defaultAuthor() string {
	for _, k := range []string{"DBGIT_AUTHOR", "USERNAME", "USER"} {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return "dbgit"
}

// IsNotRepo kiểm tra lỗi chưa có repo.
func IsNotRepo(err error) bool { return errors.Is(err, domain.ErrNotRepository) }

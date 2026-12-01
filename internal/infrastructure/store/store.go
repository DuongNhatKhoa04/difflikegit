// Package store hiện thực kho lưu trữ của repo dbgit trong thư mục `.dbgit`:
//
//	.dbgit/repo.db      SQLite chứa object (dòng, cây bảng, snapshot), commit, ref
//	.dbgit/config.json  cấu hình (khoá, bảng/cột bỏ qua, quan hệ)
//	.dbgit/MERGE.json   trạng thái merge dở dang
//	.dbgit/backup/      bản sao lưu file DB trước mỗi lần ghi
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/duongnhatkhoa04/difflikegit/internal/domain"
	"github.com/duongnhatkhoa04/difflikegit/internal/infrastructure/sqlitedb"
	"github.com/duongnhatkhoa04/difflikegit/internal/usecase"
)

// DirName là tên thư mục repo.
const DirName = ".dbgit"

const schema = `
CREATE TABLE IF NOT EXISTS objects (hash BLOB PRIMARY KEY, kind INTEGER NOT NULL, data BLOB NOT NULL) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS commits (id TEXT PRIMARY KEY, data TEXT NOT NULL, time INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS refs (name TEXT PRIMARY KEY, target TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS meta (k TEXT PRIMARY KEY, v TEXT NOT NULL);
`

// Factory hiện thực usecase.StorageFactory.
type Factory struct{}

// NewFactory tạo factory.
func NewFactory() *Factory { return &Factory{} }

// Find đi ngược từ start lên thư mục cha để tìm `.dbgit/repo.db`.
func (Factory) Find(start string) (string, error) {
	dir := start
	for {
		if _, err := os.Stat(filepath.Join(dir, DirName, "repo.db")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", domain.ErrNotRepository
		}
		dir = parent
	}
}

// Init tạo repo mới.
func (f Factory) Init(dir string, settings *domain.Settings) (usecase.Storage, error) {
	if _, err := os.Stat(filepath.Join(dir, DirName, "repo.db")); err == nil {
		return nil, domain.ErrAlreadyRepo
	}
	if err := os.MkdirAll(filepath.Join(dir, DirName), 0o755); err != nil {
		return nil, err
	}
	st, err := open(dir)
	if err != nil {
		return nil, err
	}
	if err := st.Settings().Save(settings); err != nil {
		st.Close()
		return nil, err
	}
	if err := st.Refs().SetHead(domain.DefaultBranch); err != nil {
		st.Close()
		return nil, err
	}
	_ = os.WriteFile(filepath.Join(dir, DirName, ".gitignore"), []byte("*\n"), 0o644)
	return st, nil
}

// Open mở repo đã có.
func (Factory) Open(dir string) (usecase.Storage, error) {
	if _, err := os.Stat(filepath.Join(dir, DirName, "repo.db")); err != nil {
		return nil, domain.ErrNotRepository
	}
	return open(dir)
}

// Storage gom các repository dùng chung một kết nối SQLite.
type Storage struct {
	dir       string
	db        *sql.DB
	snapshots *SnapshotStore
	commits   *CommitRepo
	refs      *RefRepo
	merge     *MergeFile
	settings  *SettingsFile
}

func open(dir string) (*Storage, error) {
	db, err := sqlitedb.Open(filepath.Join(dir, DirName, "repo.db"), false)
	if err != nil {
		return nil, err
	}
	for _, p := range []string{"PRAGMA journal_mode=WAL", "PRAGMA synchronous=NORMAL"} {
		if _, err := db.Exec(p); err != nil {
			db.Close()
			return nil, fmt.Errorf("mở repo: %w", err)
		}
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	meta := filepath.Join(dir, DirName)
	return &Storage{
		dir:       dir,
		db:        db,
		snapshots: &SnapshotStore{db: db},
		commits:   &CommitRepo{db: db},
		refs:      &RefRepo{db: db},
		merge:     &MergeFile{path: filepath.Join(meta, "MERGE.json")},
		settings:  &SettingsFile{path: filepath.Join(meta, "config.json")},
	}, nil
}

func (s *Storage) Dir() string                              { return s.dir }
func (s *Storage) Snapshots() usecase.SnapshotStore         { return s.snapshots }
func (s *Storage) Commits() usecase.CommitRepository        { return s.commits }
func (s *Storage) Refs() usecase.RefRepository              { return s.refs }
func (s *Storage) MergeState() usecase.MergeStateRepository { return s.merge }
func (s *Storage) Settings() usecase.SettingsRepository     { return s.settings }

// Close đóng kết nối.
func (s *Storage) Close() error {
	_, _ = s.db.Exec("PRAGMA wal_checkpoint(TRUNCATE)")
	return s.db.Close()
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrNotFound
	}
	return err
}

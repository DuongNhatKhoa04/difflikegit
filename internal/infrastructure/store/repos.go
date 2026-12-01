package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/duongnhatkhoa04/difflikegit/internal/domain"
	"github.com/duongnhatkhoa04/difflikegit/internal/usecase"
)

// ---------------- Commit ----------------

// CommitRepo lưu commit dạng JSON.
type CommitRepo struct{ db *sql.DB }

type commitDoc struct {
	*domain.Commit
	Root string `json:"root"`
}

// Save lưu commit.
func (r *CommitRepo) Save(c *domain.Commit) error {
	data, err := json.Marshal(commitDoc{Commit: c, Root: c.Root.Hex()})
	if err != nil {
		return err
	}
	_, err = r.db.Exec(`INSERT OR REPLACE INTO commits(id, data, time) VALUES (?, ?, ?)`, string(c.ID), string(data), c.Time.UnixNano())
	return err
}

// Get lấy commit theo ID đầy đủ.
func (r *CommitRepo) Get(id domain.CommitID) (*domain.Commit, error) {
	var data string
	if err := r.db.QueryRow(`SELECT data FROM commits WHERE id = ?`, string(id)).Scan(&data); err != nil {
		return nil, fmt.Errorf("commit %s: %w", id.Short(), notFound(err))
	}
	return decodeCommit(data)
}

// FindByPrefix tìm commit theo tiền tố ID (tối thiểu 4 ký tự, phải duy nhất).
func (r *CommitRepo) FindByPrefix(prefix string) (*domain.Commit, error) {
	prefix = strings.ToLower(strings.TrimSpace(prefix))
	if len(prefix) < 4 {
		return nil, domain.ErrNotFound
	}
	rows, err := r.db.Query(`SELECT data FROM commits WHERE id >= ? AND id < ? LIMIT 2`, prefix, prefix+"\xff")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var found []string
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return nil, err
		}
		found = append(found, d)
	}
	switch len(found) {
	case 0:
		return nil, domain.ErrNotFound
	case 1:
		return decodeCommit(found[0])
	}
	return nil, fmt.Errorf("tiền tố %q trùng nhiều commit", prefix)
}

func decodeCommit(data string) (*domain.Commit, error) {
	var d commitDoc
	d.Commit = &domain.Commit{}
	if err := json.Unmarshal([]byte(data), &d); err != nil {
		return nil, err
	}
	h, err := parseHash(d.Root)
	if err != nil {
		return nil, err
	}
	d.Commit.Root = h
	return d.Commit, nil
}

// ---------------- Ref ----------------

// RefRepo lưu branch/tag/HEAD.
type RefRepo struct{ db *sql.DB }

// Head trả về branch hiện tại.
func (r *RefRepo) Head() (string, error) {
	var v string
	err := r.db.QueryRow(`SELECT v FROM meta WHERE k = 'HEAD'`).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.DefaultBranch, nil
	}
	return v, err
}

// SetHead đổi branch hiện tại.
func (r *RefRepo) SetHead(branch string) error {
	_, err := r.db.Exec(`INSERT OR REPLACE INTO meta(k, v) VALUES ('HEAD', ?)`, branch)
	return err
}

// Get lấy ref.
func (r *RefRepo) Get(kind domain.RefKind, name string) (domain.Ref, error) {
	var t string
	err := r.db.QueryRow(`SELECT target FROM refs WHERE name = ?`, string(kind)+"/"+name).Scan(&t)
	if err != nil {
		return domain.Ref{}, notFound(err)
	}
	return domain.Ref{Name: name, Kind: kind, Target: domain.CommitID(t)}, nil
}

// Set tạo/cập nhật ref.
func (r *RefRepo) Set(ref domain.Ref) error {
	_, err := r.db.Exec(`INSERT OR REPLACE INTO refs(name, target) VALUES (?, ?)`, ref.FullName(), string(ref.Target))
	return err
}

// Delete xoá ref.
func (r *RefRepo) Delete(kind domain.RefKind, name string) error {
	res, err := r.db.Exec(`DELETE FROM refs WHERE name = ?`, string(kind)+"/"+name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%s: %w", name, domain.ErrNotFound)
	}
	return nil
}

// List liệt kê ref theo loại.
func (r *RefRepo) List(kind domain.RefKind) ([]domain.Ref, error) {
	rows, err := r.db.Query(`SELECT name, target FROM refs WHERE name LIKE ? ORDER BY name`, string(kind)+"/%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Ref
	for rows.Next() {
		var n, t string
		if err := rows.Scan(&n, &t); err != nil {
			return nil, err
		}
		out = append(out, domain.Ref{Name: strings.TrimPrefix(n, string(kind)+"/"), Kind: kind, Target: domain.CommitID(t)})
	}
	return out, rows.Err()
}

// ---------------- File JSON ----------------

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// SettingsFile lưu cấu hình ở config.json.
type SettingsFile struct{ path string }

// Load đọc cấu hình.
func (f *SettingsFile) Load() (*domain.Settings, error) {
	data, err := os.ReadFile(f.path)
	if err != nil {
		return nil, err
	}
	s := domain.NewSettings("", "")
	if err := json.Unmarshal(data, s); err != nil {
		return nil, fmt.Errorf("config.json hỏng: %w", err)
	}
	return s, nil
}

// Save ghi cấu hình.
func (f *SettingsFile) Save(s *domain.Settings) error { return writeJSON(f.path, s) }

// MergeFile lưu trạng thái merge ở MERGE.json.
type MergeFile struct{ path string }

// Load đọc trạng thái (nil nếu không có).
func (f *MergeFile) Load() (*usecase.MergeState, error) {
	data, err := os.ReadFile(f.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var s usecase.MergeState
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	if s.Resolutions == nil {
		s.Resolutions = map[string]usecase.StoredResolution{}
	}
	return &s, nil
}

// Save ghi trạng thái.
func (f *MergeFile) Save(s *usecase.MergeState) error { return writeJSON(f.path, s) }

// Clear xoá trạng thái.
func (f *MergeFile) Clear() error {
	if err := os.Remove(f.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

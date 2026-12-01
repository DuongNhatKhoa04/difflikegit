package sqlitedb

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/duongnhatkhoa04/difflikegit/internal/domain"
)

// ErrFileBusy: file DB đang được chương trình khác (vd. phần mềm POS) sử dụng.
var ErrFileBusy = errors.New("file DB đang được chương trình khác mở — hãy đóng phần mềm POS rồi thử lại")

// Write dựng lại toàn bộ DB từ snapshot vào file tạm rồi thay thế file đích.
// Trigger được tạo SAU khi chèn dữ liệu nên không gây xoá dây chuyền.
func (g *Gateway) Write(path string, s *domain.Snapshot) error {
	tmp := path + ".dbgit-tmp"
	_ = os.Remove(tmp)
	_ = os.Remove(tmp + "-journal")
	if err := build(tmp, s); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := releaseWAL(path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("%w (%v)", ErrFileBusy, err)
	}
	for _, suf := range []string{"-wal", "-shm", "-journal"} {
		_ = os.Remove(path + suf)
	}
	return nil
}

// releaseWAL gộp WAL vào file chính; báo lỗi nếu file còn đang được dùng.
func releaseWAL(path string) error {
	st, err := os.Stat(path + "-wal")
	if err != nil || st.Size() == 0 {
		return nil
	}
	db, err := Open(path, false)
	if err != nil {
		return err
	}
	defer db.Close()
	var busy, logN, ckpt int
	if err := db.QueryRow("PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &logN, &ckpt); err != nil {
		return err
	}
	if busy != 0 {
		return ErrFileBusy
	}
	return nil
}

func build(path string, s *domain.Snapshot) (err error) {
	db, err := Open(path, false)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := db.Close(); err == nil {
			err = cerr
		}
	}()
	for _, p := range []string{"PRAGMA journal_mode=OFF", "PRAGMA synchronous=OFF", "PRAGMA foreign_keys=OFF"} {
		if _, err := db.Exec(p); err != nil {
			return err
		}
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	for _, name := range s.TableNames() {
		if err := writeTable(tx, s.Tables[name]); err != nil {
			return fmt.Errorf("ghi bảng %s: %w", name, err)
		}
	}
	if err := writeSeq(tx, s.Seq); err != nil {
		return err
	}
	// index → view → trigger (giữ thứ tự gốc trong từng nhóm)
	for _, typ := range []string{"index", "view", "trigger"} {
		for _, o := range s.Objects {
			if o.Type == typ {
				if _, err := tx.Exec(o.SQL); err != nil {
					return fmt.Errorf("tạo %s %s: %w", o.Type, o.Name, err)
				}
			}
		}
	}
	if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version=%d", s.UserVersion)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	var res string
	if err := db.QueryRow("PRAGMA quick_check").Scan(&res); err != nil {
		return err
	}
	if res != "ok" {
		return fmt.Errorf("kiểm tra toàn vẹn thất bại: %s", res)
	}
	_, err = db.Exec("PRAGMA journal_mode=DELETE")
	return err
}

func writeTable(tx *sql.Tx, t *domain.TableSnap) error {
	m := t.Meta
	if _, err := tx.Exec(m.SQL); err != nil {
		return err
	}
	cols := make([]string, len(m.Columns))
	marks := make([]string, len(m.Columns))
	for i, c := range m.Columns {
		cols[i], marks[i] = quoteIdent(c.Name), "?"
	}
	plain, err := tx.Prepare("INSERT INTO " + quoteIdent(m.Name) + " (" + strings.Join(cols, ",") + ") VALUES (" + strings.Join(marks, ",") + ")")
	if err != nil {
		return err
	}
	defer plain.Close()
	var withID *sql.Stmt
	alias := ""
	if !m.WithoutRowid {
		alias = pickRowidAlias(m)
	}
	if alias != "" {
		if withID, err = tx.Prepare("INSERT INTO " + quoteIdent(m.Name) + " (" + alias + "," + strings.Join(cols, ",") + ") VALUES (?," + strings.Join(marks, ",") + ")"); err != nil {
			return err
		}
		defer withID.Close()
	}
	keys := t.SortedKeys()
	used := map[int64]bool{}
	var later []string
	args := make([]any, len(m.Columns)+1)
	// Lượt 1: dòng giữ được rowid gốc. Lượt 2: dòng không có / trùng rowid.
	for _, k := range keys {
		e := t.Entries[k]
		if withID == nil || !e.HasID || used[e.Rowid] {
			later = append(later, k)
			continue
		}
		r, err := t.RowByHash(e.Hash)
		if err != nil {
			return err
		}
		used[e.Rowid] = true
		args[0] = e.Rowid
		for i, v := range r {
			args[i+1] = v.Any()
		}
		if _, err := withID.Exec(args[:len(r)+1]...); err != nil {
			return err
		}
	}
	sort.Strings(later)
	for _, k := range later {
		r, err := t.RowByHash(t.Entries[k].Hash)
		if err != nil {
			return err
		}
		for i, v := range r {
			args[i] = v.Any()
		}
		if _, err := plain.Exec(args[:len(r)]...); err != nil {
			return err
		}
	}
	return nil
}

func writeSeq(tx *sql.Tx, seq map[string]int64) error {
	if len(seq) == 0 {
		return nil
	}
	var n int
	if err := tx.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name='sqlite_sequence'`).Scan(&n); err != nil || n == 0 {
		return err
	}
	for name, v := range seq {
		res, err := tx.Exec(`UPDATE sqlite_sequence SET seq = MAX(seq, ?) WHERE name = ?`, v, name)
		if err != nil {
			return err
		}
		if c, _ := res.RowsAffected(); c == 0 {
			if _, err := tx.Exec(`INSERT INTO sqlite_sequence(name, seq) VALUES (?, ?)`, name, v); err != nil {
				return err
			}
		}
	}
	return nil
}

// ---------------- Backup ----------------

// FileBackup sao lưu file DB vào <thư mục DB>/.dbgit/backup bằng VACUUM INTO
// (bản sao nhất quán kể cả khi DB đang ở chế độ WAL), giữ tối đa Keep bản.
type FileBackup struct{ Keep int }

// Backup tạo bản sao và trả về đường dẫn.
func (b FileBackup) Backup(path string) (string, error) {
	dir := filepath.Join(filepath.Dir(path), ".dbgit", "backup")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	out := filepath.Join(dir, fmt.Sprintf("%s.%s%s", base, time.Now().Format("2006-01-02T15-04-05.000"), filepath.Ext(path)))
	db, err := Open(path, true)
	if err != nil {
		return "", err
	}
	defer db.Close()
	if _, err := db.Exec("VACUUM INTO ?", out); err != nil {
		return "", err
	}
	b.prune(dir, base)
	return out, nil
}

func (b FileBackup) prune(dir, base string) {
	if b.Keep <= 0 {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var names []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), base+".") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for len(names) > b.Keep {
		_ = os.Remove(filepath.Join(dir, names[0]))
		names = names[1:]
	}
}

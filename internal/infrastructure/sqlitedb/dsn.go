// Package sqlitedb là adapter đọc/ghi file SQLite của người dùng
// (hiện thực usecase.DatabaseGateway và usecase.BackupService).
package sqlitedb

import (
	"database/sql"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"

	_ "modernc.org/sqlite" // driver SQLite thuần Go (không cần CGO)
)

// DSN tạo chuỗi kết nối URI an toàn cho cả Windows lẫn Linux/macOS.
func DSN(path string, params url.Values) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	p := filepath.ToSlash(abs)
	if runtime.GOOS == "windows" && !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	u := url.URL{Scheme: "file", Path: p, RawQuery: params.Encode()}
	if u.RawQuery != "" {
		// _pragma=busy_timeout(5000) cần giữ nguyên dấu ngoặc
		u.RawQuery = strings.NewReplacer("%28", "(", "%29", ")").Replace(u.RawQuery)
	}
	return u.String()
}

// Open mở DB; readOnly=true để chỉ đọc.
func Open(path string, readOnly bool) (*sql.DB, error) {
	q := url.Values{}
	if readOnly {
		q.Set("mode", "ro")
	}
	q.Add("_pragma", "busy_timeout(5000)")
	db, err := sql.Open("sqlite", DSN(path, q))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

func quoteIdent(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

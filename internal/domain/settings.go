package domain

import "strings"

// RelationRule là quan hệ do người dùng khai báo/tắt.
type RelationRule struct {
	From     string   `json:"from"`
	FromCols []string `json:"from_cols"`
	To       string   `json:"to"`
	ToCols   []string `json:"to_cols"`
	Disabled bool     `json:"disabled,omitempty"`
}

// ID là khoá ổn định của quan hệ.
func (r RelationRule) ID() string {
	return strings.ToLower(r.From + "(" + strings.Join(r.FromCols, ",") + ")->" + r.To + "(" + strings.Join(r.ToCols, ",") + ")")
}

// Settings là cấu hình của repo (lưu ở .dbgit/config.json).
type Settings struct {
	Database     string              `json:"database"` // đường dẫn file DB (tương đối với thư mục repo)
	Author       string              `json:"author"`
	KeyOverrides map[string][]string `json:"key_overrides,omitempty"`
	IgnoreTables []string            `json:"ignore_tables,omitempty"`
	IgnoreCols   map[string][]string `json:"ignore_columns,omitempty"`
	Relations    []RelationRule      `json:"relations,omitempty"`
	BackupKeep   int                 `json:"backup_keep"`
}

// NewSettings tạo cấu hình mặc định.
func NewSettings(db, author string) *Settings {
	return &Settings{Database: db, Author: author, BackupKeep: 20}
}

// KeyOverride trả về khoá người dùng chỉ định cho bảng (nếu có).
func (s *Settings) KeyOverride(table string) ([]string, bool) {
	for t, k := range s.KeyOverrides {
		if strings.EqualFold(t, table) {
			return k, true
		}
	}
	return nil, false
}

// TableIgnored cho biết bảng có bị bỏ qua khi so sánh không.
func (s *Settings) TableIgnored(table string) bool {
	for _, t := range s.IgnoreTables {
		if strings.EqualFold(t, table) {
			return true
		}
	}
	return false
}

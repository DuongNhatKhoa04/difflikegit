package domain

import "strings"

// TableInfo là thông tin thô về một bảng dùng để chọn khoá so sánh.
type TableInfo struct {
	Name          string
	Columns       []Column
	UniqueIndexes [][]string // các index UNIQUE (danh sách cột)
	WithoutRowid  bool
}

// KeyStrategy chọn khoá nhận diện dòng cho một bảng (Strategy pattern).
// Trả về ok=false để chuyển cho chiến lược kế tiếp (Chain of Responsibility).
type KeyStrategy interface {
	ResolveKey(info TableInfo) (cols []string, source string, ok bool)
}

// KeyResolver chạy lần lượt các chiến lược cho tới khi có kết quả.
type KeyResolver struct{ chain []KeyStrategy }

// NewKeyResolver tạo resolver với chuỗi chiến lược theo thứ tự ưu tiên.
func NewKeyResolver(chain ...KeyStrategy) *KeyResolver { return &KeyResolver{chain: chain} }

// DefaultKeyResolver: cấu hình người dùng → PRIMARY KEY → UNIQUE NOT NULL → rowid → theo nội dung.
func DefaultKeyResolver(s *Settings) *KeyResolver {
	return NewKeyResolver(ConfigKeyStrategy{Settings: s}, PrimaryKeyStrategy{}, UniqueKeyStrategy{}, RowidKeyStrategy{}, ContentKeyStrategy{})
}

// Resolve trả về khoá và nguồn gốc của khoá.
func (r *KeyResolver) Resolve(info TableInfo) ([]string, string) {
	for _, s := range r.chain {
		if cols, src, ok := s.ResolveKey(info); ok {
			return cols, src
		}
	}
	return nil, "content"
}

// ConfigKeyStrategy dùng khoá do người dùng khai báo.
type ConfigKeyStrategy struct{ Settings *Settings }

func (s ConfigKeyStrategy) ResolveKey(info TableInfo) ([]string, string, bool) {
	if s.Settings == nil {
		return nil, "", false
	}
	cols, ok := s.Settings.KeyOverride(info.Name)
	if !ok {
		return nil, "", false
	}
	if len(cols) == 0 {
		return nil, "config", true // ép so theo nội dung
	}
	if len(cols) == 1 && strings.EqualFold(cols[0], "rowid") && !info.WithoutRowid {
		return nil, "rowid", true
	}
	var out []string
	for _, c := range cols {
		name, found := findCol(info.Columns, c)
		if !found {
			return nil, "", false
		}
		out = append(out, name)
	}
	return out, "config", true
}

// PrimaryKeyStrategy dùng PRIMARY KEY khai báo trong schema.
type PrimaryKeyStrategy struct{}

func (PrimaryKeyStrategy) ResolveKey(info TableInfo) ([]string, string, bool) {
	max := 0
	for _, c := range info.Columns {
		if c.PK > max {
			max = c.PK
		}
	}
	if max == 0 {
		return nil, "", false
	}
	out := make([]string, max)
	for _, c := range info.Columns {
		if c.PK > 0 {
			out[c.PK-1] = c.Name
		}
	}
	return out, "pk", true
}

// UniqueKeyStrategy dùng index UNIQUE có tất cả cột NOT NULL (ưu tiên ít cột).
type UniqueKeyStrategy struct{}

func (UniqueKeyStrategy) ResolveKey(info TableInfo) ([]string, string, bool) {
	var best []string
	for _, idx := range info.UniqueIndexes {
		allNotNull := len(idx) > 0
		for _, c := range idx {
			col, ok := colByName(info.Columns, c)
			if !ok || !col.NotNull {
				allNotNull = false
				break
			}
		}
		if allNotNull && (best == nil || len(idx) < len(best)) {
			best = idx
		}
	}
	if best == nil {
		return nil, "", false
	}
	return best, "unique", true
}

// RowidKeyStrategy: bảng không khai báo khoá nhưng có rowid (mặc định của SQLite)
// → nhận diện dòng theo rowid, nhờ vậy sửa dòng hiện là "sửa" chứ không phải xoá + thêm.
type RowidKeyStrategy struct{}

func (RowidKeyStrategy) ResolveKey(info TableInfo) ([]string, string, bool) {
	if info.WithoutRowid {
		return nil, "", false
	}
	return nil, "rowid", true
}

// ContentKeyStrategy: không có khoá — so theo nội dung cả dòng.
type ContentKeyStrategy struct{}

func (ContentKeyStrategy) ResolveKey(TableInfo) ([]string, string, bool) { return nil, "content", true }

func findCol(cols []Column, name string) (string, bool) {
	c, ok := colByName(cols, name)
	return c.Name, ok
}

func colByName(cols []Column, name string) (Column, bool) {
	for _, c := range cols {
		if strings.EqualFold(c.Name, name) {
			return c, true
		}
	}
	return Column{}, false
}

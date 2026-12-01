package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"
)

// CommitID là mã định danh commit (hex SHA-256).
type CommitID string

// Short trả về 7 ký tự đầu như git.
func (id CommitID) Short() string {
	if len(id) > 7 {
		return string(id[:7])
	}
	return string(id)
}

// Stats là thống kê thay đổi của một commit so với parent đầu tiên.
type Stats struct {
	Added    int `json:"added"`
	Removed  int `json:"removed"`
	Modified int `json:"modified"`
	Tables   int `json:"tables"`
	Rows     int `json:"rows"`
}

// Commit là một phiên bản đã lưu của DB.
type Commit struct {
	ID      CommitID   `json:"id"`
	Parents []CommitID `json:"parents"`
	Root    Hash       `json:"-"`
	Message string     `json:"message"`
	Author  string     `json:"author"`
	Time    time.Time  `json:"time"`
	Stats   Stats      `json:"stats"`
	Tables  []string   `json:"tables"` // các bảng thay đổi
}

// IsMerge cho biết commit có nhiều parent.
func (c *Commit) IsMerge() bool { return len(c.Parents) > 1 }

// RefKind phân loại ref.
type RefKind string

const (
	BranchRef RefKind = "heads"
	TagRef    RefKind = "tags"
)

// Ref trỏ tới một commit.
type Ref struct {
	Name   string   `json:"name"`
	Kind   RefKind  `json:"kind"`
	Target CommitID `json:"target"`
}

// FullName trả về tên đầy đủ, vd "heads/main".
func (r Ref) FullName() string { return string(r.Kind) + "/" + r.Name }

// DefaultBranch là branch được tạo khi init.
const DefaultBranch = "main"

// Lỗi nghiệp vụ dùng chung.
var (
	ErrNotFound      = errors.New("không tìm thấy")
	ErrNotRepository = errors.New("chưa có repo dbgit (chạy `dbgit init <file.db>`)")
	ErrAlreadyRepo   = errors.New("thư mục đã có repo dbgit")
	ErrDirty         = errors.New("DB có thay đổi chưa commit — hãy commit hoặc bỏ thay đổi trước")
	ErrNothingToSave = errors.New("không có thay đổi nào để commit")
	ErrUnresolved    = errors.New("vẫn còn conflict chưa giải quyết")
	ErrNoMerge       = errors.New("không có merge nào đang diễn ra")
	ErrMergeActive   = errors.New("đang có merge dở dang — hãy hoàn tất hoặc huỷ trước")
	ErrInvalidName   = errors.New("tên không hợp lệ")
)

// NewCommitID tính ID nội dung của commit (phụ thuộc root, parent, message, tác giả, thời gian).
func NewCommitID(c *Commit) CommitID {
	var b []byte
	b = append(b, c.Root[:]...)
	for _, p := range c.Parents {
		b = append(b, p...)
		b = append(b, 0)
	}
	b = append(b, c.Message...)
	b = append(b, 0)
	b = append(b, c.Author...)
	b = append(b, 0)
	b = append(b, c.Time.UTC().Format(time.RFC3339Nano)...)
	h := sha256.Sum256(b)
	return CommitID(hex.EncodeToString(h[:]))
}

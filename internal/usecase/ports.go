// Package usecase chứa nghiệp vụ của ứng dụng. Tầng này chỉ phụ thuộc vào domain
// và các interface (port) khai báo dưới đây; hạ tầng cụ thể (SQLite, file system)
// được tiêm vào từ cmd/dbgit (Dependency Inversion).
package usecase

import (
	"time"

	"github.com/duongnhatkhoa04/difflikegit/internal/domain"
)

// DatabaseGateway đọc/ghi file DB của người dùng.
type DatabaseGateway interface {
	// Read đọc toàn bộ DB thành snapshot; keys quyết định khoá nhận diện dòng.
	Read(path string, keys *domain.KeyResolver) (*domain.Snapshot, error)
	// Write ghi snapshot ra file (nguyên tử: ghi file tạm rồi thay thế).
	Write(path string, s *domain.Snapshot) error
	// Fingerprint trả về dấu vết thay đổi (kích thước + thời gian sửa) để cache.
	Fingerprint(path string) (string, error)
}

// BackupService sao lưu file DB trước khi ghi đè.
type BackupService interface {
	Backup(path string) (string, error)
}

// SnapshotStore lưu snapshot theo kiểu content-addressed (mỗi dòng chỉ lưu một lần).
type SnapshotStore interface {
	Save(s *domain.Snapshot) (domain.Hash, error)
	Load(root domain.Hash) (*domain.Snapshot, error)
}

// CommitRepository lưu và tra cứu commit.
type CommitRepository interface {
	Save(c *domain.Commit) error
	Get(id domain.CommitID) (*domain.Commit, error)
	FindByPrefix(prefix string) (*domain.Commit, error)
}

// RefRepository quản lý branch, tag và HEAD.
type RefRepository interface {
	Head() (string, error) // tên branch hiện tại
	SetHead(branch string) error
	Get(kind domain.RefKind, name string) (domain.Ref, error)
	Set(ref domain.Ref) error
	Delete(kind domain.RefKind, name string) error
	List(kind domain.RefKind) ([]domain.Ref, error)
}

// MergeState là trạng thái merge dở dang (để tiếp tục sau khi khởi động lại).
type MergeState struct {
	Ours        domain.CommitID             `json:"ours"`
	Theirs      domain.CommitID             `json:"theirs"`
	Base        domain.CommitID             `json:"base,omitempty"`
	TheirsLabel string                      `json:"theirs_label"`
	Resolutions map[string]StoredResolution `json:"resolutions"`
	Started     time.Time                   `json:"started"`
	Extra       map[string]string           `json:"extra,omitempty"`
}

// StoredResolution là quyết định đã lưu cho một conflict.
type StoredResolution struct {
	Choice string        `json:"choice"`
	Value  *domain.Value `json:"value,omitempty"`
}

// MergeStateRepository lưu trạng thái merge.
type MergeStateRepository interface {
	Save(s *MergeState) error
	Load() (*MergeState, error) // nil, nil nếu không có merge
	Clear() error
}

// SettingsRepository đọc/ghi cấu hình repo.
type SettingsRepository interface {
	Load() (*domain.Settings, error)
	Save(s *domain.Settings) error
}

// Storage gom các repository của một repo dbgit (Abstract Factory).
type Storage interface {
	Dir() string
	Snapshots() SnapshotStore
	Commits() CommitRepository
	Refs() RefRepository
	MergeState() MergeStateRepository
	Settings() SettingsRepository
	Close() error
}

// StorageFactory tạo / mở / tìm repo.
type StorageFactory interface {
	Init(dir string, settings *domain.Settings) (Storage, error)
	Open(dir string) (Storage, error)
	// Find tìm thư mục chứa repo, đi ngược từ start lên thư mục cha.
	Find(start string) (string, error)
}

// Clock cho phép thay thế thời gian khi test.
type Clock interface{ Now() time.Time }

// SystemClock dùng đồng hồ hệ thống.
type SystemClock struct{}

func (SystemClock) Now() time.Time { return time.Now() }

// Deps là các phụ thuộc hạ tầng được tiêm vào usecase.
type Deps struct {
	DB      DatabaseGateway
	Backup  BackupService
	Storage StorageFactory
	Clock   Clock
}

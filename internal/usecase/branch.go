package usecase

import (
	"errors"
	"fmt"
	"regexp"

	"github.com/duongnhatkhoa04/difflikegit/internal/domain"
)

// BranchService: quản lý branch, tag và checkout.
type BranchService struct{ ws *Workspace }

var refNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,99}$`)

func validRefName(name string) error {
	if !refNameRe.MatchString(name) || name == RevHead || name == RevWorking {
		return fmt.Errorf("%w: %q (chỉ dùng chữ, số, . _ - /)", domain.ErrInvalidName, name)
	}
	return nil
}

// BranchView là branch kèm thông tin so với branch hiện tại.
type BranchView struct {
	Name    string         `json:"name"`
	Current bool           `json:"current"`
	Commit  *domain.Commit `json:"commit"`
	Ahead   int            `json:"ahead"`
	Behind  int            `json:"behind"`
}

// List liệt kê branch.
func (b *BranchService) List() ([]BranchView, error) {
	w := b.ws
	cur, err := w.Branch()
	if err != nil {
		return nil, err
	}
	refs, err := w.st.Refs().List(domain.BranchRef)
	if err != nil {
		return nil, err
	}
	head, _ := w.HeadCommit()
	var headAnc map[domain.CommitID]int
	if head != nil {
		if headAnc, err = w.ancestors(head.ID); err != nil {
			return nil, err
		}
	}
	out := []BranchView{}
	hasCur := false
	for _, r := range refs {
		c, err := w.st.Commits().Get(r.Target)
		if err != nil {
			return nil, err
		}
		v := BranchView{Name: r.Name, Current: r.Name == cur, Commit: c}
		hasCur = hasCur || v.Current
		if headAnc != nil && !v.Current {
			anc, err := w.ancestors(c.ID)
			if err != nil {
				return nil, err
			}
			for id := range anc {
				if _, ok := headAnc[id]; !ok {
					v.Ahead++
				}
			}
			for id := range headAnc {
				if _, ok := anc[id]; !ok {
					v.Behind++
				}
			}
		}
		out = append(out, v)
	}
	if !hasCur {
		out = append([]BranchView{{Name: cur, Current: true}}, out...)
	}
	return out, nil
}

// Create tạo branch mới từ một revision (mặc định HEAD).
func (b *BranchService) Create(name, from string) error {
	if err := validRefName(name); err != nil {
		return err
	}
	if _, err := b.ws.st.Refs().Get(domain.BranchRef, name); err == nil {
		return fmt.Errorf("branch %q đã tồn tại", name)
	}
	c, err := b.ws.ResolveCommit(from)
	if err != nil {
		return err
	}
	return b.ws.st.Refs().Set(domain.Ref{Name: name, Kind: domain.BranchRef, Target: c.ID})
}

// Delete xoá branch (không xoá được branch hiện tại).
func (b *BranchService) Delete(name string) error {
	cur, err := b.ws.Branch()
	if err != nil {
		return err
	}
	if name == cur {
		return fmt.Errorf("không thể xoá branch đang dùng")
	}
	return b.ws.st.Refs().Delete(domain.BranchRef, name)
}

// Checkout chuyển sang branch khác và ghi nội dung của nó vào file DB.
// Trả về đường dẫn file backup.
func (b *BranchService) Checkout(name string, force bool) (string, error) {
	w := b.ws
	if ms, _ := w.st.MergeState().Load(); ms != nil {
		return "", domain.ErrMergeActive
	}
	ref, err := w.st.Refs().Get(domain.BranchRef, name)
	if err != nil {
		return "", fmt.Errorf("branch %q: %w", name, err)
	}
	if !force {
		if err := w.requireClean(); err != nil {
			return "", err
		}
	}
	c, err := w.st.Commits().Get(ref.Target)
	if err != nil {
		return "", err
	}
	s, err := w.CommitSnapshot(c)
	if err != nil {
		return "", err
	}
	backup, err := w.writeDB(s)
	if err != nil {
		return backup, err
	}
	return backup, w.st.Refs().SetHead(name)
}

// Tags liệt kê tag.
func (b *BranchService) Tags() ([]domain.Ref, error) { return b.ws.st.Refs().List(domain.TagRef) }

// Tag gắn tag cho revision.
func (b *BranchService) Tag(name, rev string) error {
	if err := validRefName(name); err != nil {
		return err
	}
	if _, err := b.ws.st.Refs().Get(domain.TagRef, name); err == nil {
		return fmt.Errorf("tag %q đã tồn tại", name)
	} else if !errors.Is(err, domain.ErrNotFound) {
		return err
	}
	c, err := b.ws.ResolveCommit(rev)
	if err != nil {
		return err
	}
	return b.ws.st.Refs().Set(domain.Ref{Name: name, Kind: domain.TagRef, Target: c.ID})
}

// DeleteTag xoá tag.
func (b *BranchService) DeleteTag(name string) error {
	return b.ws.st.Refs().Delete(domain.TagRef, name)
}

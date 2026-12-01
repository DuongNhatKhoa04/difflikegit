package usecase

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/duongnhatkhoa04/difflikegit/internal/domain"
	"github.com/duongnhatkhoa04/difflikegit/internal/domain/diff"
	"github.com/duongnhatkhoa04/difflikegit/internal/domain/patch"
	"github.com/duongnhatkhoa04/difflikegit/internal/domain/relation"
)

// PickItem là một thay đổi người dùng chọn lấy từ file B (ID = id dòng từ RowView).
type PickItem struct {
	Table  string   `json:"table"`
	ID     string   `json:"id,omitempty"`
	Col    string   `json:"col,omitempty"`
	Paths  []string `json:"paths,omitempty"`
	Except []string `json:"except,omitempty"` // id các dòng bỏ ra khi chọn cả bảng
}

// PickResult là kết quả xem trước / áp dụng.
type PickResult struct {
	Report patch.Report `json:"report"`
	Diff   *DiffView    `json:"diff"`             // A trước → A sau khi áp
	Backup string       `json:"backup,omitempty"` // bản sao lưu của A (khi ghi đè A)
	Output string       `json:"output,omitempty"` // file đã ghi
}

func (c *CompareService) build(a, b string, items []PickItem) (*diff.Result, *domain.Snapshot, patch.Report, error) {
	if len(items) == 0 {
		return nil, nil, patch.Report{}, fmt.Errorf("chưa chọn thay đổi nào")
	}
	d, err := c.compare(a, b)
	if err != nil {
		return nil, nil, patch.Report{}, err
	}
	pi := make([]patch.Item, 0, len(items))
	for _, it := range items {
		x := patch.Item{Table: it.Table, Col: it.Col, Paths: it.Paths}
		for _, id := range it.Except {
			k, err := DecodeRowID(id)
			if err != nil {
				return nil, nil, patch.Report{}, err
			}
			x.Except = append(x.Except, k)
		}
		if it.ID != "" {
			if x.Key, err = DecodeRowID(it.ID); err != nil {
				return nil, nil, patch.Report{}, err
			}
		}
		pi = append(pi, x)
	}
	out, rep, err := patch.Apply(d, pi)
	return d, out, rep, err
}

// Preview cho xem A sẽ thay đổi thế nào (kèm phân tích ảnh hưởng) mà chưa ghi gì.
func (c *CompareService) Preview(a, b string, items []PickItem) (*PickResult, error) {
	d, out, rep, err := c.build(a, b, items)
	if err != nil {
		return nil, err
	}
	pd, err := diff.Compare(d.A, out, nil)
	if err != nil {
		return nil, err
	}
	v := newDiffView(pd, filePrefix+a, "", a, "A sau khi áp")
	an := relation.NewAnalyzer(d.A, out, relation.Detect(out, nil, relation.DefaultInferrers()...))
	if v.Impact, err = an.DiffImpact(pd, 200); err != nil {
		return nil, err
	}
	return &PickResult{Report: rep, Diff: v}, nil
}

// Apply ghi kết quả: output rỗng = ghi đè A (sao lưu trước), ngược lại ghi ra file mới.
func (c *CompareService) Apply(a, b string, items []PickItem, output string) (*PickResult, error) {
	_, out, rep, err := c.build(a, b, items)
	if err != nil {
		return nil, err
	}
	res := &PickResult{Report: rep}
	target := a
	if strings.TrimSpace(output) != "" {
		target = output
		if same(target, a) || same(target, b) {
			return nil, fmt.Errorf("file mới phải khác file A và B")
		}
		if _, err := os.Stat(target); err == nil {
			return nil, fmt.Errorf("file %s đã tồn tại", target)
		}
	} else if c.deps.Backup != nil {
		if res.Backup, err = c.deps.Backup.Backup(a); err != nil {
			return nil, fmt.Errorf("sao lưu thất bại: %w", err)
		}
	}
	if err := c.deps.DB.Write(target, out); err != nil {
		return res, err
	}
	res.Output = target
	return res, nil
}

func same(x, y string) bool {
	ax, err1 := filepath.Abs(x)
	ay, err2 := filepath.Abs(y)
	return err1 == nil && err2 == nil && strings.EqualFold(ax, ay)
}

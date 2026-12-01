// Package patch áp một phần các thay đổi giữa 2 snapshot: lấy A làm gốc rồi chọn lấy
// những thay đổi mong muốn từ B (cả bảng / từng dòng / từng ô / từng trường JSON).
package patch

import (
	"fmt"
	"strings"

	"github.com/duongnhatkhoa04/difflikegit/internal/domain"
	"github.com/duongnhatkhoa04/difflikegit/internal/domain/diff"
	"github.com/duongnhatkhoa04/difflikegit/internal/domain/jsonx"
)

// Item là một lựa chọn. Độ chi tiết tuỳ theo trường nào được điền:
//   - chỉ Table: mọi thay đổi của bảng (kể cả cấu trúc, thêm/xoá bảng)
//   - Table+Key: cả dòng (thêm / xoá / sửa)
//   - Table+Key+Col: một ô của dòng bị sửa
//   - Table+Key+Col+Paths: chỉ các trường JSON (theo đường dẫn của diff) trong ô đó
type Item struct {
	Table string   `json:"table"`
	Key   string   `json:"key,omitempty"` // khoá nội bộ (đã giải mã)
	Col   string   `json:"col,omitempty"`
	Paths []string `json:"paths,omitempty"`
	// Except (chỉ khi Key rỗng): lấy mọi thay đổi dòng của bảng TRỪ các dòng này.
	Except []string `json:"except,omitempty"`
}

// Report thống kê những gì đã áp.
type Report struct {
	Tables   int `json:"tables"`
	Added    int `json:"added"`
	Removed  int `json:"removed"`
	Modified int `json:"modified"`
}

// Apply dựng snapshot = A + các thay đổi được chọn từ B (d phải là diff A → B).
func Apply(d *diff.Result, items []Item) (*domain.Snapshot, Report, error) {
	var rep Report
	out := clone(d.A)
	byTable := map[string][]Item{}
	var order []string
	for _, it := range items {
		td := d.Table(it.Table)
		if td == nil {
			return nil, rep, fmt.Errorf("bảng %q không có thay đổi", it.Table)
		}
		if _, ok := byTable[td.Name]; !ok {
			order = append(order, td.Name)
		}
		byTable[td.Name] = append(byTable[td.Name], it)
	}
	for _, name := range order {
		td := d.Table(name)
		touched, err := applyTable(d, td, byTable[name], out, &rep)
		if err != nil {
			return nil, rep, fmt.Errorf("bảng %s: %w", name, err)
		}
		if touched {
			rep.Tables++
		}
	}
	return out, rep, nil
}

func clone(s *domain.Snapshot) *domain.Snapshot {
	out := domain.NewSnapshot()
	for k, v := range s.Tables {
		out.Tables[k] = v
	}
	out.Objects = append(out.Objects, s.Objects...)
	out.UserVersion = s.UserVersion
	for k, v := range s.Seq {
		out.Seq[k] = v
	}
	return out
}

// writable trả về bản sao có thể sửa của bảng trong kết quả (copy-on-write).
func writable(out *domain.Snapshot, name string, copied map[string]bool) *domain.TableSnap {
	t := out.Tables[name]
	if copied[name] {
		return t
	}
	nt := domain.NewTableSnap(t.Meta)
	nt.Loader = t.Loader
	for k, e := range t.Entries {
		nt.Entries[k] = e
	}
	for h, r := range t.Rows {
		nt.Rows[h] = r
	}
	out.Tables[name] = nt
	copied[name] = true
	return nt
}

func applyTable(d *diff.Result, td *diff.Table, items []Item, out *domain.Snapshot, rep *Report) (bool, error) {
	ta, tb := d.A.Tables[td.Name], d.B.Tables[td.Name]
	// "cả bảng trừ một số dòng" → đổi thành danh sách dòng cụ thể
	var expanded []Item
	for _, it := range items {
		if it.Key != "" || len(it.Except) == 0 {
			expanded = append(expanded, it)
			continue
		}
		skip := map[string]bool{}
		for _, k := range it.Except {
			skip[k] = true
		}
		for _, keys := range [][]string{td.AddKeys, td.DelKeys, td.ModKeys} {
			for _, k := range keys {
				if !skip[k] {
					expanded = append(expanded, Item{Table: td.Name, Key: k})
				}
			}
		}
	}
	items = expanded
	for _, it := range items {
		if it.Key == "" { // cả bảng → lấy nguyên bảng của B
			if tb == nil {
				delete(out.Tables, td.Name)
				dropObjects(out, td.Name)
			} else {
				out.Tables[td.Name] = tb
				copyObjects(out, d.B, td.Name)
				if v, ok := d.B.Seq[td.Name]; ok && v > out.Seq[td.Name] {
					out.Seq[td.Name] = v
				}
			}
			rep.Added += td.Added
			rep.Removed += td.Removed
			rep.Modified += td.Modified
			return true, nil
		}
	}
	if ta == nil || tb == nil || td.SchemaChanged {
		return false, fmt.Errorf("cấu trúc bảng thay đổi — chỉ có thể lấy cả bảng")
	}
	kind := map[string]string{}
	for _, k := range td.AddKeys {
		kind[k] = "add"
	}
	for _, k := range td.DelKeys {
		kind[k] = "del"
	}
	for _, k := range td.ModKeys {
		kind[k] = "mod"
	}
	// gom lựa chọn theo dòng
	type colSel struct {
		whole bool     // lấy cả ô
		paths []string // hoặc chỉ các trường JSON này
	}
	type rowSel struct {
		all  bool
		cols map[string]*colSel
	}
	rows := map[string]*rowSel{}
	var keys []string
	for _, it := range items {
		if _, ok := kind[it.Key]; !ok {
			return false, fmt.Errorf("dòng %s không có thay đổi", domain.KeyLabel(it.Key, td.Meta().ContentKeyed()))
		}
		rs := rows[it.Key]
		if rs == nil {
			rs = &rowSel{cols: map[string]*colSel{}}
			rows[it.Key] = rs
			keys = append(keys, it.Key)
		}
		if it.Col == "" {
			rs.all = true
			continue
		}
		cs := rs.cols[it.Col]
		if cs == nil {
			cs = &colSel{}
			rs.cols[it.Col] = cs
		}
		if len(it.Paths) == 0 {
			cs.whole = true
		} else {
			cs.paths = append(cs.paths, it.Paths...)
		}
	}
	copied := map[string]bool{}
	t := writable(out, td.Name, copied)
	for _, k := range keys {
		rs := rows[k]
		switch kind[k] {
		case "add":
			e := tb.Entries[k]
			r, err := tb.RowByHash(e.Hash)
			if err != nil {
				return false, err
			}
			t.Rows[e.Hash] = r
			t.Entries[k] = e
			rep.Added++
		case "del":
			delete(t.Entries, k)
			rep.Removed++
		case "mod":
			ra, _, err := ta.Row(k)
			if err != nil {
				return false, err
			}
			rb, _, err := tb.Row(k)
			if err != nil {
				return false, err
			}
			res := rb
			if !rs.all {
				res = append(domain.Row{}, ra...)
				for col, cs := range rs.cols {
					i := ta.Meta.ColIndex(col)
					if i < 0 {
						return false, fmt.Errorf("không có cột %s", col)
					}
					if cs.whole {
						res[i] = rb[i]
						continue
					}
					paths := cs.paths
					if ra[i].K != domain.Text || rb[i].K != domain.Text {
						return false, fmt.Errorf("cột %s không phải JSON", col)
					}
					v, ok := jsonx.Pick(ra[i].S, rb[i].S, paths)
					if !ok {
						return false, fmt.Errorf("cột %s không phải JSON hợp lệ", col)
					}
					res[i] = domain.TextV(v)
				}
			}
			h := domain.HashBytes(domain.EncodeRow(res))
			old := t.Entries[k]
			t.Rows[h] = res
			t.Entries[k] = domain.Entry{Hash: h, Rowid: old.Rowid, HasID: old.HasID}
			rep.Modified++
		}
	}
	if v, ok := d.B.Seq[td.Name]; ok && v > out.Seq[td.Name] && rep.Added > 0 {
		out.Seq[td.Name] = v
	}
	return len(keys) > 0, nil
}

func dropObjects(out *domain.Snapshot, table string) {
	var keep []domain.SchemaObj
	for _, o := range out.Objects {
		if !strings.EqualFold(o.Table, table) {
			keep = append(keep, o)
		}
	}
	out.Objects = keep
}

func copyObjects(out, b *domain.Snapshot, table string) {
	dropObjects(out, table)
	for _, o := range b.Objects {
		if strings.EqualFold(o.Table, table) {
			out.Objects = append(out.Objects, o)
		}
	}
}

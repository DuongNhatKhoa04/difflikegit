package jsonx

import "strings"

// Pick lấy JSON `a` làm gốc rồi áp những thay đổi của `b` tại các đường dẫn được chọn
// (đường dẫn theo kết quả của Diff, vd. "[name=Acrylic]", "card[\"2\"]", "$" = toàn bộ).
// Những gì không được chọn giữ nguyên như `a`. Kết quả giữ kiểu dáng của `a`.
func Pick(a, b string, paths []string) (string, bool) {
	na, err1 := Parse(a)
	nb, err2 := Parse(b)
	if err1 != nil || err2 != nil {
		return "", false
	}
	sel := map[string]bool{}
	for _, p := range paths {
		sel[p] = true
	}
	p := picker{sel: sel}
	r := p.pick(na, nb, "")
	if r == nil {
		r = &JNode{T: 'z'}
	}
	return r.Styled(styleOf(a)), true
}

type picker struct{ sel map[string]bool }

func (p picker) selected(path string) bool { return p.sel[pathOrRoot(path)] }

// under: có đường dẫn được chọn nằm trong nhánh `path` không.
func (p picker) under(path string) bool {
	if path == "" {
		return len(p.sel) > 0
	}
	for s := range p.sel {
		if s == path || strings.HasPrefix(s, path+".") || strings.HasPrefix(s, path+"[") {
			return true
		}
	}
	return false
}

func (p picker) pick(a, b *JNode, path string) *JNode {
	if p.selected(path) {
		return b
	}
	if a == nil || b == nil || !p.under(path) {
		return a
	}
	switch {
	case a.T == 'o' && b.T == 'o':
		res := &JNode{T: 'o'}
		for i, k := range a.Keys {
			if v := p.pick(a.Vals[i], b.get(k), joinKey(path, k)); v != nil {
				res.Keys, res.Vals = append(res.Keys, k), append(res.Vals, v)
			}
		}
		for i, k := range b.Keys {
			if a.get(k) == nil {
				if v := p.pick(nil, b.Vals[i], joinKey(path, k)); v != nil {
					res.Keys, res.Vals = append(res.Keys, k), append(res.Vals, v)
				}
			}
		}
		return res
	case a.T == 'a' && b.T == 'a':
		return p.pickArray(a, b, path)
	}
	return a
}

// pickArray giữ thứ tự của `a`; phần tử mới của `b` được chèn ngay sau phần tử đứng
// trước nó trong `b` (nếu phần tử đó có trong kết quả), không thì chèn lên đầu.
func (p picker) pickArray(a, b *JNode, path string) *JNode {
	pairs := pairArray(a.Arr, b.Arr)
	type item struct {
		bIdx int
		node *JNode
	}
	byA := map[int]pair{}
	var newOnes []pair
	for _, pr := range pairs {
		if pr.a >= 0 {
			byA[pr.a] = pr
		} else {
			newOnes = append(newOnes, pr)
		}
	}
	var out []item
	for i, an := range a.Arr {
		pr := byA[i]
		var bn *JNode
		if pr.b >= 0 {
			bn = b.Arr[pr.b]
		}
		if v := p.pick(an, bn, path+pr.label); v != nil {
			out = append(out, item{bIdx: pr.b, node: v})
		}
	}
	for _, pr := range newOnes {
		v := p.pick(nil, b.Arr[pr.b], path+pr.label)
		if v == nil {
			continue
		}
		pos := 0
		for k := len(out) - 1; k >= 0; k-- {
			if out[k].bIdx >= 0 && out[k].bIdx < pr.b {
				pos = k + 1
				break
			}
		}
		out = append(out[:pos], append([]item{{bIdx: pr.b, node: v}}, out[pos:]...)...)
	}
	res := &JNode{T: 'a'}
	for _, it := range out {
		res.Arr = append(res.Arr, it.node)
	}
	return res
}

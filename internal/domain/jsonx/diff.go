package jsonx

import (
	"regexp"
	"strconv"
	"strings"
)

// Change là trạng thái của một trường JSON khi so 2 phiên bản.
// Op: same | mod | add | del.
type Change struct {
	Path string `json:"path"`
	Op   string `json:"op"`
	Old  string `json:"old,omitempty"`
	New  string `json:"new,omitempty"`
}

// Diff liệt kê các trường thay đổi (bỏ qua trường giống nhau); một nhánh con được
// thêm/xoá nguyên khối chỉ hiện một dòng. ok=false nếu một trong hai không phải JSON.
func Diff(a, b string) ([]Change, bool) {
	na, err1 := Parse(a)
	nb, err2 := Parse(b)
	if err1 != nil || err2 != nil {
		return nil, false
	}
	var out []Change
	w := walker{emit: func(c Change) { out = append(out, c) }}
	w.walk(na, nb, "")
	return out, true
}

// Fields trải phẳng JSON thành danh sách trường lá (giống các cột của bảng) kèm
// trạng thái so sánh — dùng để hiển thị từng trường như một cột. Một phía có thể rỗng
// (dòng thêm mới / bị xoá).
func Fields(a, b string) ([]Change, bool) {
	var na, nb *JNode
	var err error
	if strings.TrimSpace(a) != "" {
		if na, err = Parse(a); err != nil {
			return nil, false
		}
	}
	if strings.TrimSpace(b) != "" {
		if nb, err = Parse(b); err != nil {
			return nil, false
		}
	}
	if na == nil && nb == nil {
		return nil, false
	}
	var out []Change
	w := walker{expand: true, emit: func(c Change) { out = append(out, c) }}
	w.walk(na, nb, "")
	return out, true
}

// walker duyệt song song 2 cây JSON.
//   - expand=false: chỉ phát thay đổi, nhánh thêm/xoá nguyên khối gộp thành 1 dòng.
//   - expand=true: phát mọi trường lá kể cả trường không đổi (op=same).
type walker struct {
	expand bool
	emit   func(Change)
}

func (w walker) walk(a, b *JNode, path string) {
	switch {
	case a == nil && b == nil:
		return
	case a == nil:
		if w.expand {
			leaves(b, path, func(p, v string) { w.emit(Change{Path: p, Op: "add", New: v}) })
		} else {
			w.emit(Change{Path: pathOrRoot(path), Op: "add", New: b.String()})
		}
		return
	case b == nil:
		if w.expand {
			leaves(a, path, func(p, v string) { w.emit(Change{Path: p, Op: "del", Old: v}) })
		} else {
			w.emit(Change{Path: pathOrRoot(path), Op: "del", Old: a.String()})
		}
		return
	}
	if !w.expand && jEqual(a, b) {
		return
	}
	switch {
	case a.T == 'o' && b.T == 'o' && (len(a.Keys) > 0 || len(b.Keys) > 0):
		for i, k := range a.Keys {
			w.walk(a.Vals[i], b.get(k), joinKey(path, k))
		}
		for i, k := range b.Keys {
			if a.get(k) == nil {
				w.walk(nil, b.Vals[i], joinKey(path, k))
			}
		}
	case a.T == 'a' && b.T == 'a' && (len(a.Arr) > 0 || len(b.Arr) > 0):
		for _, p := range pairArray(a.Arr, b.Arr) {
			var x, y *JNode
			if p.a >= 0 {
				x = a.Arr[p.a]
			}
			if p.b >= 0 {
				y = b.Arr[p.b]
			}
			w.walk(x, y, path+p.label)
		}
	default:
		if jEqual(a, b) {
			w.emit(Change{Path: pathOrRoot(path), Op: "same", Old: a.String(), New: b.String()})
		} else {
			w.emit(Change{Path: pathOrRoot(path), Op: "mod", Old: a.String(), New: b.String()})
		}
	}
}

// leaves duyệt các trường lá (giá trị đơn, object/mảng rỗng).
func leaves(n *JNode, path string, fn func(path, val string)) {
	switch {
	case n.T == 'o' && len(n.Keys) > 0:
		for i, k := range n.Keys {
			leaves(n.Vals[i], joinKey(path, k), fn)
		}
	case n.T == 'a' && len(n.Arr) > 0:
		key := identityKey(n.Arr)
		for i, c := range n.Arr {
			leaves(c, path+elemLabel(c, key, i), fn)
		}
	default:
		fn(pathOrRoot(path), n.String())
	}
}

// ---------- ghép phần tử mảng ----------

// pair là một cặp phần tử mảng (a hoặc b = -1 nếu không có).
type pair struct {
	a, b  int
	label string
}

// identityCandidates: tên trường thường dùng làm định danh phần tử, theo thứ tự ưu tiên.
var identityCandidates = []string{"id", "Id", "ID", "num", "code", "name", "init", "phone", "key"}

var idLike = regexp.MustCompile(`(?i)(^|_)id$`)

// identityKey tìm trường định danh chung cho mọi phần tử (object) của các mảng:
// giá trị đơn, không trùng trong từng mảng. Trả về "" nếu không có.
func identityKey(arrs ...[]*JNode) string {
	var keys []string
	seen := map[string]bool{}
	for _, arr := range arrs {
		for _, e := range arr {
			if e.T != 'o' {
				return ""
			}
			for _, k := range e.Keys {
				if !seen[k] && idLike.MatchString(k) {
					seen[k] = true
					keys = append(keys, k)
				}
			}
		}
	}
	nonEmpty := false
	for _, arr := range arrs {
		nonEmpty = nonEmpty || len(arr) > 0
	}
	if !nonEmpty {
		return ""
	}
	for _, k := range append(append([]string{}, identityCandidates...), keys...) {
		if uniqueScalarKey(k, arrs) {
			return k
		}
	}
	return ""
}

func uniqueScalarKey(k string, arrs [][]*JNode) bool {
	for _, arr := range arrs {
		vals := map[string]bool{}
		for _, e := range arr {
			v := e.get(k)
			if v == nil || (v.T != 's' && v.T != 'n') || v.S == "" || vals[v.S] {
				return false
			}
			vals[v.S] = true
		}
	}
	return true
}

func elemLabel(e *JNode, key string, i int) string {
	if key != "" && e.T == 'o' {
		if v := e.get(key); v != nil {
			return "[" + key + "=" + v.S + "]"
		}
	}
	return "[" + strconv.Itoa(i) + "]"
}

// pairArray ghép phần tử 2 mảng: theo trường định danh nếu có (đổi thứ tự / sửa field vẫn
// nhận ra là cùng phần tử), nếu không thì theo LCS rồi ghép các phần tử khác nhau theo vị trí.
func pairArray(a, b []*JNode) []pair {
	if key := identityKey(a, b); key != "" {
		idx := map[string]int{}
		for i, e := range a {
			idx[e.get(key).S] = i
		}
		used := map[int]bool{}
		var out []pair
		for j, e := range b {
			if i, ok := idx[e.get(key).S]; ok {
				used[i] = true
				out = append(out, pair{a: i, b: j, label: elemLabel(e, key, j)})
			} else {
				out = append(out, pair{a: -1, b: j, label: elemLabel(e, key, j)})
			}
		}
		for i, e := range a {
			if !used[i] {
				out = append(out, pair{a: i, b: -1, label: elemLabel(e, key, i)})
			}
		}
		return out
	}
	n, m := len(a), len(b)
	if n*m > 250000 {
		var out []pair
		for i := 0; i < n || i < m; i++ {
			p := pair{a: i, b: i, label: "[" + strconv.Itoa(i) + "]"}
			if i >= n {
				p.a = -1
			}
			if i >= m {
				p.b = -1
			}
			out = append(out, p)
		}
		return out
	}
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if jEqual(a[i], b[j]) {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	var out, dels, ins []pair
	flush := func() {
		k := min(len(dels), len(ins))
		for x := 0; x < k; x++ { // khác nhau ở cùng vị trí → coi là "sửa"
			out = append(out, pair{a: dels[x].a, b: ins[x].b, label: ins[x].label})
		}
		out = append(out, dels[k:]...)
		out = append(out, ins[k:]...)
		dels, ins = dels[:0], ins[:0]
	}
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case jEqual(a[i], b[j]):
			flush()
			out = append(out, pair{a: i, b: j, label: "[" + strconv.Itoa(j) + "]"})
			i++
			j++
		case dp[i+1][j] >= dp[i][j+1]:
			dels = append(dels, pair{a: i, b: -1, label: "[" + strconv.Itoa(i) + "]"})
			i++
		default:
			ins = append(ins, pair{a: -1, b: j, label: "[" + strconv.Itoa(j) + "]"})
			j++
		}
	}
	for ; i < n; i++ {
		dels = append(dels, pair{a: i, b: -1, label: "[" + strconv.Itoa(i) + "]"})
	}
	for ; j < m; j++ {
		ins = append(ins, pair{a: -1, b: j, label: "[" + strconv.Itoa(j) + "]"})
	}
	flush()
	return out
}

var identRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func joinKey(path, k string) string {
	if identRe.MatchString(k) {
		if path == "" {
			return k
		}
		return path + "." + k
	}
	return path + "[" + strconv.Quote(k) + "]"
}

func pathOrRoot(p string) string {
	if p == "" {
		return "$"
	}
	return p
}

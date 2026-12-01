// Package jsonx cung cấp cây JSON giữ thứ tự key, diff theo đường dẫn và merge 3 chiều.
package jsonx

import (
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"
)

// JNode là cây JSON giữ nguyên thứ tự key và literal số gốc.
type JNode struct {
	T    byte // o=object a=array s=string n=number b=bool z=null
	Keys []string
	Vals []*JNode
	Arr  []*JNode
	S    string // string (đã decode) / literal number / true|false
}

type jsonStyle struct{ escapeSlash, escapeUnicode bool }

func styleOf(raw string) jsonStyle {
	st := jsonStyle{escapeSlash: strings.Contains(raw, `\/`)}
	if strings.Contains(raw, `\u`) {
		ascii := true
		for i := 0; i < len(raw); i++ {
			if raw[i] >= 0x80 {
				ascii = false
				break
			}
		}
		st.escapeUnicode = ascii
	}
	return st
}

// Parse phân tích chuỗi thành JNode; chỉ nhận object/array ở gốc.
func Parse(s string) (*JNode, error) {
	t := strings.TrimSpace(s)
	if len(t) < 2 || (t[0] != '{' && t[0] != '[') {
		return nil, errors.New("không phải JSON object/array")
	}
	dec := json.NewDecoder(strings.NewReader(t))
	dec.UseNumber()
	n, err := parseNode(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("dư dữ liệu sau JSON")
	}
	return n, nil
}

func parseNode(dec *json.Decoder) (*JNode, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	return nodeFromToken(dec, tok)
}

func nodeFromToken(dec *json.Decoder, tok json.Token) (*JNode, error) {
	switch v := tok.(type) {
	case json.Delim:
		switch v {
		case '{':
			n := &JNode{T: 'o'}
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				k, _ := kt.(string)
				child, err := parseNode(dec)
				if err != nil {
					return nil, err
				}
				n.Keys = append(n.Keys, k)
				n.Vals = append(n.Vals, child)
			}
			_, err := dec.Token()
			return n, err
		case '[':
			n := &JNode{T: 'a'}
			for dec.More() {
				child, err := parseNode(dec)
				if err != nil {
					return nil, err
				}
				n.Arr = append(n.Arr, child)
			}
			_, err := dec.Token()
			return n, err
		}
	case string:
		return &JNode{T: 's', S: v}, nil
	case json.Number:
		return &JNode{T: 'n', S: v.String()}, nil
	case bool:
		return &JNode{T: 'b', S: strconv.FormatBool(v)}, nil
	case nil:
		return &JNode{T: 'z'}, nil
	}
	return nil, errors.New("token JSON lạ")
}

func (n *JNode) get(k string) *JNode {
	for i, kk := range n.Keys {
		if kk == k {
			return n.Vals[i]
		}
	}
	return nil
}

func jEqual(a, b *JNode) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.T != b.T {
		// 1 và 1.0 coi như khác (giữ nguyên dữ liệu gốc)
		return false
	}
	switch a.T {
	case 'o':
		if len(a.Keys) != len(b.Keys) {
			return false
		}
		for i, k := range a.Keys {
			if !jEqual(a.Vals[i], b.get(k)) {
				return false
			}
		}
		return true
	case 'a':
		if len(a.Arr) != len(b.Arr) {
			return false
		}
		for i := range a.Arr {
			if !jEqual(a.Arr[i], b.Arr[i]) {
				return false
			}
		}
		return true
	}
	return a.S == b.S
}

// Compact serialize node theo kiểu dáng (escape `/`...) của dữ liệu gốc.
func (n *JNode) write(sb *strings.Builder, st jsonStyle) {
	switch n.T {
	case 'o':
		sb.WriteByte('{')
		for i, k := range n.Keys {
			if i > 0 {
				sb.WriteByte(',')
			}
			writeJSONString(sb, k, st)
			sb.WriteByte(':')
			n.Vals[i].write(sb, st)
		}
		sb.WriteByte('}')
	case 'a':
		sb.WriteByte('[')
		for i, c := range n.Arr {
			if i > 0 {
				sb.WriteByte(',')
			}
			c.write(sb, st)
		}
		sb.WriteByte(']')
	case 's':
		writeJSONString(sb, n.S, st)
	case 'z':
		sb.WriteString("null")
	default:
		sb.WriteString(n.S)
	}
}

func (n *JNode) String() string { return n.Styled(jsonStyle{}) }
func (n *JNode) Styled(st jsonStyle) string {
	var sb strings.Builder
	n.write(&sb, st)
	return sb.String()
}

func writeJSONString(sb *strings.Builder, s string, st jsonStyle) {
	sb.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			sb.WriteString(`\"`)
		case '\\':
			sb.WriteString(`\\`)
		case '/':
			if st.escapeSlash {
				sb.WriteString(`\/`)
			} else {
				sb.WriteByte('/')
			}
		case '\n':
			sb.WriteString(`\n`)
		case '\r':
			sb.WriteString(`\r`)
		case '\t':
			sb.WriteString(`\t`)
		case '\b':
			sb.WriteString(`\b`)
		case '\f':
			sb.WriteString(`\f`)
		default:
			if r < 0x20 || (st.escapeUnicode && r >= 0x80) {
				if r > 0xFFFF {
					r1, r2 := utf16Surrogates(r)
					sb.WriteString(`\u` + hex4(r1) + `\u` + hex4(r2))
				} else {
					sb.WriteString(`\u` + hex4(r))
				}
			} else if r == utf8.RuneError {
				sb.WriteString(`�`)
			} else {
				sb.WriteRune(r)
			}
		}
	}
	sb.WriteByte('"')
}

func hex4(r rune) string {
	s := strconv.FormatInt(int64(r), 16)
	return strings.Repeat("0", 4-len(s)) + s
}

func utf16Surrogates(r rune) (rune, rune) {
	r -= 0x10000
	return 0xD800 + (r>>10)&0x3FF, 0xDC00 + r&0x3FF
}

// IsJSON cho biết chuỗi có phải JSON object/array hợp lệ.
func IsJSON(s string) bool {
	t := strings.TrimSpace(s)
	if len(t) < 2 || (t[0] != '{' && t[0] != '[') {
		return false
	}
	_, err := Parse(t)
	return err == nil
}

// ---------- JSON merge 3 chiều ----------

// Merge3 gộp 3 chiều. Trả về chuỗi kết quả (giữ kiểu dáng của ours),
// các đường dẫn xung đột, và ok=false nếu đầu vào không phải JSON.
func Merge3(base, ours, theirs string) (string, []string, bool) {
	b, e1 := Parse(base)
	o, e2 := Parse(ours)
	t, e3 := Parse(theirs)
	if e1 != nil || e2 != nil || e3 != nil {
		return "", nil, false
	}
	var conf []string
	r := mergeNode(b, o, t, "", &conf)
	if r == nil {
		r = &JNode{T: 'z'}
	}
	return r.Styled(styleOf(ours)), conf, true
}

// Merge3Prefer gộp 3 chiều như Merge3 nhưng tự giải quyết xung đột bằng cách
// ưu tiên theirs (preferTheirs=true) hoặc ours tại đúng đường dẫn xung đột.
func Merge3Prefer(base, ours, theirs string, preferTheirs bool) (string, bool) {
	b, e1 := Parse(base)
	o, e2 := Parse(ours)
	t, e3 := Parse(theirs)
	if e1 != nil || e2 != nil || e3 != nil {
		return "", false
	}
	var conf []string
	r := mergeNodePrefer(b, o, t, "", &conf, preferTheirs)
	if r == nil {
		r = &JNode{T: 'z'}
	}
	return r.Styled(styleOf(ours)), true
}

func mergeNode(b, o, t *JNode, path string, conf *[]string) *JNode {
	return mergeNodePrefer(b, o, t, path, conf, false)
}

func mergeNodePrefer(b, o, t *JNode, path string, conf *[]string, preferTheirs bool) *JNode {
	if jEqual(o, t) {
		return o
	}
	if jEqual(o, b) {
		return t
	}
	if jEqual(t, b) {
		return o
	}
	if b != nil && o != nil && t != nil && b.T == 'o' && o.T == 'o' && t.T == 'o' {
		res := &JNode{T: 'o'}
		keys := append([]string{}, o.Keys...)
		for _, k := range t.Keys {
			if o.get(k) == nil {
				keys = append(keys, k)
			}
		}
		for _, k := range keys {
			v := mergeNodePrefer(b.get(k), o.get(k), t.get(k), joinKey(path, k), conf, preferTheirs)
			if v != nil {
				res.Keys = append(res.Keys, k)
				res.Vals = append(res.Vals, v)
			}
		}
		return res
	}
	// Mảng object có trường định danh: gộp theo từng phần tử (vd. danh sách dịch vụ).
	if b != nil && o != nil && t != nil && b.T == 'a' && o.T == 'a' && t.T == 'a' {
		if key := identityKey(b.Arr, o.Arr, t.Arr); key != "" {
			return mergeArrayByKey(b, o, t, key, path, conf, preferTheirs)
		}
	}
	*conf = append(*conf, pathOrRoot(path))
	if preferTheirs {
		return t
	}
	return o
}

// Pretty định dạng JSON nhiều dòng để hiển thị (giữ thứ tự key).
func Pretty(s string) string {
	n, err := Parse(s)
	if err != nil {
		return s
	}
	var sb strings.Builder
	prettyNode(&sb, n, 0)
	return sb.String()
}

func prettyNode(sb *strings.Builder, n *JNode, ind int) {
	pad := func(d int) { sb.WriteString(strings.Repeat("  ", d)) }
	switch n.T {
	case 'o':
		if len(n.Keys) == 0 {
			sb.WriteString("{}")
			return
		}
		sb.WriteString("{\n")
		for i, k := range n.Keys {
			pad(ind + 1)
			writeJSONString(sb, k, jsonStyle{})
			sb.WriteString(": ")
			prettyNode(sb, n.Vals[i], ind+1)
			if i < len(n.Keys)-1 {
				sb.WriteByte(',')
			}
			sb.WriteByte('\n')
		}
		pad(ind)
		sb.WriteByte('}')
	case 'a':
		if len(n.Arr) == 0 {
			sb.WriteString("[]")
			return
		}
		sb.WriteString("[\n")
		for i, c := range n.Arr {
			pad(ind + 1)
			prettyNode(sb, c, ind+1)
			if i < len(n.Arr)-1 {
				sb.WriteByte(',')
			}
			sb.WriteByte('\n')
		}
		pad(ind)
		sb.WriteByte(']')
	default:
		n.write(sb, jsonStyle{})
	}
}

// mergeArrayByKey gộp 3 chiều mảng object theo trường định danh: giữ thứ tự của ours,
// phần tử mới của theirs nối vào cuối.
func mergeArrayByKey(b, o, t *JNode, key, path string, conf *[]string, preferTheirs bool) *JNode {
	index := func(n *JNode) map[string]*JNode {
		m := map[string]*JNode{}
		for _, e := range n.Arr {
			m[e.get(key).S] = e
		}
		return m
	}
	bm, om, tm := index(b), index(o), index(t)
	res := &JNode{T: 'a'}
	seen := map[string]bool{}
	add := func(e *JNode) {
		id := e.get(key).S
		if seen[id] {
			return
		}
		seen[id] = true
		if v := mergeNodePrefer(bm[id], om[id], tm[id], path+elemLabel(e, key, 0), conf, preferTheirs); v != nil {
			res.Arr = append(res.Arr, v)
		}
	}
	for _, e := range o.Arr {
		add(e)
	}
	for _, e := range t.Arr {
		add(e)
	}
	for _, e := range b.Arr { // bị xoá ở ours nhưng theirs sửa → để mergeNode quyết định
		add(e)
	}
	return res
}

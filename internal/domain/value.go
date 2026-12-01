// Package domain chứa các thực thể cốt lõi (giá trị, dòng, bảng, snapshot, commit)
// — không phụ thuộc vào hạ tầng (SQLite, HTTP, file system).
package domain

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Kind là storage class của SQLite.
type Kind uint8

const (
	Null Kind = iota
	Int
	Real
	Text
	Blob
)

func (k Kind) String() string {
	switch k {
	case Int:
		return "int"
	case Real:
		return "real"
	case Text:
		return "text"
	case Blob:
		return "blob"
	}
	return "null"
}

// Value là một ô dữ liệu. Với Text/Blob, nội dung nằm trong S.
type Value struct {
	K Kind
	I int64
	F float64
	S string
}

func NullV() Value           { return Value{K: Null} }
func IntV(i int64) Value     { return Value{K: Int, I: i} }
func RealV(f float64) Value  { return Value{K: Real, F: f} }
func TextV(s string) Value   { return Value{K: Text, S: s} }
func BlobV(b []byte) Value   { return Value{K: Blob, S: string(b)} }
func (v Value) IsNull() bool { return v.K == Null }
func (v Value) Equal(o Value) bool {
	if v.K != o.K {
		return false
	}
	switch v.K {
	case Int:
		return v.I == o.I
	case Real:
		return math.Float64bits(v.F) == math.Float64bits(o.F) || v.F == o.F
	case Text, Blob:
		return v.S == o.S
	}
	return true
}

// FromAny chuyển giá trị driver SQL thành Value.
func FromAny(x any) Value {
	switch t := x.(type) {
	case nil:
		return NullV()
	case int64:
		return IntV(t)
	case int:
		return IntV(int64(t))
	case float64:
		return RealV(t)
	case string:
		return TextV(t)
	case []byte:
		return BlobV(t)
	case bool:
		if t {
			return IntV(1)
		}
		return IntV(0)
	}
	return TextV(fmt.Sprint(x))
}

// Any trả về giá trị dùng để bind vào câu lệnh SQL.
func (v Value) Any() any {
	switch v.K {
	case Int:
		return v.I
	case Real:
		return v.F
	case Text:
		return v.S
	case Blob:
		return []byte(v.S)
	}
	return nil
}

// Display là chuỗi hiển thị (dùng cho UI / so khớp quan hệ).
func (v Value) Display() string {
	switch v.K {
	case Null:
		return "NULL"
	case Int:
		return strconv.FormatInt(v.I, 10)
	case Real:
		s := FormatReal(v.F)
		if !strings.ContainsAny(s, ".eEIN") {
			s += ".0" // phân biệt 60.0 (REAL) với 60 (INTEGER)
		}
		return s
	case Text:
		return v.S
	case Blob:
		h := sha256.Sum256([]byte(v.S))
		return fmt.Sprintf("<blob %s sha:%s>", humanSize(len(v.S)), hex.EncodeToString(h[:4]))
	}
	return ""
}

// MatchKey chuẩn hoá giá trị để so khớp liên kết giữa các bảng (int 5 == "5" == 5.0).
func (v Value) MatchKey() string {
	switch v.K {
	case Null:
		return ""
	case Real:
		if v.F == math.Trunc(v.F) && math.Abs(v.F) < 1e15 {
			return strconv.FormatInt(int64(v.F), 10)
		}
		return FormatReal(v.F)
	case Text:
		s := strings.TrimSpace(v.S)
		if f, err := strconv.ParseFloat(s, 64); err == nil && f == math.Trunc(f) && math.Abs(f) < 1e15 && s != "" {
			return strconv.FormatInt(int64(f), 10)
		}
		return s
	}
	return v.Display()
}

// SQLLiteral trả về literal SQL của giá trị.
func (v Value) SQLLiteral() string {
	switch v.K {
	case Null:
		return "NULL"
	case Int:
		return strconv.FormatInt(v.I, 10)
	case Real:
		s := FormatReal(v.F)
		if !strings.ContainsAny(s, ".eE") && !strings.Contains(s, "Inf") && !strings.Contains(s, "NaN") {
			s += ".0"
		}
		return s
	case Text:
		return "'" + strings.ReplaceAll(v.S, "'", "''") + "'"
	case Blob:
		return "X'" + strings.ToUpper(hex.EncodeToString([]byte(v.S))) + "'"
	}
	return "NULL"
}

func FormatReal(f float64) string {
	return strconv.FormatFloat(f, 'g', -1, 64)
}

func humanSize(n int) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1fMB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1fKB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%dB", n)
}

// Row là một dòng dữ liệu, thứ tự theo danh sách cột của bảng.
type Row []Value

// Hash là định danh nội dung (20 byte đầu của SHA-256).
type Hash [20]byte

func (h Hash) Hex() string { return hex.EncodeToString(h[:]) }

func HashBytes(b []byte) Hash {
	s := sha256.Sum256(b)
	var h Hash
	copy(h[:], s[:20])
	return h
}

// ---- mã hoá nhị phân chuẩn tắc ----

func appendValue(b []byte, v Value) []byte {
	b = append(b, byte(v.K))
	switch v.K {
	case Int:
		b = binary.AppendVarint(b, v.I)
	case Real:
		b = binary.BigEndian.AppendUint64(b, math.Float64bits(v.F))
	case Text, Blob:
		b = binary.AppendUvarint(b, uint64(len(v.S)))
		b = append(b, v.S...)
	}
	return b
}

func readValue(b []byte) (Value, []byte, error) {
	if len(b) == 0 {
		return Value{}, nil, errors.New("value: hết dữ liệu")
	}
	k := Kind(b[0])
	b = b[1:]
	switch k {
	case Null:
		return NullV(), b, nil
	case Int:
		i, n := binary.Varint(b)
		if n <= 0 {
			return Value{}, nil, errors.New("value: varint hỏng")
		}
		return IntV(i), b[n:], nil
	case Real:
		if len(b) < 8 {
			return Value{}, nil, errors.New("value: real hỏng")
		}
		return RealV(math.Float64frombits(binary.BigEndian.Uint64(b))), b[8:], nil
	case Text, Blob:
		l, n := binary.Uvarint(b)
		if n <= 0 || uint64(len(b)-n) < l {
			return Value{}, nil, errors.New("value: chuỗi hỏng")
		}
		s := string(b[n : n+int(l)])
		return Value{K: k, S: s}, b[n+int(l):], nil
	}
	return Value{}, nil, fmt.Errorf("value: kind lạ %d", k)
}

// EncodeRow mã hoá dòng thành bytes chuẩn tắc.
func EncodeRow(r Row) []byte {
	b := binary.AppendUvarint(nil, uint64(len(r)))
	for _, v := range r {
		b = appendValue(b, v)
	}
	return b
}

func DecodeRow(b []byte) (Row, error) {
	n, k := binary.Uvarint(b)
	if k <= 0 {
		return nil, errors.New("row: header hỏng")
	}
	b = b[k:]
	r := make(Row, 0, n)
	for i := uint64(0); i < n; i++ {
		var v Value
		var err error
		v, b, err = readValue(b)
		if err != nil {
			return nil, err
		}
		r = append(r, v)
	}
	return r, nil
}

// EncodeKey mã hoá các giá trị khoá thành chuỗi (dùng làm key map).
func EncodeKey(vals []Value) string {
	var b []byte
	for _, v := range vals {
		b = appendValue(b, v)
	}
	return string(b)
}

func DecodeKey(s string) []Value {
	b := []byte(s)
	var out []Value
	for len(b) > 0 {
		v, rest, err := readValue(b)
		if err != nil {
			return out
		}
		out = append(out, v)
		b = rest
	}
	return out
}

// KeyLabel hiển thị khoá cho người dùng.
func KeyLabel(key string, contentKey bool) string {
	if contentKey {
		if i := strings.LastIndexByte(key, '#'); i > 0 {
			h := key[:i]
			if len(h) > 8 {
				h = h[:8]
			}
			return "≡" + h
		}
		return key
	}
	vals := DecodeKey(key)
	parts := make([]string, len(vals))
	for i, v := range vals {
		parts[i] = v.Display()
	}
	return strings.Join(parts, ", ")
}

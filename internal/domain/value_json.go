package domain

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
)

type valueJSON struct {
	T string `json:"t"`
	V string `json:"v,omitempty"`
}

// MarshalJSON mã hoá giá trị kèm kiểu (giữ chính xác số và blob).
func (v Value) MarshalJSON() ([]byte, error) {
	j := valueJSON{T: v.K.String()}
	switch v.K {
	case Int:
		j.V = strconv.FormatInt(v.I, 10)
	case Real:
		j.V = FormatReal(v.F)
	case Text:
		j.V = v.S
	case Blob:
		j.V = base64.StdEncoding.EncodeToString([]byte(v.S))
	}
	return json.Marshal(j)
}

// UnmarshalJSON giải mã định dạng của MarshalJSON.
func (v *Value) UnmarshalJSON(b []byte) error {
	var j valueJSON
	if err := json.Unmarshal(b, &j); err != nil {
		return err
	}
	parsed, err := ParseValue(j.T, j.V)
	if err != nil {
		return err
	}
	*v = parsed
	return nil
}

// ParseValue tạo giá trị từ kiểu và chuỗi (dùng cho giá trị người dùng nhập).
func ParseValue(kind, s string) (Value, error) {
	switch kind {
	case "null", "":
		return NullV(), nil
	case "int":
		i, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return Value{}, fmt.Errorf("không phải số nguyên: %q", s)
		}
		return IntV(i), nil
	case "real":
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return Value{}, fmt.Errorf("không phải số thực: %q", s)
		}
		return RealV(f), nil
	case "text":
		return TextV(s), nil
	case "blob":
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			return Value{}, err
		}
		return BlobV(b), nil
	}
	return Value{}, fmt.Errorf("kiểu giá trị lạ: %q", kind)
}

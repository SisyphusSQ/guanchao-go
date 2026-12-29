package index

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// ErrDuplicateMember 表示同一 JSON 对象中有重名字段，包含大小写或转义形式不同的同名字段。
var ErrDuplicateMember = errors.New("index: duplicate JSON member")

type fileSeries struct{ Series }

// 对每个条目做结构解码和成员检查。结构解码先排除非法语法和非预期的数组层级。
// 仅用 DisallowUnknownFields 仍可能把前一列的值覆盖，或把两个对象悄悄合并。
func (s *fileSeries) UnmarshalJSON(raw []byte) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&s.Series); err != nil {
		return err
	}
	keys := json.NewDecoder(bytes.NewReader(raw))
	keys.UseNumber()
	return checkMembers(keys)
}

func checkMembers(d *json.Decoder) error {
	token, err := d.Token()
	if err != nil {
		return err
	}
	if token != json.Delim('{') && token != json.Delim('[') {
		return nil
	}
	var names []string
	for d.More() {
		if token == json.Delim('{') {
			key, err := d.Token()
			if err != nil {
				return err
			}
			name := key.(string)
			if slices.ContainsFunc(names, func(prev string) bool { return strings.EqualFold(prev, name) }) {
				return ErrDuplicateMember
			}
			names = append(names, name)
		}
		if err := checkMembers(d); err != nil {
			return err
		}
	}
	_, err = d.Token()
	return err
}

// Package strictjson 为自备资料读取器提供严格的 JSON 结构解码。
package strictjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
)

// ErrDuplicateMember 表示单个对象内存在重名字段，包括大小写或转义写法不同的同名字段。
var ErrDuplicateMember = errors.New("duplicate JSON member")

// Decode 只接受一个 JSON 值，拒绝结构体的未知字段及任意层级的重名字段。
// 自定义 UnmarshalJSON 仍需自行处理其内部的未知字段。出错时丢弃 dst。
func Decode(raw []byte, dst any) error {
	return decode(raw, dst, true)
}

// DecodeExtensible 用于允许增列的外部协议，仍拒绝重复字段和尾随数据。
func DecodeExtensible(raw []byte, dst any) error {
	return decode(raw, dst, false)
}

func decode(raw []byte, dst any, strict bool) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	if strict {
		d.DisallowUnknownFields()
	}
	if err := d.Decode(dst); err != nil {
		return err
	}
	if err := d.Decode(new(json.RawMessage)); err != io.EOF {
		if err != nil {
			return err
		}
		return errors.New("unexpected trailing JSON value")
	}
	// 结构解码会将同名成员覆盖或合并，需要逐个检查解码后的键。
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

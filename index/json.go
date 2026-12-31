package index

import (
	"errors"

	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
)

// ErrDuplicateMember 表示同一 JSON 对象中有重名字段，包含大小写或转义形式不同的同名字段。
var ErrDuplicateMember = errors.New("index: duplicate JSON member")

type fileSeries struct{ Series }

func (s *fileSeries) UnmarshalJSON(raw []byte) error {
	err := strictjson.Decode(raw, &s.Series)
	if errors.Is(err, strictjson.ErrDuplicateMember) {
		return ErrDuplicateMember
	}
	return err
}

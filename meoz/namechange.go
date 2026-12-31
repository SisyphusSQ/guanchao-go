package meoz

import (
	"encoding/json"
	"io"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/internal/stocklist"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// NameChange 保留 namechange 原始名称段。空日期、nil 名称或原因均表示来源未提供。
// 公告日不能代替生效日，缺少结束日也不能据此认定该名称至今有效。
type NameChange struct {
	ID        model.InstrumentID
	Code      string // 完整来源代码，含场所后缀。
	Zone      string // 境内股票业务日期，按上海时区解释。
	Name      *string
	Start     model.Date `json:",omitempty"`
	End       model.Date `json:",omitempty"`
	Announced model.Date `json:",omitempty"`
	Reason    *string
}

// ReadNameChanges 只读取具有默认七列的 namechange 响应，列序可变。
// Complete 仅表示本次查询的名称段字段完整且未碰到分页边界，不承诺证券历史无缺口。
// 对空返回保留 NotCovered。部分结果的错误对象 row.N 按本页从 1 开始定位。
func ReadNameChanges(r io.Reader, p Page) (model.Result[NameChange], error) {
	return nameMatrix().read(r, p)
}

const nameFields = "code,symbol,name,start_date,end_date,ann_date,change_reason"

func nameMatrix() matrix[NameChange] {
	return matrix[NameChange]{
		source: "meoz.namechange", fields: strings.Split(nameFields, ","),
		defaultLimit: 500, maxLimit: 2000, decode: decodeName,
	}
}

func (row NameChange) rowScope() (*model.InstrumentID, model.Date, bool) {
	return &row.ID, "", row.Name == nil || row.Start == "" || row.End == "" || row.Announced == ""
}

func decodeName(raw json.RawMessage, cols map[string]int) (NameChange, error) {
	var values []*string
	var out NameChange
	if json.Unmarshal(raw, &values) != nil || len(values) != len(cols) {
		return out, model.ErrData
	}
	code, symbol := values[cols["code"]], values[cols["symbol"]]
	if code == nil || symbol == nil {
		return out, model.ErrInvalidInstrumentID
	}
	_, venue, _ := strings.Cut(*code, ".")
	id, err := stocklist.ID(*code, venue, *symbol)
	if err != nil {
		return out, err
	}
	out = NameChange{ID: id, Code: *code, Zone: "Asia/Shanghai", Name: values[cols["name"]], Reason: values[cols["change_reason"]]}
	if out.Name != nil && strings.TrimSpace(*out.Name) == "" {
		return out, model.ErrData
	}
	for _, field := range []struct {
		key string
		dst *model.Date
	}{
		{"start_date", &out.Start}, {"end_date", &out.End}, {"ann_date", &out.Announced},
	} {
		s := values[cols[field.key]]
		if s == nil {
			continue
		}
		*field.dst, err = compactDate(*s)
		if err != nil {
			return out, model.ErrData
		}
	}
	if out.End != "" && out.End < out.Start {
		return out, model.ErrData
	}
	return out, nil
}

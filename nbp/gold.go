// Package nbp 只读取调用方已获权的波兰国家银行黄金参考价文件。没有网络入口。
package nbp

import (
	"encoding/json"
	"errors"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Gold 保存 NBP 计算的成色千分之千黄金每克波兰兹罗提参考价。
// Published 只有华沙日期，不代表可成交时刻。
type Gold struct {
	Published model.Date
	Zone      string
	Fineness  int
	Per       string
	Price     model.Value
}

type row struct {
	Published model.Date      `json:"data"`
	Price     json.RawMessage `json:"cena"`
}

// ReadGold 按显式列出的不重复发布日期选取自备 JSON 数组中的参考价。
// collected 必须来自原始资料的实际获取记录。输出或引用时须保留来源 nbp.pl 和制作、取得日期。
// 完整数组中缺日或缺数值返回 ErrNotCovered，冲突日期保留同批其他有效记录。
func ReadGold(raw []byte, dates []model.Date, collected model.Instant) (model.Result[Gold], error) {
	var out model.Result[Gold]
	if len(dates) == 0 || collected.String() == "" {
		return out, model.ErrInvalidRequest
	}
	seen := map[model.Date]bool{}
	for _, d := range dates {
		if d.Validate() != nil || seen[d] {
			return out, model.ErrInvalidRequest
		}
		seen[d] = true
	}
	var rows []row
	if err := strictjson.Decode(raw, &rows); err != nil {
		if errors.Is(err, strictjson.ErrDuplicateMember) {
			return out, model.NewError(model.ErrData, guanchao.ErrKeyConflict)
		}
		return out, model.ErrParse
	}
	if rows == nil {
		return out, model.ErrProtocol
	}
	obtained, err := model.DateAt(collected.Time(), "Europe/Warsaw")
	if err != nil {
		return out, err
	}
	prices := map[model.Date]json.RawMessage{}
	for _, r := range rows {
		if r.Published == "" || len(r.Price) == 0 {
			return out, model.ErrProtocol
		}
		if r.Published > obtained {
			return out, model.ErrData
		}
		if _, dup := prices[r.Published]; dup {
			prices[r.Published] = nil
			continue
		}
		prices[r.Published] = r.Price
	}
	out.Meta = model.Provenance{Source: "nbp", Method: model.MethodFile, Origin: model.OriginRaw, Precision: model.PrecisionDate, Collected: &collected, Coverage: model.Coverage{Market: "PL"}}
	for _, d := range dates {
		meta := out.Meta
		meta.Coverage.Dates = &model.DateRange{Start: d, End: d}
		raw, exists := prices[d]
		v, err := model.ParseValue(string(raw), model.UnitCurrency, "PLN", "null")
		var failure *model.QueryError
		switch {
		case exists && raw == nil:
			failure = model.NewError(model.ErrData, guanchao.ErrKeyConflict)
		case err != nil:
			failure = model.NewError(model.ErrParse, err)
		case v.Number == nil:
			failure = model.NewError(model.ErrNotCovered, nil)
		case v.Number.Sign() <= 0:
			failure = model.NewError(model.ErrData, nil)
		default:
			gold := Gold{Published: d, Zone: "Europe/Warsaw", Per: "gram", Fineness: 1000, Price: v}
			out.Records = append(out.Records, model.Record[Gold]{Meta: &meta, Value: gold})
			continue
		}
		out.Failures = append(out.Failures, model.Failure{Object: "XAU", Coverage: meta.Coverage, Err: failure})
	}
	out.Completeness = model.Complete
	if len(out.Records) == 0 {
		out.Completeness = model.Failed
	} else if len(out.Failures) > 0 {
		out.Completeness = model.Partial
	}
	return out, out.Err()
}

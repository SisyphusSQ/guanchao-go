package ashareapi

import (
	"cmp"
	"encoding/json"
	"slices"

	"github.com/SisyphusSQ/guanchao-go/model"
)

// 只适用于单标的、一天一行的日期级价格，不把未回显的代码写成来源断言。
type priceDay struct {
	Date                                        model.Date
	Code, Symbol                                string
	Last, Open, High, Low, Volume, OpenInterest json.RawMessage
	duplicate                                   bool
}

func (v priceDay) echoed() bool { return v.Code != "" || v.Symbol != "" }

func priceDays(rows []json.RawMessage, symbol string) ([]priceDay, error) {
	byDate := map[model.Date]int{}
	dst := make([]priceDay, 0, len(rows))
	for _, b := range rows {
		var v priceDay
		if json.Unmarshal(b, &v) != nil || v.Date == "" || v.Code != "" && v.Code != symbol || v.Symbol != "" && v.Symbol != symbol {
			return nil, model.ErrProtocol
		}
		if idx, dup := byDate[v.Date]; dup {
			dst[idx].duplicate = true
			continue
		}
		byDate[v.Date] = len(dst)
		dst = append(dst, v)
	}
	slices.SortFunc(dst, func(a, b priceDay) int { return cmp.Compare(b.Date, a.Date) })
	return dst, nil
}

func rawNumber(raw json.RawMessage) (*model.Decimal, *model.QueryError) {
	if len(raw) == 0 || string(raw) == "null" || string(raw) == `""` {
		return nil, model.NewError(model.ErrNotCovered, nil)
	}
	var n json.Number
	if json.Unmarshal(raw, &n) != nil {
		return nil, model.NewError(model.ErrProtocol, nil)
	}
	d, err := model.ParseDecimal(n.String())
	if err != nil {
		return nil, model.NewError(model.ErrParse, err)
	}
	return &d, nil
}

// 即使服务以缓存行响应，已明确的限流仍须传递给消费方，避免继续分派或切源。
func (e envelope) priceFailures(symbol string, coverage model.Coverage) []model.Failure {
	switch e.Reason {
	case "rate_limited", "upstream_rate_limited":
		return []model.Failure{{Object: symbol, Coverage: coverage, Err: model.NewError(model.ErrRateLimited, nil)}}
	default:
		return nil
	}
}

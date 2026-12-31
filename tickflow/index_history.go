package tickflow

import (
	"context"
	"encoding/json"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/index"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// NewIndexHistoryClient 查询 2024 年起的沪深北指数已结束日线，限本人非商业研究。
// confirmed 由调用方独立确认每个完整场所标识确为指数及其连续有效区间。
// 行情接口只返回代码，不报告证券类型。不得按当前名称或代码猜测历史身份。
// 量额原数可以读取，单位和覆盖范围未经确认时同时报告 index.ErrUnverifiedTurnover。
func NewIndexHistoryClient(config IndexConfig, confirmed map[model.InstrumentID]model.DateRange, options ...guanchao.Option) (*guanchao.Client, error) {
	h := dailyHistory[index.ReportedDay]{asset: model.AssetIndex, missing: index.ErrMissingDay, read: readIndexDay}
	c, err := h.setup(config, confirmed, func(id model.InstrumentID, day model.Date) error {
		return (index.ReportedDailyRequest{ID: id, Days: []model.Date{day}}).Validate()
	}, options...)
	if err != nil {
		return nil, err
	}
	fetch := func(ctx context.Context, q index.ReportedDailyRequest, cursor string) (guanchao.Page[index.ReportedDay], error) {
		return h.fetchDaily(ctx, q.ID, q.Days, cursor)
	}
	const uses = guanchao.Local | guanchao.Server | guanchao.Scheduled
	if err := guanchao.RegisterFor(c, index.ReportedDailyEndpoint(), Source, model.MethodOnline, h.scopes, builtin.Bind(Source, model.MethodOnline, fetch), uses); err != nil {
		return nil, err
	}
	return c, nil
}

func readIndexDay(row historyRow, out *model.Result[index.ReportedDay]) (index.ReportedDay, bool) {
	day := index.ReportedDay{ID: row.id, Symbol: row.symbol, Version: Version, Zone: zone, Day: row.day}
	ok := row.col.readIndex(row.i, &day, out)
	return day, ok
}

func (col columns) readIndex(i int, v *index.ReportedDay, out *model.Result[index.ReportedDay]) bool {
	span := model.DateRange{Start: v.Day, End: v.Day}
	fail := func(name string, err error) {
		out.Failures = append(out.Failures, failure(v.ID, span, name, err))
	}
	for _, f := range []struct {
		name  string
		raw   json.RawMessage
		dest  **model.Decimal
		point bool
	}{
		{"open", col.Open[i], &v.Open, true}, {"high", col.High[i], &v.High, true},
		{"low", col.Low[i], &v.Low, true}, {"close", col.Close[i], &v.Close, true},
		{"volume", col.Volume[i], &v.RawVolume, false}, {"amount", col.Amount[i], &v.RawAmount, false},
	} {
		if len(f.raw) == 0 || string(f.raw) == "null" {
			fail(f.name, model.NewError(model.ErrNotCovered, index.ErrMissingField))
			continue
		}
		n, err := (table.Cell{Raw: string(f.raw)}).Decimal()
		if err != nil || n.Sign() < 0 || f.point && n.Sign() == 0 {
			fail(f.name, model.ErrData)
			continue
		}
		*f.dest = &n
	}
	for _, p := range []*model.Decimal{v.Open, v.High, v.Low, v.Close} {
		if p != nil && (v.Low != nil && p.Cmp(*v.Low) < 0 || v.High != nil && p.Cmp(*v.High) > 0) {
			v.Open, v.High, v.Low, v.Close = nil, nil, nil, nil
			fail("points", model.ErrData)
			break
		}
	}
	if v.RawVolume != nil || v.RawAmount != nil {
		fail("turnover", model.NewError(model.ErrNotCovered, index.ErrUnverifiedTurnover))
		return true
	}
	return v.Open != nil || v.High != nil || v.Low != nil || v.Close != nil
}

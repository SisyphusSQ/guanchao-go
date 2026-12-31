package ashareminute

import (
	"context"
	"strconv"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// 保留 Parquet 的原始 double 与 int64。只为本次查询的日期构造 SDK 精确数值。
type row struct {
	minute                 int
	open, high, low, close float64
	volume                 int64
	amount                 float64
}

func (r row) convert(id model.InstrumentID, d model.Date) (model.Instant, stock.DailyInput, error) {
	input := stock.DailyInput{ID: id, Date: d, Basis: stock.Unadjusted, Status: stock.Provisional, Version: Revision}
	midnight, _ := time.ParseInLocation(time.DateOnly, string(d), utc8)
	at, err := model.ParseInstant(midnight.Add(time.Duration(r.minute) * time.Minute).Format(time.RFC3339))
	if err != nil {
		return at, input, err
	}
	for _, field := range []struct {
		n   float64
		dst *model.Value
	}{
		{r.open, &input.Open}, {r.high, &input.High}, {r.low, &input.Low}, {r.close, &input.Close}, {r.amount, &input.Amount},
	} {
		// 用可还原原始 double 的最短普通十进制，不修正到分或舍入为整数。
		n, err := model.ParseDecimal(strconv.FormatFloat(field.n, 'f', -1, 64))
		if err != nil {
			return at, input, model.NewError(model.ErrData, err)
		}
		*field.dst = model.Value{Number: &n, Unit: model.UnitCurrency, Currency: model.CurrencyCNY}
	}
	vol := model.DecimalFromInt(r.volume)
	input.Volume = model.Value{Number: &vol, Unit: model.UnitShare}
	return at, input, nil
}

type provider struct {
	days      map[model.Date]*tradingDay
	collected model.Instant
}

func (p *provider) fetch(ctx context.Context, q stock.BarRequest, cursor string) (guanchao.Page[stock.BarInput], error) {
	var page guanchao.Page[stock.BarInput]
	if cursor != "" {
		return page, guanchao.ErrCursor
	}
	collected := p.collected
	page.Result.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionMinute, Collected: &collected,
		Coverage: model.Coverage{Market: q.ID.Market, Dates: &q.Dates}}
	for d := q.Dates.Start; d <= q.Dates.End; d, _ = d.AddDays(1) {
		day := p.days[d]
		if day == nil {
			continue
		}
		plan, err := q.Calendar.Lookup(d, q.AsOf)
		if err != nil {
			return guanchao.Page[stock.BarInput]{}, err
		}
		// 只保留分桶内的右标签，不能把另一场的值报告为越界。
		first := plan.Sessions[0].Period.Start.In(utc8)
		last := plan.Sessions[len(plan.Sessions)-1].Period.End.In(utc8)
		start, end := first.Hour()*60+first.Minute(), last.Hour()*60+last.Minute()
		for _, item := range day.regular {
			if err := ctx.Err(); err != nil {
				return guanchao.Page[stock.BarInput]{}, err
			}
			if item.minute <= start || item.minute > end {
				continue
			}
			at, in, err := item.convert(q.ID, d)
			if err != nil {
				return guanchao.Page[stock.BarInput]{}, err
			}
			bar := stock.BarInput{DailyInput: in, Period: stock.Minute1, At: &at, Label: stock.EndLabel}
			page.Result.Records = append(page.Result.Records, model.Record[stock.BarInput]{Value: bar})
		}
	}
	page.Result.Completeness = model.Complete
	return page, nil
}

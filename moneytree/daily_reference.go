package moneytree

import (
	"context"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// DailyReference 保留指定日未复权文件的原报。Close 和 PreClose 为人民币元，
// PreClose 是当日涨跌参考价，可能与昨收不同。Volume 为手，不含盘后成交。
// 未报参考价时 PreClose.Number 为 nil，原报零值保留。未确认定稿或实际报价时刻。
type DailyReference struct {
	ID                      model.InstrumentID
	Date                    model.Date
	Close, PreClose, Volume model.Value
}

var referenceScope = guanchao.Scope{Market: model.MarketCN, Asset: model.AssetStock, Granularity: "day"}
var dailyReference = guanchao.NewEndpoint[model.Date, DailyReference]("stock.daily_reference", func(day model.Date) (guanchao.Scope, error) {
	scope := referenceScope
	scope.Dates = &model.DateRange{Start: day, End: day}
	return scope, nil
})

// DailyReferenceEndpoint 仅由 NewClient 在 ByDate 模式下注册。查询一个上海交易日，
// 按 ConfirmedCNY 首见顺序交付每只股票至多一行。完整性仅相对这份名单。
func DailyReferenceEndpoint() *guanchao.Endpoint[model.Date, DailyReference] {
	ep := *dailyReference
	return &ep
}

func (p *provider) references(ctx context.Context, day model.Date, cursor string) (guanchao.Page[DailyReference], error) {
	var page guanchao.Page[DailyReference]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	dates := model.DateRange{Start: day, End: day}
	r := &page.Result
	r.Meta = metadata(dates, model.Instant{})
	var snap *snapshot
	for _, id := range p.confirmed {
		if err := ctx.Err(); err != nil {
			return guanchao.Page[DailyReference]{}, err
		}
		if id.Venue == model.VenueBJSE && day < changedBJ {
			loc := Location{1, 0, "symbol", model.ErrNotCovered}
			r.Failures = append(r.Failures, loc.failure(id, dates))
			continue
		}
		// 只用首个适用身份选取日期文件。整页失败时不再尝试其他证券。
		if snap == nil {
			s, err := p.selectPart(stock.DailyRequest{ID: id, Dates: dates}, "")
			if err != nil {
				return guanchao.Page[DailyReference]{}, err
			}
			var loc *Location
			snap, loc = p.load(ctx, s)
			if loc != nil {
				return guanchao.Page[DailyReference]{}, loc
			}
			r.Meta = metadata(dates, snap.collected)
		}
		value, loc := reference(id, snap.rows[symbol(id)])
		if loc != nil {
			r.Failures = append(r.Failures, loc.failure(id, dates))
			continue
		}
		r.Records = append(r.Records, model.Record[DailyReference]{Value: value})
	}
	r.Completeness = model.Complete
	if len(r.Failures) > 0 {
		r.Completeness = model.Partial
		if len(r.Records) == 0 {
			r.Completeness = model.Failed
		}
	}
	return page, nil
}

func reference(id model.InstrumentID, rows []line) (DailyReference, *Location) {
	if len(rows) == 0 {
		return DailyReference{}, &Location{1, 0, "symbol", model.NewError(model.ErrNotCovered, stock.ErrMissingDay)}
	}
	l := rows[0]
	for _, other := range rows[1:] {
		if l.close != other.close || l.preClose != other.preClose || l.volume != other.volume {
			return DailyReference{}, &Location{1, other.number, "conflict", model.NewError(model.ErrData, stock.ErrConflict)}
		}
	}
	bad := func(field string, cause error) (DailyReference, *Location) {
		if cause == nil {
			cause = model.ErrInvalidValue
		}
		return DailyReference{}, &Location{1, l.number, field, model.NewError(model.ErrData, cause)}
	}
	volume, err := model.ParseValue(l.volume, model.UnitLot, "")
	if err != nil || volume.Number == nil || volume.Number.Sign() < 0 {
		return bad("vol", err)
	}
	closePrice, err := model.ParseValue(l.close, model.UnitCurrency, model.CurrencyCNY)
	if err != nil || closePrice.Number != nil && closePrice.Number.Sign() < 0 {
		return bad("close", err)
	}
	if volume.Number.Sign() > 0 && (closePrice.Number == nil || closePrice.Number.Sign() == 0) {
		return bad("close", model.ErrInvalidValue)
	}
	base, err := model.ParseValue(l.preClose, model.UnitCurrency, model.CurrencyCNY)
	if err != nil || base.Number != nil && base.Number.Sign() < 0 {
		return bad("pre_close", err)
	}
	return DailyReference{ID: id, Date: l.day, Close: closePrice, PreClose: base, Volume: volume}, nil
}

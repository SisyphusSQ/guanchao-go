package derivative

import (
	"context"
	"errors"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// MetalQuery 查询上金所一个具体代码或登记别名的历史。必须明确 Spot 或 Deferred 和场次。
// 交易日闭区间中的每一天分别核对当时可用的日历、合约规格和行情版本。
type MetalQuery struct {
	Code    string
	Kind    Kind
	Session MetalSession
	Dates   model.DateRange
	AsOf    time.Time
}

func metalScope(session MetalSession) guanchao.Scope {
	grain := string(session) + "-session"
	if session == MetalDaily {
		grain = "day"
	}
	return marketKey{model.MarketCN, model.VenueSGE, model.AssetMetal}.scope(grain)
}

func (q MetalQuery) describe() (guanchao.Scope, error) {
	if q.Dates.Validate() != nil || q.AsOf.IsZero() || q.Kind != Spot && q.Kind != Deferred || !q.Session.valid() {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	scope := metalScope(q.Session)
	scope.Dates = &q.Dates
	id := model.InstrumentID{Market: scope.Market, Venue: scope.Venue, Asset: scope.Asset, Code: q.Code}
	return scope, id.Validate()
}

func (q MetalQuery) contract(date model.Date) ContractQuery {
	return ContractQuery{Market: model.MarketCN, Venue: model.VenueSGE, Asset: model.AssetMetal,
		Code: q.Code, Kind: q.Kind, Date: date, AsOf: q.AsOf}
}

func (b *Metals) bar(ctx context.Context, query MetalQuery, date model.Date, spec Specification) (MetalBar, error) {
	if spec.Rule.Metal == nil {
		return MetalBar{}, ErrRuleMissing
	}
	schedule := b.catalog.schedules[spec.product()]
	if schedule == nil {
		return MetalBar{}, calendar.ErrSessions
	}
	d, err := schedule.cal.Lookup(date, query.AsOf)
	if err != nil {
		return MetalBar{}, err
	}
	bar := MetalBar{Date: date, Session: query.Session, Spec: spec, CalendarSource: b.catalog.source, CalendarVersion: d.Version, Reason: d.Reason}
	s, err := b.sheet(date, query.Session, query.AsOf)
	var r table.Row
	if err == nil {
		r, err = s.row(ctx, spec)
	}
	if err != nil {
		if d.Status != calendar.Open && errors.Is(err, ErrMetalQuote) {
			bar.State = MetalClosed
			return bar, nil
		}
		return MetalBar{}, err
	}
	// 自备表的代码栏没有单独的类型标签，必须能独立定位同一合约。
	raw := r.Cells[0]
	byCode := query.contract(date)
	byCode.Code, byCode.Kind = raw.Text, ""
	if _, err := b.catalog.Resolve(ctx, byCode); err != nil {
		return MetalBar{}, s.problem(r.Number, raw.Column, err)
	}
	bar.Quote = &MetalQuote{MetalReport: s.MetalReport, RawCode: raw.Raw, Row: r.Number}
	bar.State = MetalState(r.Cells[2].Text)
	switch bar.State {
	case MetalTraded, MetalNoTrades:
		if d.Status != calendar.Open {
			return MetalBar{}, s.problem(r.Number, r.Cells[2].Column, calendar.ErrConflict)
		}
		if err := b.checkSession(ctx, &bar, d, r.Cells[1].Text, query.AsOf); err != nil {
			return MetalBar{}, s.problem(r.Number, r.Cells[1].Column, err)
		}
	case MetalClosed:
		if r.Cells[1].Text != "" {
			return MetalBar{}, s.problem(r.Number, r.Cells[1].Column, model.ErrInvalidTime)
		}
	default:
		return MetalBar{}, s.problem(r.Number, r.Cells[2].Column, model.ErrInvalidValue)
	}
	if col, err := bar.Quote.units(*spec.Rule, r.Cells); err != nil {
		return MetalBar{}, s.problem(r.Number, col, err)
	}
	if col, err := bar.Quote.numbers(r.Cells); err != nil {
		return MetalBar{}, s.problem(r.Number, col, err)
	}
	if err := bar.checkState(); err != nil {
		return MetalBar{}, s.problem(r.Number, 0, err)
	}
	return bar, nil
}

func metalFailure(out *model.Result[MetalBar], date model.Date, k Key, err error) {
	if k.ID.Code != "" {
		err = &ContractError{Key: k, Date: date, Err: err}
	}
	fail(out, "metal.history", err)
	f := &out.Failures[len(out.Failures)-1]
	f.Coverage.Dates = &model.DateRange{Start: date, End: date}
	switch {
	case errors.Is(err, model.ErrTransport):
		f.Err = model.NewError(model.ErrTransport, err)
	case errors.Is(err, model.ErrParse):
		f.Err = model.NewError(model.ErrParse, err)
	}
}

// History 返回独立的品种序列。缺报价时保留可用字段和失败日期，不从其他品种或场次填补。
// 同一代码跨日指向不同实际合约时拒绝自动拼接。
func (b *Metals) History(ctx context.Context, q MetalQuery) (model.Result[MetalBar], error) {
	var out model.Result[MetalBar]
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if _, err := q.describe(); err != nil {
		return out, err
	}
	out.Meta = model.Provenance{Source: b.source, Method: model.MethodFile, Origin: model.OriginRaw, Precision: model.PrecisionDate,
		Coverage: model.Coverage{Market: model.MarketCN, Dates: &q.Dates}}
	var first Key
	for date := q.Dates.Start; ; {
		if err := ctx.Err(); err != nil {
			return model.Result[MetalBar]{}, err
		}
		spec, err := b.catalog.Resolve(ctx, q.contract(date))
		if err == nil && first != (Key{}) && first != spec.Key {
			out.Records = nil
			metalFailure(&out, date, Key{}, &ContractError{Key: spec.Key, Date: date, Candidates: []Key{first, spec.Key}, Err: model.ErrAmbiguousCode})
			return finish(out)
		}
		var bar MetalBar
		if err == nil {
			first = spec.Key
			bar, err = b.bar(ctx, q, date, spec)
		}
		if err != nil {
			metalFailure(&out, date, spec.Key, err)
		} else {
			meta := out.Meta
			meta.Coverage.Dates = &model.DateRange{Start: date, End: date}
			if bar.Quote == nil {
				meta.Origin = model.OriginDerived
			}
			out.Records = append(out.Records, model.Record[MetalBar]{Value: bar, Meta: &meta})
			if missing := bar.missing(); missing != nil {
				r := bar.Quote
				metalFailure(&out, date, spec.Key, &MetalError{Date: date, Session: q.Session, Version: r.Version, Row: r.Row, Err: missing})
			}
		}
		if date == q.Dates.End {
			break
		}
		date, err = date.AddDays(1)
		if err != nil {
			return model.Result[MetalBar]{}, err
		}
	}
	if err := ctx.Err(); err != nil {
		return model.Result[MetalBar]{}, err
	}
	return finish(out)
}

var metalEndpoint = guanchao.NewEndpoint[MetalQuery, MetalBar]("metal.history", MetalQuery.describe)

// MetalHistoryEndpoint 返回具体贵金属合约的历史端点。
func MetalHistoryEndpoint() *guanchao.Endpoint[MetalQuery, MetalBar] {
	ep := *metalEndpoint
	return &ep
}

// RegisterHistory 仅注册自备文件中存在的场次种类，不开启上金所网络路径。
func (b *Metals) RegisterHistory(client *guanchao.Client) error {
	return b.RegisterHistoryFor(client, guanchao.Local)
}

// RegisterHistoryFor 在获准的环境中登记自备金属行情文件，按已有场次种类分别声明。
func (b *Metals) RegisterHistoryFor(client *guanchao.Client, env guanchao.Environment) error {
	seen := make(map[MetalSession]bool)
	var scopes []guanchao.Scope
	for key := range b.files {
		if !seen[key.session] {
			seen[key.session] = true
			scopes = append(scopes, metalScope(key.session))
		}
	}
	return guanchao.RegisterFor(client, MetalHistoryEndpoint(), b.source, model.MethodFile, scopes, localReader[MetalQuery, MetalBar](b.History), env)
}

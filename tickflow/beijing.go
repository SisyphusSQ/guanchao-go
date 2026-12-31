package tickflow

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/stocklist"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// BeijingSeries 确认一个北交所人民币 A 股代码的有效区间和原生周期。
// Reference 记录证券身份及币种的公开依据编号。未证实量额单位时保留下四项零值，
// 仅开放 BeijingBarsEndpoint。单位与每手股数的依据编号写入 UnitReference。
// 两个编号均不得包含凭据或资料原文。
type BeijingSeries struct {
	ID                     model.InstrumentID
	Dates                  model.DateRange
	Period                 stock.Period
	Reference              string
	VolumeUnit, AmountUnit model.Unit
	SharesPerLot           int64
	UnitReference          string
}

var referenceID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,39}$`)

func (s BeijingSeries) valid() bool {
	id, err := stocklist.ID(s.ID.Code+".BJ", "BJ", s.ID.Code)
	if err != nil || id != s.ID || !strings.HasPrefix(id.Code, "920") ||
		s.Dates.Validate() != nil || s.Dates.Start < "2025-10-09" || !referenceID.MatchString(s.Reference) ||
		s.Period != stock.Day && s.Period != stock.Week && s.Period != stock.Month {
		return false
	}
	if s.UnitReference == "" {
		return s.VolumeUnit == "" && s.AmountUnit == "" && s.SharesPerLot == 0
	}
	volume := s.VolumeUnit == model.UnitShare && s.SharesPerLot == 0 || s.VolumeUnit == model.UnitLot && s.SharesPerLot > 0
	amount := s.AmountUnit == model.UnitCurrency || s.AmountUnit == model.UnitThousand || s.AmountUnit == model.UnitTenThousand
	return referenceID.MatchString(s.UnitReference) && volume && amount
}

type beijingSource struct {
	base   provider
	series map[model.InstrumentID][]BeijingSeries
}

// NewBeijingClient 单独注册已核实的北交所 920 股票。只用 config 的传输和策略，
// ConfirmedCNY 必须留空。按周期独立声明单位，不从沪深口径或其他周期外推。
// 同一证券、周期的各有效期不可重叠，也不可跨期查询。
func NewBeijingClient(config Config, confirmed []BeijingSeries, options ...guanchao.Option) (*guanchao.Client, error) {
	if len(config.ConfirmedCNY) != 0 || len(confirmed) == 0 {
		return nil, model.ErrInvalidRequest
	}
	c, err := httpClient(config.Transport, config.Policy, config.Diagnose, options)
	if err != nil {
		return nil, err
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, err
	}
	b := beijingSource{base: provider{location: loc, symbols: make(map[model.InstrumentID]string)}, series: make(map[model.InstrumentID][]BeijingSeries)}
	raw, standard := map[stock.Period]bool{}, map[stock.Period]bool{}
	for _, s := range confirmed {
		if !s.valid() {
			return nil, model.ErrInvalidRequest
		}
		for _, prev := range b.series[s.ID] {
			if prev.Period == s.Period && prev.Dates.Start <= s.Dates.End && prev.Dates.End >= s.Dates.Start {
				return nil, model.NewError(model.ErrInvalidRequest, stock.ErrBarTerms)
			}
		}
		b.series[s.ID] = append(b.series[s.ID], s)
		b.base.symbols[s.ID] = s.ID.Code + ".BJ"
		raw[s.Period] = true
		if s.UnitReference != "" {
			standard[s.Period] = true
		}
	}
	var all, daily, bars []guanchao.Scope
	for _, period := range []stock.Period{stock.Day, stock.Week, stock.Month} {
		scope := guanchao.Scope{Market: model.MarketCN, Venue: model.VenueBJSE, Asset: model.AssetStock, Granularity: string(period)}
		if raw[period] {
			all = append(all, scope)
		}
		if !standard[period] {
			continue
		}
		if period == stock.Day {
			daily = append(daily, scope)
		} else {
			bars = append(bars, scope)
		}
	}
	const env = guanchao.Local | guanchao.Server | guanchao.Scheduled
	if err := guanchao.RegisterFor(c, BeijingBarsEndpoint(), Source, model.MethodOnline, all, builtin.Bind(Source, model.MethodOnline, b.reported), env); err != nil {
		return nil, err
	}
	if len(daily) != 0 {
		if err := guanchao.RegisterFor(c, stock.DailyEndpoint(), Source, model.MethodOnline, daily, builtin.Bind(Source, model.MethodOnline, b.daily), env); err != nil {
			return nil, err
		}
	}
	if len(bars) != 0 {
		if err := guanchao.RegisterFor(c, stock.BarEndpoint(), Source, model.MethodOnline, bars, builtin.Bind(Source, model.MethodOnline, b.bars), env); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// 返回绑定单次请求的副本，同一客户端并发查不同单位或时期时不会互相覆盖。
func (b beijingSource) selectSeries(id model.InstrumentID, dates model.DateRange, period stock.Period, standard bool) (provider, error) {
	for _, s := range b.series[id] {
		if s.Period == period && s.Dates.Contains(dates.Start) && s.Dates.Contains(dates.End) {
			if standard && s.UnitReference == "" {
				return provider{}, model.NewError(model.ErrNotCovered, model.ErrUnitMismatch)
			}
			p := b.base
			p.beijing = &s
			return p, nil
		}
	}
	return provider{}, model.ErrNotCovered
}

func (b beijingSource) daily(ctx context.Context, q stock.DailyRequest, cursor string) (guanchao.Page[stock.DailyInput], error) {
	p, err := b.selectSeries(q.ID, q.Dates, stock.Day, true)
	if err != nil {
		return guanchao.Page[stock.DailyInput]{}, err
	}
	return p.daily(ctx, q, cursor)
}

func (b beijingSource) bars(ctx context.Context, q stock.BarRequest, cursor string) (guanchao.Page[stock.BarInput], error) {
	p, err := b.selectSeries(q.ID, q.Dates, q.Period, true)
	if err != nil {
		return guanchao.Page[stock.BarInput]{}, err
	}
	return p.bars(ctx, q, cursor)
}

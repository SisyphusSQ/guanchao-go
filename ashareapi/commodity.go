package ashareapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/model"
)

// CommodityBar 仅启用匿名 kline 单个境外商品品种的日线窗口。
const CommodityBar Product = "commodity_bar"

// CommoditySeries 是来源品种代码，不标识实际交割月，也不表示主力或连续合约。
type CommoditySeries string

const (
	COMEXGold   CommoditySeries = "fuGC"
	WTICrude    CommoditySeries = "fuCL"
	COMEXCopper CommoditySeries = "fuHG"
)

// ErrUnidentifiedContract 表示未给出具体合约身份、交割月或换月规则。
var ErrUnidentifiedContract = errors.New("ashareapi: underlying contract not identified")

// ContractReference 仅列交易所的标准品种资料。不能据此推断匿名日线的报价缩放、
// 来源日期时区或夜盘归属。Zone 表示查阅交易所交易时段时所用的时区。
type ContractReference struct {
	Venue    model.Venue
	Root     string
	Currency model.Currency
	Per      string
	Zone     string
}

// CommodityDay 只保留供应商按 date 报告的原始十进制数，不换算价格或量。
// Last 为日线 last，最新行可能仍在变化，不能当作结算值、实时成交或已经定稿的收盘价。
// 指针为空表示该字段缺失或异常，详见 Failures。Reference 只作标准合约规则对照。
type CommodityDay struct {
	Series                CommoditySeries
	Reference             ContractReference
	Date                  model.Date
	Open, High, Low, Last *model.Decimal
	Volume, OpenInterest  *model.Decimal
	Echoed                bool
	Upstream              string
	Received              model.Instant
	ServiceStale          bool
	ServiceAge            *time.Duration `json:",omitempty"`
	Degraded              bool
	Reason                string         `json:",omitempty"`
	RetryAfter            *time.Duration `json:",omitempty"`
}

var references = map[CommoditySeries]ContractReference{
	COMEXGold:   {Venue: "COMEX", Root: "GC", Currency: model.CurrencyUSD, Per: "troy_ounce", Zone: "America/Chicago"},
	WTICrude:    {Venue: "NYMEX", Root: "CL", Currency: model.CurrencyUSD, Per: "barrel", Zone: "America/Chicago"},
	COMEXCopper: {Venue: "COMEX", Root: "HG", Currency: model.CurrencyUSD, Per: "pound", Zone: "America/Chicago"},
}

func commodityScope(s CommoditySeries) (guanchao.Scope, error) {
	ref, ok := references[s]
	if !ok {
		return guanchao.Scope{}, model.ErrUnsupported
	}
	return guanchao.Scope{Market: "US", Venue: ref.Venue, Asset: model.AssetFuture, Granularity: "day"}, nil
}

var commodityEndpoint = guanchao.NewEndpoint[CommoditySeries, CommodityDay]("commodity.reported_day", commodityScope)

// CommodityEndpoint 查询一个来源品种最近至多三十个日期的原报，按日期降序返回。
// 未核合约、来源计价单位和交易场次时保留部分结果，不会发其它请求补齐。
func CommodityEndpoint() *guanchao.Endpoint[CommoditySeries, CommodityDay] {
	ep := *commodityEndpoint
	return &ep
}

func (p *provider) registerCommodity(c *guanchao.Client) error {
	metals, _ := commodityScope(COMEXGold)
	oil, _ := commodityScope(WTICrude)
	return guanchao.RegisterFor(c, CommodityEndpoint(), Source, model.MethodOnline, []guanchao.Scope{metals, oil},
		builtin.Bind(Source, model.MethodOnline, p.commodity), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

func (p *provider) commodity(ctx context.Context, s CommoditySeries, cursor string) (guanchao.Page[CommodityDay], error) {
	var page guanchao.Page[CommodityDay]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	ref, ok := references[s]
	if !ok {
		return page, model.ErrUnsupported
	}
	raw, err := p.read(ctx, "kline", url.Values{"code": {string(s)}, "period": {"day"}, "count": {"30"}})
	if err != nil {
		return page, err
	}
	if !label.MatchString(raw.Source) {
		return page, raw.rejected(model.ErrProtocol)
	}
	base := CommodityDay{Series: s, Reference: ref, Upstream: raw.Source, Received: raw.Received,
		ServiceStale: raw.Stale, Degraded: raw.Degraded, Reason: safeReason(raw.Reason)}
	if base.ServiceAge, err = seconds(raw.Age); err != nil {
		return page, raw.rejected(err)
	}
	base.RetryAfter, _ = seconds(raw.Retry)
	days, err := priceDays(raw.Data, string(s))
	if err != nil {
		return page, raw.rejected(err)
	}
	out := &page.Result
	out.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate,
		Collected: &raw.Received, Coverage: model.Coverage{Market: "US"}}
	out.Failures = raw.priceFailures(string(s), out.Meta.Coverage)
	for _, day := range days {
		meta := out.Meta
		meta.Coverage.Dates = &model.DateRange{Start: day.Date, End: day.Date}
		if day.duplicate {
			out.Failures = append(out.Failures, model.Failure{Object: string(s), Coverage: meta.Coverage, Err: model.NewError(model.ErrData, guanchao.ErrKeyConflict)})
			continue
		}
		v := base
		v.Date, v.Echoed = day.Date, day.echoed()
		if v.read(day, &meta, out) {
			out.Records = append(out.Records, model.Record[CommodityDay]{Meta: &meta, Value: v})
		}
	}
	// 上游的日期序列本身不是合约、量纲或时段证明。不能因 30 行都可读便声明完整。
	gap := func(name string, cause error) {
		out.Failures = append(out.Failures, model.Failure{Object: name, Coverage: out.Meta.Coverage, Err: model.NewError(model.ErrNotCovered, cause)})
	}
	gap("contract", ErrUnidentifiedContract)
	gap("source_unit", model.ErrUnitMismatch)
	gap("session", model.ErrTimeUncertain)
	out.Completeness = model.Partial
	if len(out.Records) == 0 {
		out.Completeness = model.Failed
	}
	switch string(raw.RangeCapped) {
	case "", "null", "false":
	default:
		page.Info.Truncated = true
		if out.Completeness == model.Failed {
			gap("window", guanchao.ErrTruncated)
		}
	}
	return page, nil
}

func (v *CommodityDay) read(raw priceDay, meta *model.Provenance, out *model.Result[CommodityDay]) bool {
	anyValue := false
	for _, col := range []struct {
		name     string
		raw      json.RawMessage
		dst      **model.Decimal
		quantity bool
	}{
		{"open", raw.Open, &v.Open, false}, {"high", raw.High, &v.High, false}, {"low", raw.Low, &v.Low, false}, {"last", raw.Last, &v.Last, false},
		{"volume", raw.Volume, &v.Volume, true}, {"openInterest", raw.OpenInterest, &v.OpenInterest, true},
	} {
		value, failure := rawNumber(col.raw)
		// WTI 历史上出现过负价，不能套用股票现价校验。
		if value != nil && col.quantity && value.Sign() < 0 {
			failure = model.NewError(model.ErrData, model.ErrInvalidValue)
		}
		if failure != nil {
			out.Failures = append(out.Failures, model.Failure{Object: string(v.Series) + "." + col.name, Coverage: meta.Coverage, Err: failure})
			continue
		}
		*col.dst = value
		anyValue = true
	}
	return anyValue
}

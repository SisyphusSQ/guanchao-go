package quantsonar

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	// ConnectFunds 只取互联互通日资金表原数，不代表已核实净买入。
	ConnectFunds Product = "moneyflow-hsgt"
	// NorthboundHoldings 为单只沪深股票的北向持有量原报。
	NorthboundHoldings Product = "northbound-holdings"
	// SouthboundHoldings 为单只香港股票按沪深通道分别报告的持有量。
	SouthboundHoldings Product = "southbound-holdings"
)

// ErrConnectBasis 表示原报缺少可核实的金额口径或持股分母、统计期等依据。
var ErrConnectBasis = errors.New("quantsonar: unverified connect reporting basis")

// ConnectFundReport 保留 trade_date 和各资金列。来源没有说明单位、币种和计算方式。
// nil 表示缺项或无效值，原报零值仍指向零，不能向别的日期沿用。
type ConnectFundReport struct {
	TradeDate                    model.Date
	ShanghaiNorth, ShenzhenNorth *model.Decimal
	ShanghaiSouth, ShenzhenSouth *model.Decimal
	NorthMoney, SouthMoney       *model.Decimal
}

const connectMarket model.Market = "CN_HK"

func connectDates(dates model.DateRange, channel flow.Channel) error {
	if dates.Validate() != nil {
		return model.ErrInvalidRequest
	}
	rule, err := channel.Disclosure(dates.Start)
	if err != nil {
		return model.ErrNotCovered
	}
	today, err := model.DateAt(time.Now(), rule.Zone)
	if err != nil || dates.End > today {
		return model.ErrNotCovered
	}
	return nil
}

func fundScope(dates model.DateRange) (guanchao.Scope, error) {
	return guanchao.Scope{Market: connectMarket, Granularity: "day", Dates: &dates}, connectDates(dates, flow.ShanghaiNorth)
}

var connectFundsEP = guanchao.NewEndpoint[model.DateRange, ConnectFundReport]("flow.connect_funds", fundScope)

// ConnectFundsEndpoint 查询一个日期或闭区间的资金表，同时保留上海和深圳两条路径。
func ConnectFundsEndpoint() *guanchao.Endpoint[model.DateRange, ConnectFundReport] {
	ep := *connectFundsEP
	return &ep
}

func registerConnect(c *guanchao.Client, p Product) error {
	const env = guanchao.Local | guanchao.Server | guanchao.Scheduled
	const method = model.MethodOnline
	if p == ConnectFunds {
		scopes := []guanchao.Scope{{Market: connectMarket, Granularity: "day"}}
		return guanchao.RegisterFor(c, ConnectFundsEndpoint(), Source, method, scopes, builtin.Bind(Source, method, fetchFunds), env)
	}
	ep := NorthboundHoldingsEndpoint()
	scopes := []guanchao.Scope{
		{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Granularity: "day"},
		{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Granularity: "day"},
	}
	if p == SouthboundHoldings {
		ep = SouthboundHoldingsEndpoint()
		scopes = []guanchao.Scope{{Market: "HK", Venue: "XHKG", Asset: model.AssetStock, Granularity: "day"}}
	}
	return guanchao.RegisterFor(c, ep, Source, method, scopes, builtin.Bind(Source, method, p.fetchHoldings), env)
}

type connectBatch struct {
	id       *model.InstrumentID
	coverage model.Coverage
	failures []model.Failure
	seen     map[connectKey]bool
}

type connectKey struct {
	day     model.Date
	channel flow.Channel
}

func (b *connectBatch) fail(day model.Date, object string, kind model.ErrorKind, cause error) {
	cov := b.coverage
	if day != "" {
		cov.Dates = &model.DateRange{Start: day, End: day}
	}
	b.failures = append(b.failures, model.Failure{Instrument: b.id, Coverage: cov, Object: object, Err: model.NewError(kind, cause)})
}

func (b *connectBatch) observe(day model.Date, channel flow.Channel) {
	key := connectKey{day, channel}
	if b.seen[key] {
		b.fail(day, "trade_date", model.ErrData, guanchao.ErrKeyConflict)
	}
	b.seen[key] = true
}

func (b *connectBatch) day(s string) (model.Date, error) {
	d, err := date(s)
	if err != nil || !b.coverage.Dates.Contains(d) {
		return "", model.ErrProtocol
	}
	return d, nil
}

func readConnect[T any](ctx context.Context, p Product, cursor string, dates model.DateRange, id *model.InstrumentID, code string, decode func(*connectBatch, json.RawMessage) (T, error)) (guanchao.Page[T], error) {
	if cursor != "" {
		return guanchao.Page[T]{}, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	args := url.Values{}
	compact := func(d model.Date) string { return strings.ReplaceAll(string(d), "-", "") }
	if dates.Start == dates.End {
		args.Set("trade_date", compact(dates.Start))
	} else {
		args.Set("start_date", compact(dates.Start))
		args.Set("end_date", compact(dates.End))
	}
	b := connectBatch{id: id, coverage: model.Coverage{Market: connectMarket, Dates: &dates}, seen: make(map[connectKey]bool)}
	if id != nil {
		b.coverage.Market = id.Market
		args.Set("symbol", code)
	}
	meta := model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: b.coverage}
	page, err := rows(ctx, "/v1/flows/"+string(p), args, meta, 6000, func(raw json.RawMessage) (T, error) { return decode(&b, raw) })
	if err != nil || len(page.Result.Records) == 0 {
		return page, err
	}
	// 交易日并不能证明实际披露时刻、期间定义、原报版本或窗口完整。
	b.fail("", "publication", model.ErrNotCovered, model.ErrTimeUncertain)
	b.fail("", "basis", model.ErrNotCovered, ErrConnectBasis)
	page.Result.Failures = append(page.Result.Failures, b.failures...)
	page.Result.Completeness = model.Partial
	return page, nil
}

func fetchFunds(ctx context.Context, dates model.DateRange, cursor string) (guanchao.Page[ConnectFundReport], error) {
	return readConnect(ctx, ConnectFunds, cursor, dates, nil, "", (*connectBatch).fund)
}

func (b *connectBatch) fund(raw json.RawMessage) (ConnectFundReport, error) {
	var v ConnectFundReport
	var w struct {
		Day   string          `json:"trade_date"`
		HGTSS json.RawMessage `json:"hgt_ss"`
		HGTSZ json.RawMessage `json:"hgt_sz"`
		GGTSS json.RawMessage `json:"ggt_ss"`
		GGTSZ json.RawMessage `json:"ggt_sz"`
		North json.RawMessage `json:"north_money"`
		South json.RawMessage `json:"south_money"`
	}
	if strictjson.DecodeExtensible(raw, &w) != nil {
		return v, model.ErrProtocol
	}
	d, err := b.day(w.Day)
	if err != nil {
		return v, err
	}
	v.TradeDate = d
	b.observe(d, "")
	for _, f := range []struct {
		name    string
		channel flow.Channel
		raw     json.RawMessage
		dst     **model.Decimal
	}{
		{"hgt_ss", flow.ShanghaiNorth, w.HGTSS, &v.ShanghaiNorth}, {"hgt_sz", flow.ShenzhenNorth, w.HGTSZ, &v.ShenzhenNorth},
		{"ggt_ss", flow.ShanghaiSouth, w.GGTSS, &v.ShanghaiSouth}, {"ggt_sz", flow.ShenzhenSouth, w.GGTSZ, &v.ShenzhenSouth},
		{"north_money", "", w.North, &v.NorthMoney}, {"south_money", "", w.South, &v.SouthMoney},
	} {
		value, e := number(f.raw, "", "")
		if e != nil {
			b.fail(d, f.name, model.ErrData, e)
			continue
		}
		*f.dst = value.Number
		if f.channel != "" {
			_, e = f.channel.Disclosure(d)
		}
		if e != nil || value.Number == nil {
			b.fail(d, f.name, model.ErrNotCovered, e)
		}
	}
	return v, nil
}

package tickflow

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/regular"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/overseas"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// OverseasHistoryConfig 使用可信、匿名、单跳的历史行情传输，不使用账户或实时权限。
type OverseasHistoryConfig IndexConfig

// String 隐藏传输和回调。
func (OverseasHistoryConfig) String() string { return "tickflow.OverseasHistoryConfig" }

// GoString 不展开配置。
func (c OverseasHistoryConfig) GoString() string { return c.String() }

type foreignStock struct {
	symbol, zone string
	currency     model.Currency
}

type overseasWatchlist map[model.InstrumentID]foreignStock

var (
	hkStockCode = regexp.MustCompile(`^[0-9]{5}$`)
	usStockCode = regexp.MustCompile(`^[A-Z]+$`)
)

// NewOverseasHistoryClient 只登记 00700.HK 和 AAPL.US 的未复权日线收盘价。
// 限本人非商业研究。每次查询一个证券，不含指数、盘中或延长时段独立报价。
func NewOverseasHistoryClient(config OverseasHistoryConfig, options ...guanchao.Option) (*guanchao.Client, error) {
	return NewOverseasWatchlistClient(config, map[model.InstrumentID]model.Currency{
		{Market: "HK", Venue: "XHKG", Asset: model.AssetStock, Code: "00700"}: model.CurrencyHKD,
		{Market: "US", Venue: "XNAS", Asset: model.AssetStock, Code: "AAPL"}:  model.CurrencyUSD,
	}, options...)
}

// NewOverseasWatchlistClient 只登记 confirmed 内的港元或美元普通股，限本人非商业研究。
// 调用方须核实查询期间的证券身份、上市场所及币种。来源代码不区分美股上市场所。
// 每次查询一只股票已结束常规时段的日线收盘价，不自动添加默认名单。
func NewOverseasWatchlistClient(config OverseasHistoryConfig, confirmed map[model.InstrumentID]model.Currency, options ...guanchao.Option) (*guanchao.Client, error) {
	if len(confirmed) == 0 {
		return nil, model.ErrInvalidRequest
	}
	stocks := make(overseasWatchlist, len(confirmed))
	symbols := make(map[string]bool, len(confirmed))
	var scopes []guanchao.Scope
	for id, currency := range confirmed {
		if id.Asset != model.AssetStock {
			return nil, model.ErrInvalidRequest
		}
		var zone string
		switch {
		case id.Market == "HK" && id.Venue == "XHKG" && currency == model.CurrencyHKD &&
			hkStockCode.MatchString(id.Code) && id.Code[0] != '8': // 8 字头为人民币柜台
			zone = "Asia/Hong_Kong"
		case id.Market == "US" && (id.Venue == "XNAS" || id.Venue == "XNYS") &&
			currency == model.CurrencyUSD && usStockCode.MatchString(id.Code):
			zone = "America/New_York"
		default:
			return nil, model.ErrInvalidRequest
		}
		symbol := id.Code + "." + string(id.Market)
		if symbols[symbol] {
			return nil, model.NewError(model.ErrInvalidRequest, model.ErrAmbiguousCode)
		}
		symbols[symbol] = true
		stocks[id] = foreignStock{symbol: symbol, zone: zone, currency: currency}
		scope := guanchao.Scope{Market: id.Market, Venue: id.Venue, Asset: id.Asset, Granularity: "day"}
		if !slices.Contains(scopes, scope) {
			scopes = append(scopes, scope)
		}
	}
	c, err := httpClient(config.Transport, config.Policy, config.Diagnose, options)
	if err != nil {
		return nil, err
	}
	const uses = guanchao.Local | guanchao.Server | guanchao.Scheduled
	if err := guanchao.RegisterFor(c, overseas.ReportedCloseEndpoint(), Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, stocks.overseasClose), uses); err != nil {
		return nil, err
	}
	return c, nil
}

// 当地交易日以该市场日历为准。美东常规场次结束时纽约仍是同一个自然日。
func regularClose(cal *calendar.Calendar, day model.Date, at time.Time) (time.Time, error) {
	d, err := cal.Lookup(day, at)
	if err != nil {
		return time.Time{}, err
	}
	if d.Status != calendar.Open {
		return time.Time{}, model.ErrNotCovered
	}
	end, err := regular.End(d, cal.Info().Zone)
	if err != nil {
		return time.Time{}, err
	}
	if end.After(at) {
		return time.Time{}, model.ErrNotCovered
	}
	return end, nil
}

func (stocks overseasWatchlist) overseasClose(ctx context.Context, q overseas.CloseRequest, cursor string) (guanchao.Page[overseas.ReportedClose], error) {
	var page guanchao.Page[overseas.ReportedClose]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	market, ok := stocks[q.ID]
	if !ok {
		return page, model.ErrUnsupported
	}
	if q.Calendar.Info().Zone != market.zone {
		return page, model.ErrInvalidRequest
	}
	loc, err := time.LoadLocation(market.zone)
	if err != nil {
		return page, err
	}
	start, _ := time.ParseInLocation(time.DateOnly, string(q.Days[0]), loc)
	last, _ := time.ParseInLocation(time.DateOnly, string(q.Days[len(q.Days)-1]), loc)
	end := last.AddDate(0, 0, 1)
	// 以公历天数加一检查是否触顶，不用跨夏令时的当地小时数推算天数。
	midnight := func(d time.Time) time.Time { return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC) }
	count := int(midnight(end).Sub(midnight(start))/(24*time.Hour)) + 1
	if count > 10000 {
		return page, model.NewError(model.ErrNotCovered, stock.ErrSourceLimit)
	}
	now := time.Now()
	for _, day := range q.Days {
		if _, err := regularClose(q.Calendar, day, now); err != nil {
			return page, &calendar.DayError{Date: day, Err: err}
		}
	}
	req := guanchao.HTTPRequest{Method: http.MethodGet, URL: klineURL(origin, market.symbol, "1d", count, start, end)}
	h := dailyHistory[overseas.ReportedClose]{
		provider: provider{location: loc, symbols: map[model.InstrumentID]string{q.ID: market.symbol}},
		asset:    model.AssetStock,
		missing:  overseas.ErrMissingClose,
		read: func(row historyRow, out *model.Result[overseas.ReportedClose]) (overseas.ReportedClose, bool) {
			return market.readClose(q.Calendar, row, out)
		},
	}
	return h.loadDays(ctx, q.ID, q.Days, req, count, "1d")
}

func (m foreignStock) readClose(cal *calendar.Calendar, row historyRow, out *model.Result[overseas.ReportedClose]) (overseas.ReportedClose, bool) {
	fail := func(field string, err error) (overseas.ReportedClose, bool) {
		out.Failures = append(out.Failures, failure(row.id, model.DateRange{Start: row.day, End: row.day}, field, err))
		return overseas.ReportedClose{}, false
	}
	// 接收时若有新的临时安排可见，不能按发出前的结束时间采用这一行。
	end, err := regularClose(cal, row.day, out.Meta.Collected.Time())
	if err != nil {
		return fail("session", err)
	}
	raw := string(row.col.Close[row.i])
	if raw == "null" {
		return fail("close", model.NewError(model.ErrNotCovered, overseas.ErrMissingClose))
	}
	n, err := (table.Cell{Raw: raw}).Decimal()
	if err != nil || n.Sign() <= 0 {
		return fail("close", model.ErrData)
	}
	// readDays 已逐个验证时间戳是当地交易日零点。
	ms, _ := strconv.ParseInt(string(row.col.Timestamp[row.i]), 10, 64)
	return overseas.ReportedClose{
		ID: row.id, Day: row.day, Symbol: row.symbol, Zone: m.zone, Version: Version,
		TimestampMS: ms, RegularEnd: end, Received: *out.Meta.Collected,
		Close: model.Value{Number: &n, Unit: model.UnitCurrency, Currency: m.currency},
		Basis: stock.Unadjusted, Status: stock.Provisional,
	}, true
}

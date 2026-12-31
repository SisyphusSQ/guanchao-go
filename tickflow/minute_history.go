package tickflow

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow/realtime"
)

// MinuteHistoryConfig 将凭据限定到本人逐项确认在市身份、人民币币种、分钟权益
// 和历史区间的请求。构造时只保存允许范围，不发送请求，不代为取得权限。
type MinuteHistoryConfig struct {
	Token     guanchao.TokenSource          `json:"-"`
	Transport http.RoundTripper             `json:"-"`
	Confirmed []stock.MinuteHistoryRequest  `json:"-"`
	Diagnose  func(guanchao.HTTPDiagnostic) `json:"-"`
}

// String 不展示凭据或所选历史查询。
func (MinuteHistoryConfig) String() string { return "tickflow.MinuteHistoryConfig" }

// GoString 隐藏调试配置。
func (c MinuteHistoryConfig) GoString() string { return c.String() }

type minuteProduct struct {
	url, symbol string
	count       int
}

// NewMinuteHistoryClient 只登记账户版历史分钟。每次查询一只、一天、一个周期。
// 没有匿名回退、跨日补录或自动续取。不同客户端的账户总额度仍由调用方管理。
func NewMinuteHistoryClient(cfg MinuteHistoryConfig, opts ...guanchao.Option) (*guanchao.Client, error) {
	if cfg.Transport == nil || len(cfg.Confirmed) == 0 {
		return nil, model.ErrInvalidRequest
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, err
	}
	today := model.Date(time.Now().In(loc).Format(time.DateOnly))
	products := make(map[stock.MinuteHistoryRequest]minuteProduct, len(cfg.Confirmed))
	urls := make(map[string]bool, len(cfg.Confirmed))
	venues := map[model.Venue]bool{}
	var scopes []guanchao.Scope
	for _, q := range cfg.Confirmed {
		if err := q.Validate(); err != nil {
			return nil, err
		}
		if q.Date >= today {
			return nil, model.ErrNotCovered
		}
		sym, err := realtime.Symbol(q.ID)
		if err != nil {
			return nil, err
		}
		start, err := time.ParseInLocation(time.DateOnly, string(q.Date), loc)
		if err != nil {
			return nil, model.ErrInvalidTime
		}
		end := start.AddDate(0, 0, 1)
		// 自然日全部分钟再多留一位识别触顶，不把 240 条当作服务端的完整性承诺。
		count := int(end.Sub(start)/time.Minute) + 1
		url := klineURL(quoteOrigin, sym, string(q.Period), count, start, end)
		products[q] = minuteProduct{url: url, symbol: sym, count: count}
		urls[url] = true
		if !venues[q.ID.Venue] {
			venues[q.ID.Venue] = true
			scopes = append(scopes, guanchao.Scope{Market: q.ID.Market, Venue: q.ID.Venue, Asset: q.ID.Asset, Granularity: "minute"})
		}
	}
	c := restClient(QuoteConfig{Token: cfg.Token, Transport: cfg.Transport, Diagnose: cfg.Diagnose}, 0, 1<<20, func(target string) bool { return urls[target] }, opts)
	fetch := func(ctx context.Context, q stock.MinuteHistoryRequest, cursor string) (guanchao.Page[stock.ReportedMinuteBar], error) {
		var page guanchao.Page[stock.ReportedMinuteBar]
		if cursor != "" {
			return page, guanchao.ErrCursor
		}
		p, ok := products[q]
		if !ok {
			return page, model.ErrNotCovered
		}
		resp, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodGet, URL: p.url, RequireAuth: true})
		if err != nil {
			return page, err
		}
		at, err := model.ParseInstant(time.Now().UTC().Format(time.RFC3339Nano))
		if err != nil {
			return page, err
		}
		col, err := readBatchColumns(resp, p.symbol, p.count, model.AssetStock, string(q.Period))
		cov := model.Coverage{Market: q.ID.Market, Dates: &model.DateRange{Start: q.Date, End: q.Date}}
		page.Result.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionMillisecond, Collected: &at, Coverage: cov}
		if errors.Is(err, model.ErrNotCovered) {
			page.Result.Completeness = model.NotCovered
			return page, nil
		}
		if err != nil {
			return page, err
		}
		if len(col.Timestamp) == 0 {
			page.Result.Completeness = model.Complete
			return page, nil
		}
		return p.decode(ctx, q, col, page, loc)
	}
	if err := guanchao.RegisterFor(c, stock.MinuteHistoryEndpoint(), Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, fetch), guanchao.Local|guanchao.Server|guanchao.Scheduled); err != nil {
		return nil, err
	}
	return c, nil
}

func (p minuteProduct) decode(ctx context.Context, q stock.MinuteHistoryRequest, col columns, page guanchao.Page[stock.ReportedMinuteBar], loc *time.Location) (guanchao.Page[stock.ReportedMinuteBar], error) {
	out := &page.Result
	cov, received := out.Meta.Coverage, *out.Meta.Collected
	fail := func(obj string, kind model.ErrorKind, cause error) {
		out.Failures = append(out.Failures, model.Failure{Object: obj, Instrument: &q.ID, Coverage: cov, Err: model.NewError(kind, cause)})
	}
	// 同一标签没有可选定的版次，冲突行均隔离。保留其余行在来源中的顺序。
	counts := make(map[int64]int)
	labels := make([]time.Time, len(col.Timestamp))
	for i, raw := range col.Timestamp {
		if err := ctx.Err(); err != nil {
			return guanchao.Page[stock.ReportedMinuteBar]{}, err
		}
		ms, err := strconv.ParseInt(string(raw), 10, 64)
		t := time.UnixMilli(ms).In(loc)
		if err != nil || model.Date(t.Format(time.DateOnly)) != q.Date || t.After(received.Time()) || t.Second() != 0 || t.Nanosecond() != 0 {
			fail("row."+strconv.Itoa(i+1)+".timestamp", model.ErrData, model.ErrInvalidTime)
			continue
		}
		counts[ms]++
		labels[i] = t
	}
	for i, t := range labels {
		if err := ctx.Err(); err != nil {
			return guanchao.Page[stock.ReportedMinuteBar]{}, err
		}
		if t.IsZero() {
			continue
		}
		obj := "row." + strconv.Itoa(i+1)
		if counts[t.UnixMilli()] > 1 {
			fail(obj+".timestamp", model.ErrData, guanchao.ErrKeyConflict)
			continue
		}
		var fields stock.IntradayPoint
		if field, err := col.minute(i, &fields); err != nil {
			fail(obj+"."+field, model.ErrData, err)
			continue
		}
		label, err := model.ParseInstant(t.Format(time.RFC3339Nano))
		if err != nil {
			fail(obj+".timestamp", model.ErrData, err)
			continue
		}
		v := stock.ReportedMinuteBar{MinuteHistoryRequest: q, From: stock.Minute1, Symbol: p.symbol, Version: "tickflow-v1.klines.minute", Zone: zone, At: label, Received: received,
			Open: *fields.Open, High: *fields.High, Low: *fields.Low, Close: *fields.Price, Volume: *fields.Volume, Amount: *fields.Amount}
		out.Records = append(out.Records, model.Record[stock.ReportedMinuteBar]{Value: v})
	}
	if len(col.Timestamp) >= p.count {
		fail("count", model.ErrNotCovered, guanchao.ErrTruncated)
	}
	if len(out.Records) == 0 {
		out.Completeness = model.Failed
		return page, nil
	}
	fail("label_and_coverage", model.ErrNotCovered, model.ErrTimeUncertain)
	fail("quantity_units", model.ErrNotCovered, model.ErrUnitMismatch)
	out.Completeness = model.Partial
	return page, nil
}

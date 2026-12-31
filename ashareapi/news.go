package ashareapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// StockNews 是账户端点 /v1/news 的个股资讯列表，不包含详情或正文读取权。
const StockNews Product = "stock_news"

// StockNewsQuery 指定本人有权查询的沪深证券，每只单独请求一次，Limit 为每只取 1 至 100 条。
// ReportsOnly 使用来源的研报栏目筛选，不请求研报原文。
// Dates 可按 time 原文日期在返回窗口内筛选，不能据此证明历史区间完整。
type StockNewsQuery struct {
	Stocks      []model.InstrumentID
	Limit       int
	ReportsOnly bool
	Dates       *model.DateRange
}

// NewsItem 是一只证券请求命中的一条列表索引。Requested 是筛选条件，
// Echoed 只在返回项明确回显该代码时为真。相同 ID 的不同筛选命中分别保留。
// RawTime 未注明时区；HasLink 仅说明带有链接，不暴露可能有签名的地址。
type NewsItem struct {
	AccountDelivery
	ID                         string
	Requested                  model.InstrumentID
	Echoed, ReportsOnly        bool
	Publisher, Title, Category string
	RawTime                    string
	HasLink                    bool
}

var newsScope = guanchao.Scope{Market: model.MarketCN, Asset: model.AssetStock, Granularity: "event"}

var stockNewsEndpoint = guanchao.NewEndpoint[StockNewsQuery, NewsItem]("news.reported_stocks", func(q StockNewsQuery) (guanchao.Scope, error) {
	if len(q.Stocks) == 0 || q.Limit < 1 || q.Limit > 100 || q.Dates != nil && q.Dates.Validate() != nil {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	seen := map[model.InstrumentID]bool{}
	for _, id := range q.Stocks {
		if !ashare.InSHSZRange(id) {
			return guanchao.Scope{}, model.ErrUnsupported
		}
		if seen[id] {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		seen[id] = true
	}
	scope := newsScope
	scope.Dates = q.Dates
	return scope, nil
})

// StockNewsEndpoint 只返回原始筛选命中。证券之间不依赖标题或相同时间推断关联。
// 拒权、限流、额度不足、传输或协议异常会停止后续请求。单券缺报不覆盖已有结果。
func StockNewsEndpoint() *guanchao.Endpoint[StockNewsQuery, NewsItem] {
	ep := *stockNewsEndpoint
	return &ep
}

func (a *account) registerNews(c *guanchao.Client) error {
	return guanchao.RegisterFor(c, StockNewsEndpoint(), Source, model.MethodOnline, []guanchao.Scope{newsScope},
		builtin.Bind(Source, model.MethodOnline, a.news), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

func stockCode(id model.InstrumentID) string {
	if id.Venue == model.VenueXSHG {
		return "sh" + id.Code
	}
	return "sz" + id.Code
}

func failureKind(err error) model.ErrorKind {
	if errors.Is(err, context.Canceled) {
		return model.ErrCanceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return model.ErrTimeout
	}
	if problem, ok := err.(*model.QueryError); ok {
		return problem.Kind
	}
	var kind model.ErrorKind
	if errors.As(err, &kind) {
		return kind
	}
	return model.ErrTransport
}

func (a *account) news(ctx context.Context, q StockNewsQuery, cursor string) (guanchao.Page[NewsItem], error) {
	var page guanchao.Page[NewsItem]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	out := &page.Result
	cov := model.Coverage{Market: model.MarketCN, Dates: q.Dates}
	out.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Coverage: cov, Origin: model.OriginRaw, Precision: model.PrecisionUnknown}
	var stop error
	for _, id := range q.Stocks {
		fail := func(object string, kind model.ErrorKind, cause error) {
			out.Failures = append(out.Failures, model.Failure{Instrument: &id, Object: object, Coverage: cov, Err: model.NewError(kind, cause)})
		}
		if stop != nil {
			fail("skipped", failureKind(stop), stop)
			continue
		}
		symbol := stockCode(id)
		vals := url.Values{"code": {symbol}, "limit": {strconv.Itoa(q.Limit)}}
		if q.ReportsOnly {
			vals.Set("type", "1")
		}
		raw, err := a.read(ctx, "news", vals)
		if !raw.Received.Time().IsZero() {
			out.Meta.Collected = &raw.Received
		}
		if err != nil {
			kind := failureKind(err)
			fail("news", kind, err)
			if kind != model.ErrNotCovered {
				stop = err
			}
			continue
		}
		if raw.limited() {
			stop = model.ErrRateLimited
			fail("rate", model.ErrRateLimited, nil)
		}
		var rows []json.RawMessage
		if json.Unmarshal(raw.Data, &rows) != nil || len(rows) > q.Limit {
			fail("rows", model.ErrProtocol, nil)
			stop = model.ErrProtocol
			continue
		}
		if len(rows) == 0 {
			fail("news", model.ErrNotCovered, nil)
			continue
		}
		if len(rows) == q.Limit {
			fail("limit", model.ErrNotCovered, guanchao.ErrTruncated)
		} else if q.Dates != nil {
			fail("history", model.ErrNotCovered, nil)
		}
		base := NewsItem{AccountDelivery: raw.AccountDelivery, Requested: id, ReportsOnly: q.ReportsOnly}
		newsRows(out, base, rows, fail)
	}
	out.Completeness = model.Complete
	if len(out.Failures) > 0 {
		out.Completeness = model.Partial
		if len(out.Records) == 0 {
			out.Completeness = model.Failed
		}
	}
	return page, nil
}

type newsRow struct {
	ID, Src, Time, Title, TypeStr string
	Code, Symbol, URL             string
}

func newsRows(out *model.Result[NewsItem], base NewsItem, rows []json.RawMessage, fail func(string, model.ErrorKind, error)) {
	symbol := stockCode(base.Requested)
	order := make([]string, 0, len(rows))
	seen := map[string]newsRow{}
	for i, b := range rows {
		var row newsRow
		name := fmt.Sprintf("row.%d", i+1)
		if json.Unmarshal(b, &row) != nil || strings.TrimSpace(row.ID) == "" || strings.TrimSpace(row.Title) == "" ||
			row.Code != "" && row.Code != symbol || row.Symbol != "" && row.Symbol != symbol {
			fail(name, model.ErrProtocol, nil)
			continue
		}
		if t, err := time.Parse(time.DateTime, row.Time); err != nil || t.Format(time.DateTime) != row.Time {
			fail(name, model.ErrData, model.ErrInvalidTime)
			continue
		}
		if old, exists := seen[row.ID]; exists {
			if old != row {
				fail(name, model.ErrData, guanchao.ErrKeyConflict)
				seen[row.ID] = newsRow{}
			}
			continue
		}
		order = append(order, row.ID)
		seen[row.ID] = row
	}
	for _, id := range order {
		row := seen[id]
		if row.ID == "" {
			continue
		}
		day := model.Date(row.Time[:len(time.DateOnly)])
		if dates := out.Meta.Coverage.Dates; dates != nil && !dates.Contains(day) {
			continue
		}
		v := base
		v.ID, v.RawTime, v.Publisher, v.Title, v.Category = id, row.Time, row.Src, row.Title, row.TypeStr
		v.Echoed = row.Symbol != "" || row.Code != ""
		v.HasLink = strings.TrimSpace(row.URL) != ""
		meta := out.Meta
		meta.Coverage.Dates = &model.DateRange{Start: day, End: day}
		out.Records = append(out.Records, model.Record[NewsItem]{Value: v, Meta: &meta})
	}
}

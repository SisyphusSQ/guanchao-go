package ashareapi

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// LargeTrades 仅供本人已获机构版大单明细权限的账户。分页产品按返回条数另计费。
const LargeTrades Product = "cn_stock_large_trades"

var thresholds = []int64{300000, 500000, 1000000, 3000000, 10000000}

// LargeTradeQuery 仅查询一只沪深人民币股票。MinimumCNY 为最低金额（人民币元）。
// Limit 为每页 1–200 条，MaxPages 为用户已核实额度的正页数（含首页）。
type LargeTradeQuery struct {
	ID              model.InstrumentID
	Currency        model.Currency
	MinimumCNY      int64
	Limit, MaxPages int
}

func (q LargeTradeQuery) describe() (guanchao.Scope, error) {
	if q.ID.Validate() != nil || q.Currency != model.CurrencyCNY || !slices.Contains(thresholds, q.MinimumCNY) || q.Limit < 1 || q.Limit > 200 || q.MaxPages < 1 || q.MaxPages > math.MaxInt/q.Limit {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if !ashare.InSHSZRange(q.ID) {
		return guanchao.Scope{}, model.ErrUnsupported
	}
	return largeScope(q.ID.Venue), nil
}

func largeScope(v model.Venue) guanchao.Scope {
	return guanchao.Scope{Market: model.MarketCN, Venue: v, Asset: model.AssetStock, Granularity: "trade"}
}

// LargeTradeCounts 是本页响应的计数，不代表稳定的跨页总量。
// Returned 为去重后条数。SummaryScope 仅标记来源合计的覆盖口径。
type LargeTradeCounts struct {
	MoneyThreshold string `json:"money_threshold"`
	Total          *int   `json:"total"`
	Returned       *int   `json:"returned"`
	Deduped        *int   `json:"deduped"`
	Truncated      *bool  `json:"truncated"`
	SummaryScope   string `json:"summary_scope"`
}

// LargeTrade 价为来源成交均价，数量为手，金额为元。DirectionLabel 保留主动或被动四向定义。
// Symbol 来自单票请求。Offset 只标记首条偏移，不能作为来源序号或去重依据。
type LargeTrade struct {
	stock.TradeDetail
	AccountDelivery
	Zone, Symbol, DirectionLabel string
	MinimumCNY                   int64
	Offset                       int
	Counts                       LargeTradeCounts
}

var largeTrades = guanchao.NewEndpoint[LargeTradeQuery, LargeTrade]("stock.large_trades", LargeTradeQuery.describe)

// LargeTradeEndpoint 只获取当日达到金额阈值的大单。无稳定快照，不能以末页证明全天覆盖。
func LargeTradeEndpoint() *guanchao.Endpoint[LargeTradeQuery, LargeTrade] {
	ep := *largeTrades
	return &ep
}

func (a *account) registerLargeTrades(c *guanchao.Client) error {
	scopes := []guanchao.Scope{largeScope(model.VenueXSHG), largeScope(model.VenueXSHE)}
	return guanchao.RegisterFor(c, LargeTradeEndpoint(), Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, a.largeTrades), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

func (a *account) largeTrades(ctx context.Context, q LargeTradeQuery, cursor string) (guanchao.Page[LargeTrade], error) {
	var page guanchao.Page[LargeTrade]
	n, err := guanchao.PageNumber(cursor)
	if err != nil || n > q.MaxPages {
		return page, guanchao.ErrCursor
	}
	offset := (n - 1) * q.Limit
	params := url.Values{"code": {stockCode(q.ID)}, "money": {strconv.Itoa(slices.Index(thresholds, q.MinimumCNY))}, "limit": {strconv.Itoa(q.Limit)}, "offset": {strconv.Itoa(offset)}}
	raw, err := a.read(ctx, "bigorder-flow", params)
	if err != nil {
		return page, err
	}
	out := &page.Result
	out.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Collected: &raw.Received, Precision: model.PrecisionSecond, Coverage: model.Coverage{Market: q.ID.Market}}
	fail := func(label string, kind model.ErrorKind, cause error) {
		out.Failures = append(out.Failures, model.Failure{Instrument: &q.ID, Object: label, Coverage: out.Meta.Coverage, Err: model.NewError(kind, cause)})
	}
	if raw.limited() {
		fail("rate", model.ErrRateLimited, nil)
	}
	if raw.Degraded || raw.ServiceStale {
		fail("cache", model.ErrNotCovered, nil)
	}
	var rows []json.RawMessage
	if json.Unmarshal(raw.Data, &rows) != nil || len(rows) > q.Limit {
		fail("page", model.ErrProtocol, nil)
		rows = nil
	}
	var counts LargeTradeCounts
	if len(raw.Meta) > 0 && json.Unmarshal(raw.Meta, &counts) != nil {
		fail("meta", model.ErrProtocol, nil)
		counts = LargeTradeCounts{}
	}
	end := offset + len(rows)
	if counts.MoneyThreshold != "" && counts.MoneyThreshold != fmt.Sprintf("%d万", q.MinimumCNY/10000) ||
		counts.Returned != nil && *counts.Returned != len(rows) || counts.Total != nil && *counts.Total < end ||
		counts.Deduped != nil && *counts.Deduped < 0 {
		fail("meta", model.ErrProtocol, nil)
	}
	if counts.Deduped != nil && *counts.Deduped > 0 {
		// 来源去重后不能把返回行数当作原始偏移。
		fail("deduped", model.ErrNotCovered, nil)
	}
	day, err := model.DateAt(raw.Received.Time(), minuteZone)
	if err != nil {
		return page, err
	}
	for i, item := range rows {
		if err := ctx.Err(); err != nil {
			return guanchao.Page[LargeTrade]{}, err
		}
		label := fmt.Sprintf("trade.%d", offset+i+1)
		v := q.largeTrade(item, raw.AccountDelivery, offset, func(field string, kind model.ErrorKind, cause error) {
			fail(label+"."+field, kind, cause)
		})
		if v.Day == "" {
			continue
		}
		if v.Day != day {
			fail(label+".day", model.ErrNotCovered, model.ErrTimeUncertain)
		}
		v.Counts = counts
		out.Records = append(out.Records, model.Record[LargeTrade]{Value: v})
	}
	more := counts.Truncated != nil && *counts.Truncated || counts.Total != nil && *counts.Total > end
	if len(rows) == 0 && len(out.Failures) == 0 && !more {
		out.Completeness = model.NotCovered
		return page, nil
	}
	// 只有整页无缺口且仍有明确预算才继续。短页也无法证明翻页期间上游静止。
	exhausted := counts.Total != nil && *counts.Total == end || counts.Truncated != nil && !*counts.Truncated
	if len(rows) == q.Limit && n < q.MaxPages && len(out.Failures) == 0 && !exhausted {
		out.Completeness = model.Complete
		page.Info = guanchao.PageInfo{Number: n, More: true}
		return page, nil
	}
	if more || len(rows) == q.Limit && !exhausted {
		fail("pages", model.ErrNotCovered, guanchao.ErrTruncated)
	} else if len(rows) > 0 {
		fail("coverage", model.ErrNotCovered, nil)
	}
	out.Completeness = model.Partial
	if len(out.Records) == 0 {
		out.Completeness = model.Failed
	}
	return page, nil
}

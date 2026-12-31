package ashareapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// StockNotices 是付费单券公告列表，不授予正文、链接或附件读取权。
const StockNotices Product = "stock_notices"

// StockNoticeQuery 查询一只已核实的沪深证券。Type 可空或为 0 到 7 的单字符分类，
// 不接受信披码。Limit 为每页 1 到 100 行，MaxPages 为本次正整数请求预算。
// Offset 默认从零开始，非零位置用于复核已知页，不能证明该页之前的覆盖。
// Dates 仅在读回的 time 原文日期上过滤，不代表上游覆盖整个区间。
type StockNoticeQuery struct {
	Stock                   model.InstrumentID
	Type                    string
	Offset, Limit, MaxPages int
	Dates                   *model.DateRange
}

// NoticeItem 保留原始编号、证券、类别、信披码、时间及分页位置。
// RawTime 和 RawUpdateTime 未注明时区，不能假定分别为精确首发和修订时刻。
// HasLink 只说明原报带有链接，不能推断正文可读。Row 为页内行号，从 1 开始。
type NoticeItem struct {
	AccountDelivery
	Stock                             model.InstrumentID
	ID, Symbol, Title, Type, NewsType string
	RawTime, RawUpdateTime            string
	HasLink                           bool
	Offset, Row                       int
	Total                             *int `json:",omitempty"`
}

func validNoticeType(s string) bool { return len(s) == 1 && s[0] >= '0' && s[0] <= '7' }

var stockNoticeEndpoint = guanchao.NewEndpoint[StockNoticeQuery, NoticeItem]("disclosure.reported_stock", func(q StockNoticeQuery) (guanchao.Scope, error) {
	if !ashare.InSHSZRange(q.Stock) {
		return guanchao.Scope{}, model.ErrUnsupported
	}
	if q.Type != "" && !validNoticeType(q.Type) || q.Limit < 1 || q.Limit > 100 || q.Offset < 0 || q.Offset > math.MaxInt-q.Limit || q.MaxPages < 1 || q.Dates != nil && q.Dates.Validate() != nil {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	s := newsScope
	s.Dates = q.Dates
	return s, nil
})

// StockNoticeEndpoint 只查单券列表，逐页保留采集时刻。原始偏移量不是可复用的续点。
func StockNoticeEndpoint() *guanchao.Endpoint[StockNoticeQuery, NoticeItem] {
	ep := *stockNoticeEndpoint
	return &ep
}

func (a *account) registerNotices(c *guanchao.Client) error {
	return guanchao.RegisterFor(c, StockNoticeEndpoint(), Source, model.MethodOnline, []guanchao.Scope{newsScope},
		builtin.Bind(Source, model.MethodOnline, a.notices), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

type noticeRow struct {
	ID, Symbol, Type, Title, NewsType, Time string
	Update                                  string `json:"update_time"`
	URL                                     string
}

func noticeTime(s string) bool {
	t, err := time.Parse(time.DateTime, s)
	return err == nil && t.Format(time.DateTime) == s
}

func (r noticeRow) matches(symbol, kind string) bool {
	return r.Symbol == symbol && strings.TrimSpace(r.ID) != "" && strings.TrimSpace(r.Title) != "" &&
		validNoticeType(r.Type) && (kind == "" || r.Type == kind) && noticeTime(r.Time) && (r.Update == "" || noticeTime(r.Update))
}

func (a *account) notices(ctx context.Context, q StockNoticeQuery, cursor string) (guanchao.Page[NoticeItem], error) {
	var page guanchao.Page[NoticeItem]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	out := &page.Result
	cov := model.Coverage{Market: model.MarketCN, Dates: q.Dates}
	out.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Coverage: cov, Origin: model.OriginRaw, Precision: model.PrecisionUnknown}
	fail := func(object string, kind model.ErrorKind, cause error) {
		out.Failures = append(out.Failures, model.Failure{Instrument: &q.Stock, Object: object, Coverage: cov, Err: model.NewError(kind, cause)})
	}
	symbol := stockCode(q.Stock)
	params := url.Values{"code": {symbol}, "limit": {strconv.Itoa(q.Limit)}}
	if q.Type != "" {
		params.Set("type", q.Type)
	}
	total, offset := -1, q.Offset
	seen := make(map[string]noticeRow)
	conflicts := make(map[string]bool)
	for n := 0; ; n++ {
		object := fmt.Sprintf("offset.%d", offset)
		if n == q.MaxPages {
			fail(object, model.ErrNotCovered, errors.Join(guanchao.ErrPageLimit, guanchao.ErrTruncated))
			break
		}
		params.Set("offset", strconv.Itoa(offset))
		raw, err := a.read(ctx, "notice", params)
		if !raw.Received.Time().IsZero() {
			out.Meta.Collected = &raw.Received
		}
		if err != nil {
			if offset > 0 {
				err = errors.Join(err, guanchao.ErrTruncated)
			}
			fail(object, failureKind(err), err)
			break
		}
		if raw.limited() {
			fail("rate", model.ErrRateLimited, nil)
		}
		var data struct {
			Data   []json.RawMessage
			Total  *int
			Offset *int
		}
		if json.Unmarshal(raw.Data, &data) != nil || data.Data == nil || len(data.Data) > q.Limit || data.Offset != nil && *data.Offset != offset ||
			data.Total != nil && (*data.Total < 0 || *data.Total < offset || len(data.Data) > *data.Total-offset) {
			fail(object, model.ErrProtocol, guanchao.ErrTruncated)
			break
		}
		if total >= 0 && (data.Total == nil || *data.Total != total) {
			fail(object, model.ErrProtocol, errors.Join(guanchao.ErrSnapshotChanged, guanchao.ErrTruncated))
			break
		}
		if data.Total != nil {
			total = *data.Total
		}
		if len(data.Data) == 0 {
			var cause error
			if total > offset {
				cause = guanchao.ErrTruncated
			}
			fail(object, model.ErrNotCovered, cause)
			break
		}
		stop := raw.limited()
		for i, b := range data.Data {
			var r noticeRow
			name := fmt.Sprintf("row.%d", offset+i+1)
			if json.Unmarshal(b, &r) != nil || !r.matches(symbol, q.Type) {
				fail(name, model.ErrProtocol, nil)
				stop = true
				continue
			}
			if old, exists := seen[r.ID]; exists {
				if old != r {
					conflicts[r.ID] = true
					fail(name, model.ErrData, errors.Join(guanchao.ErrKeyConflict, guanchao.ErrTruncated))
				} else {
					fail(name, model.ErrProtocol, errors.Join(guanchao.ErrRepeatedPage, guanchao.ErrTruncated))
				}
				stop = true
				continue
			}
			seen[r.ID] = r
			if q.Dates != nil && !q.Dates.Contains(model.Date(r.Time[:len(time.DateOnly)])) {
				continue
			}
			v := NoticeItem{AccountDelivery: raw.AccountDelivery, Stock: q.Stock, ID: r.ID, Symbol: r.Symbol, Type: r.Type, Title: r.Title,
				NewsType: r.NewsType, RawTime: r.Time, RawUpdateTime: r.Update, HasLink: r.URL != "", Offset: offset, Row: i + 1, Total: data.Total}
			meta := out.Meta
			out.Records = append(out.Records, model.Record[NoticeItem]{Value: v, Meta: &meta})
		}
		offset += len(data.Data)
		if offset == total {
			break
		}
		// 缺少可核的总数时不猜下页，避免重复消耗调用方额度。
		if stop || total < 0 || len(data.Data) < q.Limit {
			fail(fmt.Sprintf("offset.%d", offset), model.ErrNotCovered, guanchao.ErrTruncated)
			break
		}
	}
	if len(conflicts) > 0 {
		rows := out.Records[:0]
		for _, r := range out.Records {
			if !conflicts[r.Value.ID] {
				rows = append(rows, r)
			}
		}
		clear(out.Records[len(rows):])
		out.Records = rows
	}
	if q.Offset > 0 {
		fail("prefix", model.ErrNotCovered, guanchao.ErrTruncated)
	}
	if q.Dates != nil && len(out.Failures) == 0 {
		fail("history", model.ErrNotCovered, nil)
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

// Package ricequant 读取本人已确认权益的 RQData 原报。不会登录、购买或刷新凭据。
package ricequant

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/rqwire"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Source 是固定来源标识。
const Source = "ricequant"

// Product 为已获权的单个查询方法。
type Product string

// StatusChanges 是暂停上市、整理期、终止上市及摘牌等状态变更原因。
const StatusChanges Product = rqwire.Status

// Config 仅接受本人已核实的产品、个人服务器权限、账户请求窗口和单次字节上限。
// 仅预检时 Token 留空，实际查询须传已有令牌和真实截止时间。禁止记录或转发请求。
// Transport 应为可信单跳传输，不自动重试或重定向。
type Config struct {
	Product          Product
	Token            gc.AccessToken `json:"-"`
	Windows          []gc.HTTPWindow
	MaxResponseBytes int64
	Transport        http.RoundTripper       `json:"-"`
	Diagnose         func(gc.HTTPDiagnostic) `json:"-"`
}

// String 隐藏配置中的凭据。
func (Config) String() string { return "ricequant.Config" }

// GoString 隐藏调试打印中的凭据。
func (c Config) GoString() string { return c.String() }

// NewClient 仅注册指定的产品。入口限单并发，单次请求，无自动翻页或重试。
// 跨进程及账户剩余流量须由本人预留，响应上限只限制本地读取。
func NewClient(cfg Config, opts ...gc.Option) (*gc.Client, error) {
	if cfg.Transport == nil || len(cfg.Windows) == 0 || cfg.MaxResponseBytes < 1 || cfg.MaxResponseBytes > 8<<20 {
		return nil, model.ErrInvalidRequest
	}
	gate := rqwire.New(string(cfg.Product), cfg.Token, cfg.Transport)
	h := gc.HTTPConfig{Source: Source, Origin: rqwire.Origin, Transport: gate, Credentials: gate.Credentials, Diagnose: cfg.Diagnose, MaxResponseBytes: cfg.MaxResponseBytes, Policy: gc.HTTPPolicy{MaxConcurrent: 1, MaxAttempts: 1}}
	c := gc.NewClient(append([]gc.Option{gc.WithHTTP(h), gc.WithHTTPQuota(Source, cfg.Windows...)}, opts...)...)
	var err error
	switch cfg.Product {
	case StatusChanges:
		err = register(c, StatusEndpoint(), fetchStatus)
	case CNYFixings:
		err = gc.RegisterFor(c, FixingEndpoint(), Source, model.MethodOnline, []gc.Scope{{Market: model.MarketCN, Granularity: "day"}}, builtin.Bind(Source, model.MethodOnline, fetchFixings), gc.Local|gc.Server|gc.Scheduled)
	case WarningChanges:
		err = register(c, WarningEndpoint(), fetchWarning)
	default:
		return nil, model.ErrUnsupported
	}
	if err != nil {
		return nil, err
	}
	return c, nil
}

func venueScope(v model.Venue) gc.Scope {
	return gc.Scope{Market: model.MarketCN, Asset: model.AssetStock, Venue: v, Granularity: "event"}
}

func stockScope(id model.InstrumentID) (gc.Scope, error) {
	if id.Validate() != nil {
		return gc.Scope{}, model.ErrInvalidRequest
	}
	if !ashare.InSHSZRange(id) {
		return gc.Scope{}, model.ErrUnsupported
	}
	return venueScope(id.Venue), nil
}

func register[Q, T any](c *gc.Client, ep *gc.Endpoint[Q, T], fetch func(context.Context, Q, string) (gc.Page[T], error)) error {
	return gc.RegisterFor(c, ep, Source, model.MethodOnline, []gc.Scope{venueScope("XSHG"), venueScope("XSHE")}, builtin.Bind(Source, model.MethodOnline, fetch), gc.Local|gc.Server|gc.Scheduled)
}

// ErrHistory 表示单次 CSV 不能证明完整历史、公告修订和日内可见性。
var ErrHistory = errors.New("ricequant: incomplete history evidence")

type csvTable struct {
	rd   *csv.Reader
	cols map[string]int
	at   model.Instant
}

func readCSV(ctx context.Context, req rqwire.Request, fields ...string) (csvTable, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return csvTable{}, model.ErrInvalidRequest
	}
	r, err := gc.DoHTTP(ctx, gc.HTTPRequest{URL: rqwire.Origin + "/api", Method: http.MethodPost, ContentType: "application/json", RequireAuth: true, Body: body})
	if err != nil {
		return csvTable{}, err
	}
	at, err := model.ParseInstant(time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return csvTable{}, err
	}
	media, params, err := mime.ParseMediaType(r.ContentType)
	if r.StatusCode != http.StatusOK || err != nil || media != "text/csv" && media != "text/plain" ||
		params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8") {
		return csvTable{}, model.ErrProtocol
	}
	if !utf8.Valid(r.Body) {
		return csvTable{}, model.ErrParse
	}
	rd := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(r.Body, []byte("\ufeff"))))
	names, err := rd.Read()
	if err != nil {
		return csvTable{}, model.ErrProtocol
	}
	cols := make(map[string]int)
	for i, name := range names {
		if _, ok := cols[name]; ok {
			return csvTable{}, model.ErrProtocol
		}
		cols[name] = i
	}
	for _, name := range fields {
		if _, ok := cols[name]; !ok {
			return csvTable{}, model.ErrProtocol
		}
	}
	return csvTable{rd: rd, cols: cols, at: at}, nil
}

func readEvents[T any](ctx context.Context, cursor string, id model.InstrumentID, dates *model.DateRange, req rqwire.Request, fields []string, decode func(model.Date, func(string) string) (T, bool, error)) (gc.Page[T], error) {
	var page gc.Page[T]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, gc.ErrCursor)
	}
	symbol := id.Code + "." + string(id.Venue)
	req.IDs = []string{symbol}
	req.Market = "cn"
	table, err := readCSV(ctx, req, append([]string{"order_book_id", "change_date"}, fields...)...)
	if err != nil {
		return page, err
	}
	rd, cols, at := table.rd, table.cols, table.at
	out := &page.Result
	out.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate, Collected: &at, Coverage: model.Coverage{Market: id.Market, Dates: dates}}
	fail := func(obj string, cov model.Coverage, kind model.ErrorKind, cause error) {
		out.Failures = append(out.Failures, model.Failure{Object: obj, Instrument: &id, Coverage: cov, Err: model.NewError(kind, cause)})
	}
	for i := 1; ; i++ {
		if err := ctx.Err(); err != nil {
			return gc.Page[T]{}, err
		}
		row, err := rd.Read()
		if err == io.EOF {
			break
		}
		obj := fmt.Sprintf("row.%d", i)
		if err != nil {
			if errors.Is(err, csv.ErrFieldCount) {
				fail(obj, out.Meta.Coverage, model.ErrProtocol, nil)
				continue
			}
			fail(obj, out.Meta.Coverage, model.ErrParse, gc.ErrTruncated)
			break
		}
		get := func(k string) string { return row[cols[k]] }
		if get("order_book_id") != symbol {
			fail(obj, out.Meta.Coverage, model.ErrData, model.ErrInvalidInstrumentID)
			continue
		}
		day, err := model.ParseDate(get("change_date"))
		if err != nil || dates != nil && !dates.Contains(day) {
			fail(obj, out.Meta.Coverage, model.ErrData, model.ErrInvalidTime)
			continue
		}
		meta := out.Meta
		meta.Coverage.Dates = &model.DateRange{Start: day, End: day}
		value, missing, err := decode(day, get)
		if err != nil {
			fail(obj, meta.Coverage, model.ErrData, err)
			continue
		}
		out.Records = append(out.Records, model.Record[T]{Value: value, Meta: &meta})
		if missing {
			fail(obj, meta.Coverage, model.ErrNotCovered, nil)
		}
	}
	switch {
	case len(out.Records) > 0:
		fail("history", out.Meta.Coverage, model.ErrNotCovered, ErrHistory)
		out.Completeness = model.Partial
	case len(out.Failures) > 0:
		out.Completeness = model.Failed
	default:
		out.Completeness = model.NotCovered
	}
	return page, nil
}

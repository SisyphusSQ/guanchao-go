// Package lixinger 按持有人明确指定的产品和限额查询理杏仁开放平台。
package lixinger

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// Source 是开放平台保留来源名。
const Source = "lixinger"
const origin = "https://open.lixinger.com"
const company = origin + "/api/cn/company/"

// Product 为已核实账户、运行环境和用途的产品。
type Product string

// EquityChanges 查询公司股本变动原报。
const EquityChanges Product = "equity-change"

// Config 的 Windows 必须显式填写，覆盖账户可用的请求窗口。
// 无法计量的流量或跨进程额度由持有人在调用前核实。Transport 只可使用
// 信任的单跳传输，不得记录请求正文或自行重定向。
type Config struct {
	Token     guanchao.TokenSource `json:"-"`
	Products  []Product
	Windows   []guanchao.HTTPWindow
	Transport http.RoundTripper             `json:"-"`
	Diagnose  func(guanchao.HTTPDiagnostic) `json:"-"`
}

// String 不展开凭据和传输配置。
func (Config) String() string { return "lixinger.Config" }

// GoString 供调试打印使用。
func (c Config) GoString() string { return c.String() }

func productURL(p Product) string {
	switch p {
	case InterestRates, NationalDebt, MoneySupply, SocialFinancing, RMBLoans:
		return origin + "/api/macro/" + string(p)
	case Allotments, EquityChanges, UnlockOutlooks, ShareholderNumbers, MajorityShareholders, UnrestrictedShareholders, MajorChanges, ExecutiveChanges, SharePledges:
		return company + string(p)
	default:
		return fundURL(p)
	}
}

// NewClient 将单并发预算和令牌绑定到列明的产品。不会为其他路径签发令牌。
func NewClient(cfg Config, opts ...guanchao.Option) (*guanchao.Client, error) {
	if cfg.Transport == nil || len(cfg.Products) == 0 || len(cfg.Windows) == 0 {
		return nil, model.ErrInvalidRequest
	}
	allowed := make(map[string]bool, len(cfg.Products))
	for _, p := range cfg.Products {
		target := productURL(p)
		if target == "" {
			return nil, model.ErrUnsupported
		}
		allowed[target] = true
	}
	h := guanchao.HTTPConfig{Source: Source, Origin: origin, Transport: cfg.Transport, Diagnose: cfg.Diagnose,
		Policy: guanchao.HTTPPolicy{MaxConcurrent: 1}, MaxResponseBytes: 16 << 20}
	auth := guanchao.WithHTTPJSONToken(h, cfg.Token, "token", func(r guanchao.HTTPRequest) bool { return allowed[r.URL] })
	c := guanchao.NewClient(append([]guanchao.Option{auth, guanchao.WithHTTPQuota(Source, cfg.Windows...)}, opts...)...)
	for _, p := range cfg.Products {
		var err error
		switch p {
		case InterestRates, NationalDebt:
			err = registerRates(c, p)
		case MoneySupply, SocialFinancing, RMBLoans:
			err = registerCredit(c, p)
		case ShareholderNumbers:
			err = register(c, ShareholderNumberEndpoint(), "report", fetchNumbers)
		case MajorityShareholders:
			err = register(c, MajorityShareholderEndpoint(), "report", fetchList(MajorityShareholders))
		case UnrestrictedShareholders:
			err = register(c, UnrestrictedShareholderEndpoint(), "report", fetchList(UnrestrictedShareholders))
		case MajorChanges:
			err = register(c, MajorChangeEndpoint(), "event", fetchChanges(MajorChanges))
		case ExecutiveChanges:
			err = register(c, ExecutiveChangeEndpoint(), "event", fetchChanges(ExecutiveChanges))
		case SharePledges:
			err = register(c, SharePledgeEndpoint(), "event", fetchPledges)
		case UnlockOutlooks:
			err = register(c, UnlockOutlookEndpoint(), "snapshot", fetchOutlook)
		case Allotments:
			err = register(c, AllotmentEndpoint(), "event", fetchAllotments)
		case EquityChanges:
			err = register(c, EquityChangeEndpoint(), "event", fetchEquity)
		default:
			err = registerFund(c, p)
		}
		if err != nil {
			return nil, err
		}
	}
	return c, nil
}

func register[Q, T any](c *guanchao.Client, ep *guanchao.Endpoint[Q, T], grain string, fetch func(context.Context, Q, string) (guanchao.Page[T], error)) error {
	var scopes []guanchao.Scope
	for _, v := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		scopes = append(scopes, guanchao.Scope{Market: model.MarketCN, Venue: v, Asset: model.AssetStock, Granularity: grain})
	}
	return guanchao.RegisterFor(c, ep, Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, fetch), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

// Query 明确一只已核对来源 stockCode 及其有效期的 A 股，按北京时间闭区间查询。
// Limit 为本次最多接收的行数，达到上限时保留截断提示。
type Query struct {
	ID    model.InstrumentID
	Dates model.DateRange
	Limit int
}

func eligible(id model.InstrumentID) bool {
	return ashare.InSHSZRange(id) || id.Market == model.MarketCN && id.Venue == model.VenueBJSE && id.Asset == model.AssetStock && len(id.Code) == 6 && strings.HasPrefix(id.Code, "920") && strings.Trim(id.Code, "0123456789") == ""
}

func (q Query) describe() (guanchao.Scope, error) {
	id := q.ID
	if id.Validate() != nil || q.Dates.Validate() != nil || q.Limit <= 0 {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if !eligible(id) || id.Venue == model.VenueBJSE && q.Dates.Start < "2025-10-09" {
		return guanchao.Scope{}, model.ErrUnsupported
	}
	if overTenYears(q.Dates) {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return guanchao.Scope{Market: id.Market, Venue: id.Venue, Asset: id.Asset, Dates: &q.Dates, Granularity: "event"}, nil
}

func overTenYears(d model.DateRange) bool {
	start, _ := time.Parse(time.DateOnly, string(d.Start))
	end, _ := time.Parse(time.DateOnly, string(d.End))
	return end.After(start.AddDate(10, 0, 0))
}

type reply struct {
	Code     int
	Data     []json.RawMessage
	Total    json.RawMessage
	received model.Instant
}

// post 经产品白名单向固定端点发送一次请求。未知业务错误保留协议错误，不记录原文。
func post(ctx context.Context, p Product, args map[string]any) (reply, error) {
	var out reply
	target := productURL(p)
	if target == "" {
		return out, model.ErrUnsupported
	}
	b, err := json.Marshal(args)
	if err != nil {
		return out, model.ErrInvalidRequest
	}
	resp, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodPost, URL: target, ContentType: "application/json", Body: b, RequireAuth: true})
	if err != nil {
		return out, err
	}
	out.received, err = model.ParseInstant(time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return out, err
	}
	if resp.StatusCode != http.StatusOK || strictjson.DecodeExtensible(resp.Body, &out) != nil || out.Code != 1 || out.Data == nil {
		return out, model.ErrProtocol
	}
	return out, nil
}

func rows[T any](ctx context.Context, p Product, q Query, cursor string, parse func(json.RawMessage) (T, error)) (guanchao.Page[T], error) {
	return historyRows(ctx, p, q.ID.Code, q.Dates, q.Limit, cursor, parse)
}

func historyRows[T any](ctx context.Context, p Product, code string, dates model.DateRange, limit int, cursor string, parse func(json.RawMessage) (T, error)) (guanchao.Page[T], error) {
	var page guanchao.Page[T]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	args := map[string]any{"stockCode": code, "startDate": dates.Start, "endDate": dates.End, "limit": limit}
	cov := model.Coverage{Market: model.MarketCN, Dates: &dates}
	precision := model.PrecisionDate
	if p == UnlockOutlooks {
		args = map[string]any{"stockCodes": []string{code}}
		cov.Dates = nil
		precision = model.PrecisionUnknown
	}
	reply, err := post(ctx, p, args)
	if err != nil {
		return page, err
	}
	at := reply.received
	out := &page.Result
	if p == UnlockOutlooks && len(reply.Data) > 1 {
		return page, model.ErrProtocol
	}
	out.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: precision, Collected: &at, Coverage: cov}
	if len(reply.Data) == 0 {
		out.Completeness = model.NotCovered
		return page, nil
	}
	for i, r := range reply.Data {
		if limit > 0 && i >= limit {
			break
		}
		if err := ctx.Err(); err != nil {
			return guanchao.Page[T]{}, err
		}
		v, err := parse(r)
		if err != nil {
			kind := model.ErrProtocol
			var cause error
			if errors.Is(err, model.ErrInvalidTime) {
				kind, cause = model.ErrData, model.ErrInvalidTime
			} else if errors.Is(err, model.ErrData) {
				kind = model.ErrData
			}
			out.Failures = append(out.Failures, model.Failure{Object: "row." + strconv.Itoa(i+1), Coverage: cov, Err: model.NewError(kind, cause)})
			continue
		}
		out.Records = append(out.Records, model.Record[T]{Value: v})
	}
	if limit > 0 && len(reply.Data) >= limit {
		out.Failures = append(out.Failures, model.Failure{Coverage: cov, Err: model.NewError(model.ErrNotCovered, guanchao.ErrTruncated)})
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

const zone = "Asia/Shanghai"

func date(s string) (model.Date, error) {
	if s == "" {
		return "", nil
	}
	if d, err := model.ParseDate(s); err == nil {
		return d, nil
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return "", model.ErrData
	}
	return model.DateAt(t, zone)
}

func decimal(raw json.RawMessage) (*model.Decimal, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	if raw[0] != '-' && (raw[0] < '0' || raw[0] > '9') {
		return nil, model.ErrProtocol
	}
	d, err := (table.Cell{Raw: string(raw)}).Decimal()
	if err != nil {
		return nil, model.ErrData
	}
	return &d, nil
}

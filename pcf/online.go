package pcf

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	sseOrigin  = "https://query.sse.com.cn"
	szseOrigin = "https://reportdocs.static.szse.cn"
)

// ExchangeQuery 指定已独立核实的场内 ETF 和清单业务日。
// 沪市只提供当前文件，Day 用于校验。深市同时按 Day 定位文件。
type ExchangeQuery struct {
	ETF model.InstrumentID
	Day model.Date
}

var exchangeEndpoint = guanchao.NewEndpoint[ExchangeQuery, Basket]("etf.basket", func(q ExchangeQuery) (guanchao.Scope, error) {
	id := q.ETF
	if q.Day.Validate() != nil || id.Market != model.MarketCN || id.Asset != model.AssetETF ||
		len(id.Code) != 6 || strings.Trim(id.Code, "0123456789") != "" {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if !(id.Venue == model.VenueXSHG && strings.HasPrefix(id.Code, "5") ||
		id.Venue == model.VenueXSHE && strings.HasPrefix(id.Code, "15")) {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return dayScope(id.Venue, q.Day), nil
})

// ExchangeEndpoint 返回单份交易所公告端点，与离线 Endpoint 的文件输入隔离。
// 须使用 NewExchangeClient、model.MethodOnline 和 admission.PersonalResearch。
func ExchangeEndpoint() *guanchao.Endpoint[ExchangeQuery, Basket] {
	ep := *exchangeEndpoint
	return &ep
}

// NewExchangeClient 仅注册 SSESource 或 SZSESource 之一，构造时不联网。
// 限本人有权用于非商业研究的单份公开 XML。每次查询由本人发起，禁止批量采集和转发。
// 使用固定 HTTPS 站点，禁用代理、重定向和重试。可用 guanchao.WithCatalog 收紧准入。
func NewExchangeClient(source string, options ...guanchao.Option) (*guanchao.Client, error) {
	return newExchangeClient(source, &http.Transport{DisableKeepAlives: true}, options...)
}

func newExchangeClient(source string, transport http.RoundTripper, options ...guanchao.Option) (*guanchao.Client, error) {
	venue := exchangeVenue(source)
	if venue == "" {
		return nil, model.ErrUnsupported
	}
	origin := sseOrigin
	if venue == model.VenueXSHE {
		origin = szseOrigin
	}
	c := bulletinClient(source, origin, transport, options)
	p := builtin.Bind(source, model.MethodOnline, provider(source).fetchOnline)
	if err := guanchao.Register(c, exchangeEndpoint, source, model.MethodOnline, []guanchao.Scope{scope(venue)}, p); err != nil {
		return nil, err
	}
	return c, nil
}

func bulletinClient(source, origin string, transport http.RoundTripper, options []guanchao.Option) *guanchao.Client {
	h := guanchao.HTTPConfig{Source: source, Origin: origin, Transport: transport, MaxResponseBytes: maxBytes,
		Policy: guanchao.HTTPPolicy{MaxConcurrent: 1, MinInterval: time.Second}}
	return guanchao.NewClient(append([]guanchao.Option{guanchao.WithHTTP(h)}, options...)...)
}

func (p provider) fetchOnline(ctx context.Context, q ExchangeQuery, cursor string) (guanchao.Page[Basket], error) {
	var empty guanchao.Page[Basket]
	if cursor != "" {
		return empty, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	// 代码及日期已在端点校验。只请求所选场所的单个文件，不查询公告索引。
	doc := Query{ETF: q.ETF, Day: q.Day, Format: SSEXML}
	target := sseOrigin + "/etfDownload/downloadETF2Bulletin.do?fundCode=" + q.ETF.Code
	if p == SZSESource {
		doc.Format, doc.SZRoot = SZSE10, "PCFFile"
		target = szseOrigin + "/files/text/ETFDown/pcf_" + q.ETF.Code + "_" + strings.ReplaceAll(string(q.Day), "-", "") + ".xml"
	}
	return p.download(ctx, doc, target)
}

func (p provider) download(ctx context.Context, doc Query, target string) (guanchao.Page[Basket], error) {
	var empty guanchao.Page[Basket]
	resp, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodGet, URL: target})
	if err != nil {
		var detail *guanchao.HTTPError
		// 只有正常读完的 404 才表示本次缺档。保留取消、超时、短读和超限原因。
		if resp.StatusCode == http.StatusNotFound && errors.As(err, &detail) &&
			detail.Kind == model.ErrProtocol && !errors.Is(err, guanchao.ErrHTTPResponseTooLarge) {
			return empty, model.NewError(model.ErrNotCovered, detail)
		}
		return empty, err
	}
	// 交易所 XML、管理人文本和二进制附件分别核验，拒绝部分响应和网页。
	media, _, err := mime.ParseMediaType(resp.ContentType)
	accepted := media == "text/xml" || media == "application/xml"
	if doc.Format == EFunds100 {
		accepted = media == "text/plain"
	}
	if resp.StatusCode != http.StatusOK || err != nil || !accepted && media != "application/octet-stream" {
		return empty, model.ErrProtocol
	}
	at, err := model.ParseInstant(time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return empty, err
	}
	b, err := parse(ctx, doc, resp.Body)
	if err != nil {
		return empty, err
	}
	return basketPage(b, string(p), model.MethodOnline, &at), nil
}

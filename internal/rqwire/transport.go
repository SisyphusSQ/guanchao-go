// Package rqwire 只接受 RQData 明示的单券或单货币对查询，不开放通用自定义认证头。
package rqwire

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	// Origin 仅供持权的正式 HTTPS 数据调用。
	Origin = "https://rqdata.ricequant.com"
	// Status 为上市状态变动原因。
	Status = "get_status_change_reason"
	// Warnings 为特殊处理、变更和撤销记录。
	Warnings = "get_special_treatment_info"
	// Fixings 为人民币汇率中间价及远期汇率，仅读取 spot。
	Fixings       = "econ.get_cny_reference_rate"
	privateHeader = "X-Rqdata-Token"
)

// Request 限定单券或单货币对、单方法。日期使用上海业务日。
type Request struct {
	Method string   `json:"method"`
	IDs    []string `json:"order_book_ids,omitempty"`
	Market string   `json:"market,omitempty"`
	Start  string   `json:"start_date,omitempty"`
	End    string   `json:"end_date,omitempty"`
	Fields string   `json:"fields,omitempty"`
	Tenor  string   `json:"tenor,omitempty"`
}

// FixingQuantity 返回即期中间价的原始基数。零表示来源没有这个方向或单位。
func FixingQuantity(field string) int64 {
	switch field {
	case "100JPY/CNY":
		return 100
	case "AUD/CNY", "CAD/CNY", "CHF/CNY", "EUR/CNY", "GBP/CNY", "HKD/CNY", "NZD/CNY", "SGD/CNY", "USD/CNY",
		"CNY/AED", "CNY/DKK", "CNY/HUF", "CNY/KRW", "CNY/MOP", "CNY/MXN", "CNY/MYR", "CNY/NOK", "CNY/PLN",
		"CNY/RUB", "CNY/SAR", "CNY/SEK", "CNY/THB", "CNY/TRY", "CNY/ZAR":
		return 1
	}
	return 0
}

func (r Request) valid() bool {
	if r.Method == Fixings {
		return r.Market == "" && len(r.IDs) == 0 && r.Tenor == "spot" && FixingQuantity(r.Fields) > 0 &&
			(model.DateRange{Start: model.Date(r.Start), End: model.Date(r.End)}).Validate() == nil
	}
	if r.Fields != "" || r.Tenor != "" {
		return false
	}
	if r.Market != "cn" || len(r.IDs) != 1 {
		return false
	}
	code, venue, _ := strings.Cut(r.IDs[0], ".")
	if !ashare.InSHSZRange(model.InstrumentID{Market: model.MarketCN, Asset: model.AssetStock, Venue: model.Venue(venue), Code: code}) {
		return false
	}
	switch r.Method {
	case Status:
		return (model.DateRange{Start: model.Date(r.Start), End: model.Date(r.End)}).Validate() == nil
	case Warnings:
		return r.Start == "" && r.End == ""
	}
	return false
}

// Transport 把公共凭据回调与唯一获权的单跳数据请求绑定。密钥不进 URL 或正文。
type Transport struct {
	product string
	source  gc.TokenSource
	expires time.Time
	next    http.RoundTripper
}

// New 只保存预持凭据，不触发刷新、认证或请求。
func New(product string, token gc.AccessToken, next http.RoundTripper) *Transport {
	return &Transport{product: product, source: gc.NewTokenSource(token, nil), expires: token.ExpiresAt, next: next}
}

// Credentials 在取令牌前核准方法、路径、目标及最小字段组合。
func (t *Transport) Credentials(ctx context.Context, r gc.HTTPRequest) (http.Header, error) {
	var body Request
	if !r.RequireAuth || r.Method != http.MethodPost || r.URL != Origin+"/api" || r.ContentType != "application/json" || r.Repeatable ||
		strictjson.Decode(r.Body, &body) != nil || body.Method != t.product || !body.valid() {
		return nil, model.ErrUnauthorized
	}
	// 只接受本适配器生成的字段和大小写，拒绝空参数、替代键和额外原文。
	canonical, err := json.Marshal(body)
	if err != nil || !bytes.Equal(canonical, r.Body) {
		return nil, model.ErrUnauthorized
	}
	if t.expires.IsZero() || time.Until(t.expires) > 2*time.Hour {
		return nil, model.ErrUnauthorized
	}
	token, err := t.source.Token(ctx)
	if err != nil {
		return nil, err
	}
	return http.Header{privateHeader: {token}}, nil
}

// RoundTrip 只对固定目标把内部认证头转换为协议要求的 token。既不跟随跳转，
// 也不把其他认证头、原请求指针或内部头传给外部传输。
func (t *Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	values := req.Header.Values(privateHeader)
	if req.URL.String() != Origin+"/api" || req.Host != req.URL.Host || req.Method != http.MethodPost || req.Header.Get("Content-Type") != "application/json" ||
		len(req.Header) != 2 || len(values) != 1 || values[0] == "" {
		if req.Body != nil {
			req.Body.Close()
		}
		return nil, model.ErrUnauthorized
	}
	out := req.Clone(req.Context())
	out.Header.Del(privateHeader)
	out.Header.Set("Token", values[0])
	r, err := t.next.RoundTrip(out)
	if r != nil && (r.StatusCode == http.StatusUnauthorized || r.StatusCode == http.StatusForbidden) {
		t.source.Revoke()
	}
	return r, err
}

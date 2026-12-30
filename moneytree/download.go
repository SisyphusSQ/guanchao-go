package moneytree

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/model"
)

// BusinessError 只保留签发接口的业务码。HTTP 故障另用 *guanchao.HTTPError 提取。
type BusinessError struct{ Code int }

// Error 不转交上游消息或请求标识。
func (e *BusinessError) Error() string { return fmt.Sprintf("moneytree business code %d", e.Code) }

func business(code int) error {
	kind := model.ErrProtocol
	switch code {
	case 40001:
		kind = model.ErrInvalidRequest
	case 40101, 40102, 40301, 40302, 40303:
		kind = model.ErrUnauthorized
	case 42901:
		kind = model.ErrRateLimited
	case 50000:
		kind = model.ErrTransport
	}
	return model.NewError(kind, &BusinessError{Code: code})
}

// LimitError 表示本客户端的滑动窗口尚未释放，未发送本次请求。
// RetryAfter 是本地估算的最短等待时间，无法得知同一出口的其它消耗。
type LimitError struct{ RetryAfter time.Duration }

// Error 仅标记本地预算耗尽。
func (*LimitError) Error() string { return "moneytree local signing limit" }

func (p *provider) budget(now time.Time) error {
	for len(p.issued) > 0 && now.Sub(p.issued[0]) >= 24*time.Hour {
		p.issued = p.issued[1:]
	}
	var wait time.Duration
	for _, limit := range []struct {
		count  int
		window time.Duration
	}{{5, time.Minute}, {50, time.Hour}, {200, 24 * time.Hour}} {
		if n := len(p.issued); n >= limit.count {
			wait = max(wait, limit.window-now.Sub(p.issued[n-limit.count]))
		}
	}
	if wait <= 0 {
		return nil
	}
	kind := model.ErrRateLimited
	if len(p.issued) >= 200 {
		kind = model.ErrQuota
	}
	return model.NewError(kind, &LimitError{RetryAfter: wait})
}

type ticket struct {
	URL       string `json:"url"`
	ExpiresAt int64  `json:"expires_at"`
	ExpiresIn int64  `json:"expires_in"`
}

// 当前短链只携带这两个参数。按原串匹配，不重新编码，也不推断 t 等于 expires_at。
var signature = regexp.MustCompile(`^(sign=[0-9A-Fa-f]{32}&t=[1-9][0-9]{9}|t=[1-9][0-9]{9}&sign=[0-9A-Fa-f]{32})$`)

func (p *provider) sign(ctx context.Context, path string) (ticket, error) {
	if err := p.budget(time.Now()); err != nil {
		return ticket{}, err
	}
	resp, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodGet, URL: origin + "/v1/sign?path=" + path})
	// 保守地从收到签发结果开始计时。已经交给传输的失败请求和缓存命中也计数。
	var detail *guanchao.HTTPError
	if err == nil || errors.As(err, &detail) && detail.Attempts > 0 {
		p.issued = append(p.issued, time.Now())
	}
	var fields map[string]json.RawMessage
	var code *int
	hasCode := len(resp.Body) <= 8<<10 && utf8.Valid(resp.Body) && strictjson.Decode(resp.Body, &fields) == nil &&
		json.Unmarshal(fields["code"], &code) == nil && code != nil
	if hasCode && *code != 0 {
		return ticket{}, errors.Join(business(*code), err)
	}
	if err != nil {
		return ticket{}, err
	}
	if resp.StatusCode != http.StatusOK || !mediaType(resp, "application/json") || !hasCode {
		return ticket{}, model.ErrProtocol
	}
	var out ticket
	if json.Unmarshal(fields["data"], &out) != nil {
		return ticket{}, model.ErrProtocol
	}
	query, ok := strings.CutPrefix(out.URL, downloadOrigin+path+"?")
	if !ok || !signature.MatchString(query) || out.ExpiresAt <= time.Now().Unix() || out.ExpiresIn <= 0 {
		return ticket{}, model.ErrProtocol
	}
	return out, nil
}

func mediaType(resp guanchao.HTTPResponse, want string) bool {
	media, params, err := mime.ParseMediaType(resp.ContentType)
	return err == nil && media == want && (params["charset"] == "" || strings.EqualFold(params["charset"], "utf-8"))
}

// 只在解析签发返回后向固定 CDN 发送一次裸 GET。短链不进入快照、错误和回调。
func download(ctx context.Context, signed ticket) ([]byte, error) {
	// 绝对过期时刻和剩余秒数取较早者，避免显式限速后仍发送过期链接。
	now := time.Now().Unix()
	until := now + min(signed.ExpiresAt-now, signed.ExpiresIn)
	ctx, cancel := context.WithDeadline(ctx, time.Unix(until, 0))
	defer cancel()
	resp, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodGet, URL: signed.URL})
	if err != nil {
		if resp.StatusCode == http.StatusNotFound {
			return nil, model.NewError(model.ErrNotCovered, err)
		}
		return nil, err
	}
	if resp.StatusCode != http.StatusOK || !mediaType(resp, "text/csv") {
		return nil, model.ErrProtocol
	}
	return resp.Body, nil
}

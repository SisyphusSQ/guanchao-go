package guanchao

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"

	"github.com/SisyphusSQ/guanchao-go/model"
)

// HTTPConfig 为当前客户端的一个来源指定唯一 HTTPS 目标、单跳传输和可选回调。
// Origin 只能包含协议、主机和可选端口。调用方负责传输和回调的并发安全及资源回收。
type HTTPConfig struct {
	Source           string                                                  `json:"-"`
	Origin           string                                                  `json:"-"`
	Transport        http.RoundTripper                                       `json:"-"`
	Credentials      func(context.Context, HTTPRequest) (http.Header, error) `json:"-"`
	Diagnose         func(HTTPDiagnostic)                                    `json:"-"`
	MaxResponseBytes int64                                                   `json:"-"`
}

// String 隐藏目标、传输和认证配置。
func (HTTPConfig) String() string { return "HTTPConfig" }

// GoString 防止 %#v 展开配置。
func (c HTTPConfig) GoString() string { return c.String() }

// HTTPRequest 由适配器构造。URL 必须是已配置目标上的绝对地址。
// 仅 RequireAuth 为真时才调用凭据提供方。Repeatable 仅用于显式声明读取可重复。
type HTTPRequest struct {
	Method      string `json:"-"`
	URL         string `json:"-"`
	ContentType string `json:"-"`
	Body        []byte `json:"-"`
	RequireAuth bool   `json:"-"`
	Repeatable  bool   `json:"-"`
}

// String 隐藏路径、参数和载荷。
func (HTTPRequest) String() string { return "HTTPRequest" }

// GoString 防止 %#v 展开请求。
func (r HTTPRequest) GoString() string { return r.String() }

// HTTPResponse 保存已关闭响应体后的状态码和有界原始字节。
// 适配器可显式解析 4xx、5xx 的业务错误，不应记录或转交原文。
type HTTPResponse struct {
	StatusCode int    `json:"status_code"`
	Body       []byte `json:"-"`
}

// String 仅显示响应状态码。
func (r HTTPResponse) String() string { return fmt.Sprintf("HTTPResponse(%d)", r.StatusCode) }

// GoString 防止 %#v 展开响应体。
func (r HTTPResponse) GoString() string { return r.String() }

// HTTPStage 是一次传输完成或失败时的处理阶段。
type HTTPStage string

const (
	// HTTPPrepare 表示请求或目标配置校验失败。
	HTTPPrepare HTTPStage = "prepare"
	// HTTPMissingCredentials 表示需要认证但未配置凭据。
	HTTPMissingCredentials HTTPStage = "missing_credentials"
	// HTTPCredentials 表示获取或校验认证头失败。
	HTTPCredentials HTTPStage = "credentials"
	// HTTPTransport 表示未能取得 HTTP 响应。
	HTTPTransport HTTPStage = "transport"
	// HTTPStatus 表示状态码或响应形式不被接受。
	HTTPStatus HTTPStage = "status"
	// HTTPRead 表示响应体读取中断。
	HTTPRead HTTPStage = "read"
	// HTTPComplete 表示已读完成功的 HTTP 响应，业务状态仍需适配器判断。
	HTTPComplete HTTPStage = "complete"
)

// HTTPDiagnostic 是可选诊断回调收到的安全摘要。成功时 Kind 为空。
type HTTPDiagnostic struct {
	Source     string          `json:"source"`
	Stage      HTTPStage       `json:"stage"`
	StatusCode int             `json:"status_code,omitempty"`
	Kind       model.ErrorKind `json:"kind,omitempty"`
}

// String 以安全字段显示摘要，避免将空分类格式化为无效错误。
func (d HTTPDiagnostic) String() string {
	return fmt.Sprintf("http(source=%s, stage=%s, status=%d, kind=%s)", d.Source, d.Stage, d.StatusCode, string(d.Kind))
}

// HTTPError 可由 errors.As 提取，携带一次失败的阶段和状态，不保存上游原始错误。
type HTTPError struct{ HTTPDiagnostic }

// Error 返回安全的失败摘要。
func (e HTTPError) Error() string { return e.String() }

type httpTarget struct {
	HTTPConfig
	host string
}

// WithHTTP 将一个来源绑定到一个显式注入的单跳传输。相同来源重复配置会拒绝请求。
// MaxResponseBytes 为零时单个响应最多 8 MiB。客户端构造不发起请求或读取凭据。
func WithHTTP(config HTTPConfig) Option {
	return Option{apply: func(c *Client) {
		if !publicName.MatchString(config.Source) {
			return
		}
		if _, duplicate := c.http[config.Source]; duplicate {
			c.http[config.Source] = &httpTarget{}
			return
		}
		target := &httpTarget{HTTPConfig: config}
		c.http[config.Source] = target
		origin, err := url.Parse(config.Origin)
		if err != nil || nilImplementation(config.Transport) || origin.Scheme != "https" || origin.Hostname() == "" || origin.User != nil ||
			(origin.Path != "" && origin.Path != "/") || strings.ContainsAny(config.Origin, "?#") {
			return
		}
		target.host = origin.Host
		if target.MaxResponseBytes == 0 {
			target.MaxResponseBytes = 8 << 20
		}
	}}
}

type httpAccessKey struct{}

// 上下文只带本次取页的授权引用，不携带客户端或其他来源。取页退出时清空引用，
// 即使适配器保留了去除取消信号的上下文，也无法再凭它取用凭据。
func (c *Client) httpContext(ctx context.Context, selection Selection) (context.Context, func()) {
	var target *httpTarget
	if selection.Method == model.MethodOnline {
		target = c.http[selection.Source]
	}
	if target == nil && ctx.Value(httpAccessKey{}) == nil {
		return ctx, func() {}
	}
	// 嵌套查询也要遮蔽上层授权，尤其是未配置传输或只读文件的来源。
	access := new(atomic.Pointer[httpTarget])
	access.Store(target)
	ctx, cancel := context.WithCancel(ctx)
	return context.WithValue(ctx, httpAccessKey{}, access), func() {
		access.Store(nil)
		cancel()
	}
}

func currentTarget(ctx context.Context) *httpTarget {
	access, _ := ctx.Value(httpAccessKey{}).(*atomic.Pointer[httpTarget])
	if access == nil {
		return nil
	}
	return access.Load()
}

// DoHTTP 仅供已通过分派的在线适配器在 FetchPage 中调用。拒绝重定向，不读取全局传输。
// 非 2xx 同时返回状态和可分类错误，错误链中仅保留安全摘要与标准上下文原因。
func DoHTTP(ctx context.Context, request HTTPRequest) (HTTPResponse, error) {
	target := currentTarget(ctx)
	if target == nil {
		return HTTPResponse{}, model.ErrUnsupported
	}
	response, stage, err := target.attempt(ctx, request)
	event := HTTPDiagnostic{Source: target.Source, Stage: stage, StatusCode: response.StatusCode}
	if err != nil {
		kind, cause := classifyHTTP(ctx, stage, response.StatusCode, err)
		event.Kind = kind
		err = model.NewError(kind, errors.Join(&HTTPError{event}, cause))
	}
	if target.Diagnose != nil {
		target.Diagnose(event)
	}
	return response, err
}

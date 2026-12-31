package guanchao

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// HTTPConfig 为当前客户端的一个来源指定 HTTPS 目标、单跳传输和可选回调。
// Origin 只能包含协议、主机和可选端口。调用方负责传输和回调的并发安全及资源回收。
type HTTPConfig struct {
	Source           string                                                  `json:"-"`
	Origin           string                                                  `json:"-"`
	Transport        http.RoundTripper                                       `json:"-"`
	Credentials      func(context.Context, HTTPRequest) (http.Header, error) `json:"-"`
	Diagnose         func(HTTPDiagnostic)                                    `json:"-"`
	MaxResponseBytes int64                                                   `json:"-"`
	Policy           HTTPPolicy                                              `json:"-"`
	Clock            HTTPClock                                               `json:"-"`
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

// ErrHTTPResponseTooLarge 表示实际响应超过来源上限，同时匹配 model.ErrProtocol。
var ErrHTTPResponseTooLarge = errors.New("HTTP response exceeds configured limit")

// HTTPResponse 保存已关闭响应体后的状态码和有界原始字节。
// 适配器可显式解析 4xx、5xx 的业务错误，不应记录或转交原文。
type HTTPResponse struct {
	StatusCode int `json:"status_code"`
	// ContentType 仅在响应有唯一 Content-Type 头时提供原值，禁止写入诊断。
	ContentType string `json:"-"`
	Body        []byte `json:"-"`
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
	// HTTPWait 表示并发排队、来源限速或重试退避未完成。
	HTTPWait HTTPStage = "wait"
	// HTTPMissingCredentials 表示需要认证但未配置凭据。
	HTTPMissingCredentials HTTPStage = "missing_credentials"
	// HTTPCredentials 表示获取或校验凭据失败。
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

// HTTPBudget 指明阻止下一次尝试的预算。空值表示未耗尽预算。
type HTTPBudget string

const (
	// HTTPAttemptBudget 表示已用完允许的尝试次数。
	HTTPAttemptBudget HTTPBudget = "attempts"
	// HTTPTimeBudget 表示已经截止，或者下一次允许发送的时刻不早于截止时间。
	HTTPTimeBudget HTTPBudget = "deadline"
)

// HTTPDiagnostic 是一次 DoHTTP 的最终安全摘要。成功时 Kind 为空。
// Attempts 只计实际调用 RoundTrip 的次数。Retryable 表示故障暂时且读取可重复，
// 不代表本次仍有预算。RetryAfter 是建议至少等待的时长。成功时仅报告当前响应头要求的剩余等待，不表示需要重发。
type HTTPDiagnostic struct {
	Source     string          `json:"source"`
	Stage      HTTPStage       `json:"stage"`
	StatusCode int             `json:"status_code,omitempty"`
	Kind       model.ErrorKind `json:"kind,omitempty"`
	Attempts   int             `json:"attempts"`
	Retryable  bool            `json:"retryable,omitempty"`
	RetryAfter time.Duration   `json:"retry_after_ns,omitempty"`
	Exhausted  HTTPBudget      `json:"exhausted,omitempty"`
}

// String 以安全字段显示摘要，避免将空分类格式化为无效错误。
func (d HTTPDiagnostic) String() string {
	return fmt.Sprintf("http(source=%s, stage=%s, status=%d, kind=%s, attempts=%d, retryable=%t, retry_after=%s, exhausted=%s)",
		d.Source, d.Stage, d.StatusCode, string(d.Kind), d.Attempts, d.Retryable, d.RetryAfter, d.Exhausted)
}

// HTTPError 可由 errors.As 提取，携带一次失败的阶段和状态，不保存上游原始错误。
type HTTPError struct{ HTTPDiagnostic }

// Error 返回安全的失败摘要。
func (e HTTPError) Error() string { return e.String() }

type httpTarget struct {
	HTTPConfig
	host         string
	downloadHost string
	jsonToken    *jsonTokenAuth
	quotaOnly    bool // 先设置了窗口，尚未绑定传输。
	limit        httpLimit
}

// WithHTTP 将一个来源绑定到一个显式注入的单跳传输。相同来源重复配置会拒绝请求。
// MaxResponseBytes 为零时单个响应最多 8 MiB。客户端构造不发起请求或读取凭据。
func WithHTTP(config HTTPConfig) Option {
	return withHTTP(config, nil, nil)
}

// WithPublicDownload 将同一个匿名来源绑定到固定的签发站和文件站。
// 只允许无凭据、无请求体的 GET。两次请求须由适配器显式发起并共用限速，
// 传输层不跟随跳转。适配器还须验证临时链接确实指向本次请求的文件。
func WithPublicDownload(config HTTPConfig, downloadOrigin string) Option {
	return withHTTP(config, &downloadOrigin, nil)
}

func originHost(raw string) string {
	origin, err := url.Parse(raw)
	if err != nil || origin.Scheme != "https" || origin.Hostname() == "" || origin.User != nil ||
		(origin.Path != "" && origin.Path != "/") || strings.ContainsAny(raw, "?#") {
		return ""
	}
	return origin.Host
}

func withHTTP(config HTTPConfig, download *string, auth *jsonTokenAuth) Option {
	return Option{apply: func(c *Client) {
		if !publicName.MatchString(config.Source) {
			return
		}
		target := c.http[config.Source]
		if target == nil {
			target = new(httpTarget)
			c.http[config.Source] = target
		} else if !target.quotaOnly {
			c.http[config.Source] = &httpTarget{}
			return
		}
		target.quotaOnly = false
		target.HTTPConfig = config
		if auth != nil {
			if config.Credentials != nil || auth.allow == nil || !publicName.MatchString(auth.field) {
				return
			}
			target.jsonToken = auth
		}
		host := originHost(config.Origin)
		if host == "" || nilImplementation(config.Transport) {
			return
		}
		if download != nil {
			target.downloadHost = originHost(*download)
			if config.Credentials != nil || target.downloadHost == "" || target.downloadHost == host {
				return
			}
		}
		if !target.configurePolicy() {
			return
		}
		target.host = host
		if target.MaxResponseBytes == 0 {
			target.MaxResponseBytes = 8 << 20
		}
	}}
}

type httpAccessKey struct{}

type httpAccess struct {
	target    *httpTarget
	callerErr func() error
}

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
	access := new(atomic.Pointer[httpAccess])
	if target != nil && !target.quotaOnly {
		access.Store(&httpAccess{target: target, callerErr: ctx.Err})
	}
	ctx, cancel := context.WithCancel(ctx)
	return context.WithValue(ctx, httpAccessKey{}, access), func() {
		access.Store(nil)
		cancel()
	}
}

func currentAccess(ctx context.Context) *httpAccess {
	access, _ := ctx.Value(httpAccessKey{}).(*atomic.Pointer[httpAccess])
	if access == nil {
		return nil
	}
	return access.Load()
}

// 父任务取消时逐个通知子任务。其他请求可能先归还并发名额，此时排队请求的
// ctx.Err 仍为空。直接检查分派前调用方的状态，取页结束时和目标一起撤销。
func (t *httpTarget) checkAccess(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	access := currentAccess(ctx)
	if access == nil || access.target != t {
		return context.Canceled
	}
	return access.callerErr()
}

// DoHTTP 仅供已通过分派的在线适配器在 FetchPage 中调用。拒绝重定向，不读取全局传输。
// 非 2xx 同时返回状态和可分类错误，错误链中仅保留安全摘要与标准上下文原因。
func DoHTTP(ctx context.Context, request HTTPRequest) (HTTPResponse, error) {
	access := currentAccess(ctx)
	if access == nil {
		return HTTPResponse{}, model.ErrUnsupported
	}
	target := access.target
	response, event, cause := target.execute(ctx, request)
	if target.Diagnose != nil {
		target.Diagnose(event)
	}
	if event.Kind != "" {
		return response, model.NewError(event.Kind, errors.Join(&HTTPError{event}, cause))
	}
	return response, nil
}

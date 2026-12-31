// Package fed 订阅美联储理事会 All Press Releases 的当期新闻索引。
// 来源为 Board of Governors of the Federal Reserve System，不读取正文或第三方链接。
package fed

import (
	"context"
	"mime"
	"net/http"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/filepage"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	// Source 只对应理事会的 All Press Releases RSS。
	Source = "fed-rss"
	// Attribution 是使用理事会发布资料时须保留的来源署名。
	Attribution = "Board of Governors of the Federal Reserve System"
	origin      = "https://www.federalreserve.gov"
)

// Config 使用调用方提供的单跳传输，不携带凭据，不跟随跳转或重试。
type Config struct {
	Transport http.RoundTripper       `json:"-"`
	Diagnose  func(gc.HTTPDiagnostic) `json:"-"`
}

func (Config) String() string     { return "fed.Config" }
func (c Config) GoString() string { return c.String() }

// Query 读取一次完整的当前窗口，既不选栏目也不回查历史。
type Query struct{}

// Release 是原站的公开索引。PubDate 保留时间原文，Published 表示同一个 GMT 时刻。
// GUID 是条目原始标识，不推断更新或修订版本。Link 只作出处。
type Release struct {
	GUID, Title, Link, Category, PubDate string
	Published                            model.Instant
}

var scope = gc.Scope{Market: "US", Granularity: "event"}
var press = gc.NewEndpoint[Query, Release]("news.fed_press", func(Query) (gc.Scope, error) { return scope, nil })

// PressEndpoint 按发布时间、GUID 升序返回本次订阅的公开索引。
func PressEndpoint() *gc.Endpoint[Query, Release] { ep := *press; return &ep }

// NewClient 为个人研究登记固定的匿名订阅入口。同一客户端单并发，间隔至少一分钟。
func NewClient(cfg Config, opts ...gc.Option) (*gc.Client, error) {
	if cfg.Transport == nil {
		return nil, model.ErrInvalidRequest
	}
	h := gc.HTTPConfig{Source: Source, Origin: origin, Transport: cfg.Transport, Diagnose: cfg.Diagnose, MaxResponseBytes: 2 << 20,
		Policy: gc.HTTPPolicy{MaxConcurrent: 1, MinInterval: time.Minute}}
	c := gc.NewClient(append([]gc.Option{gc.WithHTTP(h)}, opts...)...)
	p := builtin.Bind(Source, model.MethodOnline, fetch)
	if err := gc.RegisterFor(c, PressEndpoint(), Source, model.MethodOnline, []gc.Scope{scope}, p, gc.Local|gc.Server|gc.Scheduled); err != nil {
		return nil, err
	}
	return c, nil
}

func fetch(ctx context.Context, _ Query, cursor string) (gc.Page[Release], error) {
	var page gc.Page[Release]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, gc.ErrCursor)
	}
	resp, err := gc.DoHTTP(ctx, gc.HTTPRequest{Method: http.MethodGet, URL: origin + "/feeds/press_all.xml"})
	if err != nil {
		return page, err
	}
	media, _, err := mime.ParseMediaType(resp.ContentType)
	if err != nil || resp.StatusCode != http.StatusOK || (media != "text/xml" && media != "application/xml" && media != "application/rss+xml") {
		return page, model.ErrProtocol
	}
	collected, err := model.ParseInstant(time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return page, err
	}
	page.Result.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionSecond, Collected: &collected, Coverage: model.Coverage{Market: scope.Market}}
	err = decode(ctx, resp.Body, &page.Result)
	return page, err
}

// Page 在同一份完整结果内分页。首个 cursor 为空，之后传回上一页的 Next。
// size 为零返回整份。切页不会联网，重新获取或更改内容、页长后不能续用旧游标。
func Page(r model.Result[Release], size int, cursor string) (gc.Page[Release], error) {
	if err := r.Err(); err != nil {
		return gc.Page[Release]{}, err
	}
	if r.Meta.Source != Source || r.Meta.Method != model.MethodOnline || r.Meta.Collected == nil {
		return gc.Page[Release]{}, model.ErrInvalidResult
	}
	binding := struct {
		Meta model.Provenance
		Size int
	}{r.Meta, size}
	return filepage.Slice(r, "", binding, func(v Release) any { return v }, size, cursor)
}

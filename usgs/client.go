// Package usgs 按出版年核查美国地质调查局的 Mineral Commodity Summaries 年报及其当前 PDF。
// 只提供行业研究书目，不覆盖个股研报或投资评级。
package usgs

import (
	"context"
	"net/http"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	// Source 限定 USGS 矿产品行业年报系列。
	Source       = "usgs-mcs"
	origin       = "https://pubs.usgs.gov"
	catalogLimit = 16 << 20
	// USGS 2026 年报 1.3 版约 16.8 MiB。只在启用原件时增大该客户端的响应上限。
	documentLimit = 20 << 20
)

// Config 默认仅注册书目。另行确认本人可阅读该版原件后，由 AllowPDF 逐篇授权。
// Transport 由调用者提供可信单跳传输，不记录原件。
// 仅查书目时每个响应最多 16 MiB，配置 AllowPDF 的客户端每个响应最多 20 MiB。
type Config struct {
	Transport http.RoundTripper
	AllowPDF  func(context.Context, Entry) bool
	Diagnose  func(guanchao.HTTPDiagnostic)
}

var catalogScope = guanchao.Scope{Market: "GLOBAL", Granularity: "year"}
var pdfScope = guanchao.Scope{Market: "GLOBAL", Granularity: "pdf"}

// NewClient 以单并发、最少间隔 66 秒、单次发送查询同站目录和获权 PDF。
// 本机限速不代表上游承诺或其他进程可用的配额。
func NewClient(cfg Config, opts ...guanchao.Option) (*guanchao.Client, error) {
	if cfg.Transport == nil {
		return nil, model.ErrInvalidRequest
	}
	limit := int64(catalogLimit)
	if cfg.AllowPDF != nil {
		limit = documentLimit
	}
	h := guanchao.HTTPConfig{Source: Source, Origin: origin, Transport: cfg.Transport, Diagnose: cfg.Diagnose, MaxResponseBytes: limit,
		Policy: guanchao.HTTPPolicy{MaxConcurrent: 1, MinInterval: 66 * time.Second, RequestTimeout: 2 * time.Minute, AttemptTimeout: 45 * time.Second}}
	c := guanchao.NewClient(append([]guanchao.Option{guanchao.WithHTTP(h)}, opts...)...)
	env := guanchao.Local | guanchao.Server | guanchao.Scheduled
	if err := guanchao.RegisterFor(c, AnnualEndpoint(), Source, model.MethodOnline, []guanchao.Scope{catalogScope}, builtin.Bind(Source, model.MethodOnline, annual), env); err != nil {
		return nil, err
	}
	if cfg.AllowPDF != nil {
		p := documentProvider{allow: cfg.AllowPDF}
		if err := guanchao.RegisterFor(c, pdfEndpoint, Source, model.MethodOnline, []guanchao.Scope{pdfScope}, builtin.Bind(Source, model.MethodOnline, p.fetch), env); err != nil {
			return nil, err
		}
	}
	return c, nil
}

func provenance(at model.Instant) model.Provenance {
	return model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: catalogScope.Market}, Collected: &at}
}

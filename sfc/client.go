// Package sfc 读取香港证券及期货事务监察委员会的当期繁体通函 RSS 索引。
// 只供本人按许可私人阅览，不获取原文或附件，不推断法律效力。
package sfc

import (
	"context"
	"mime"
	"net/http"
	"strings"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	// Source 仅对应繁体通函 RSS。本来源的权益不适用于文件站或其他频道。
	Source = "sfc"
	// Copyright 是证监会规定复制本须保留的通知。
	Copyright = "版權©證券及期貨事務監察委員會"
	origin    = "https://www.sfc.hk"
	feed      = origin + "/TC/RSS-Feeds/Circulars"
)

// Config 要求本人确认网站条款、版权及使用环境，提供不自动重试或跳转的单跳传输。
type Config struct {
	TermsConfirmed bool
	Transport      http.RoundTripper       `json:"-"`
	Diagnose       func(gc.HTTPDiagnostic) `json:"-"`
}

func (Config) String() string     { return "sfc.Config" }
func (c Config) GoString() string { return c.String() }

// Query 仅读取本次订阅的完整栏目，无法请求历史档案。
type Query struct{}

// Circular 是单条通函索引。Reference 取相互吻合的 guid 与 refNo，Link 只作出处。
// PubDate 为订阅原报时间，Published 是同一时刻的带偏移表示，不是施行或废止时刻。
// Count 为本次订阅的原始条目数，不能据此推算历史总量。
type Circular struct {
	Authority, Category, Copyright  string
	Reference, Title, Link, PubDate string
	Published                       model.Instant
	Count                           int
}

// String 不在常规日志中展开标题和链接。
func (Circular) String() string     { return "sfc.Circular" }
func (v Circular) GoString() string { return v.String() }

var scope = gc.Scope{Market: "HK", Granularity: "event"}
var circulars = gc.NewEndpoint[Query, Circular]("news.regulatory_circulars", func(Query) (gc.Scope, error) { return scope, nil })

// CircularEndpoint 查询香港证监会当期通函，按发布时间、原始编号升序返回。
// 完整仅指此份 RSS 中的条目，空订阅不能证明没有通函。
func CircularEndpoint() *gc.Endpoint[Query, Circular] { ep := *circulars; return &ep }

// NewClient 只登记本人已核准的个人阅览用途，不代为接受条款。
// 同一客户端单并发、至少间隔一分钟。跨进程和多客户端的访问须自行协调。
func NewClient(cfg Config, opts ...gc.Option) (*gc.Client, error) {
	if !cfg.TermsConfirmed {
		return nil, model.ErrUnauthorized
	}
	if cfg.Transport == nil {
		return nil, model.ErrInvalidRequest
	}
	h := gc.HTTPConfig{Source: Source, Origin: origin, Transport: cfg.Transport, Diagnose: cfg.Diagnose, MaxResponseBytes: 2 << 20,
		Policy: gc.HTTPPolicy{MaxConcurrent: 1, MinInterval: time.Minute}}
	c := gc.NewClient(append([]gc.Option{gc.WithHTTP(h)}, opts...)...)
	p := builtin.Bind(Source, model.MethodOnline, fetch)
	if err := gc.RegisterFor(c, CircularEndpoint(), Source, model.MethodOnline, []gc.Scope{scope}, p, gc.Local|gc.Server|gc.Scheduled); err != nil {
		return nil, err
	}
	return c, nil
}

func fetch(ctx context.Context, _ Query, cursor string) (gc.Page[Circular], error) {
	var page gc.Page[Circular]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, gc.ErrCursor)
	}
	resp, err := gc.DoHTTP(ctx, gc.HTTPRequest{Method: http.MethodGet, URL: feed})
	if err != nil {
		return page, err
	}
	collected, err := model.ParseInstant(time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return page, err
	}
	media, params, err := mime.ParseMediaType(resp.ContentType)
	if err != nil || resp.StatusCode != http.StatusOK || (media != "application/xml" && media != "application/rss+xml" && media != "text/xml") || params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8") {
		return page, model.ErrProtocol
	}
	rows, err := parse(resp.Body)
	if err != nil {
		return page, err
	}
	page.Result.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionSecond, Collected: &collected, Coverage: model.Coverage{Market: scope.Market}}
	err = decode(ctx, rows, &page.Result)
	return page, err
}

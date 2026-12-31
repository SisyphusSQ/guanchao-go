package pcf_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/pcf"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestExchangeOnline(t *testing.T) {
	for _, tc := range []struct {
		source, target, media, data string
		format                      pcf.Format
	}{
		{pcf.SSESource, "https://query.sse.com.cn/etfDownload/downloadETF2Bulletin.do?fundCode=509998",
			"application/octet-stream;charset=UTF-8", shXML, pcf.SSEXML},
		{pcf.SZSESource, "https://reportdocs.static.szse.cn/files/text/ETFDown/pcf_159987_20260112.xml",
			"text/xml", strings.ReplaceAll(szXML, "SyntheticFund", "PCFFile"), pcf.SZSE10},
	} {
		t.Run(tc.source, func(t *testing.T) {
			calls := 0
			rt := transport(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.Method != http.MethodGet || req.URL.String() != tc.target || req.Header.Get("Authorization") != "" ||
					req.Header.Get("Cookie") != "" || req.Referer() != "" {
					t.Fatal("只应发往对应交易所单份文件，不带用户身份或页面来源")
				}
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {tc.media}},
					Body: io.NopCloser(strings.NewReader(tc.data))}, nil
			})
			c, err := pcf.NewExchangeClientForTest(tc.source, rt)
			if err != nil {
				t.Fatal(err)
			}
			local := query(tc.format, tc.data)
			if tc.format == pcf.SZSE10 {
				local.SZRoot = "PCFFile"
			}
			ctx := context.Background()
			q := pcf.ExchangeQuery{ETF: local.ETF, Day: local.Day}
			sel := guanchao.Selection{Source: tc.source, Method: model.MethodOnline, Use: admission.PersonalResearch}
			if err := guanchao.Check(c, pcf.ExchangeEndpoint(), sel, q); err != nil || calls != 0 {
				t.Fatal("检查不应联网", err)
			}
			if err := pcf.RegisterExchangeFile(c, tc.source); err != nil {
				t.Fatal(err)
			}
			if _, err := guanchao.Query(ctx, c, pcf.Endpoint(), sel, local); !errors.Is(err, model.ErrUnsupported) || calls != 0 {
				t.Fatal("离线端点不得触发在线查询", err)
			}
			r, err := guanchao.Query(ctx, c, pcf.ExchangeEndpoint(), sel, q)
			if err != nil || calls != 1 || r.Completeness != model.Complete || len(r.Records) != 1 ||
				r.Meta.Method != model.MethodOnline || r.Meta.Source != tc.source || r.Meta.Origin != model.OriginRaw ||
				r.Meta.Collected == nil || r.Meta.Coverage.Dates.Start != q.Day || r.Meta.Coverage.Dates.End != q.Day {
				t.Fatal("须由指定场所单次取得预期日的一份清单", err)
			}
			b := r.Records[0].Value
			if b.ETF != q.ETF || b.Day != q.Day || b.Format != tc.format || b.DeclaredCount != len(b.Components) ||
				b.Previous.NAV.Number.String() != "1.1500" || b.EstimatedCash.Number.String() != "-12.50" {
				t.Fatal("篮子身份或现金字段不符")
			}
			sel.Method = model.MethodFile
			files, err := guanchao.Query(ctx, c, pcf.Endpoint(), sel, local)
			if err != nil || calls != 1 || files.Meta.Method != model.MethodFile ||
				files.Records[0].Value.Components[0].Rule != b.Components[0].Rule {
				t.Fatal("同一客户端文件路径不能联网，规则应一致", err)
			}
		})
	}
}

func TestExchangeOnlinePreflight(t *testing.T) {
	ctx := context.Background()
	q := pcf.ExchangeQuery{ETF: query(pcf.SSEXML, "").ETF, Day: "2026-01-12"}
	sel := guanchao.Selection{Source: pcf.SSESource, Method: model.MethodOnline, Use: admission.PersonalResearch}
	rt := transport(func(req *http.Request) (*http.Response, error) {
		t.Fatal("核验前或核验失败不应发送")
		return nil, model.ErrUnsupported
	})
	if _, err := pcf.NewExchangeClient("other"); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal("不可选择外部来源", err)
	}
	c, err := pcf.NewExchangeClientForTest(sel.Source, rt)
	if err != nil {
		t.Fatal(err)
	}
	reject := func(c *guanchao.Client, sel guanchao.Selection, q pcf.ExchangeQuery, want error) {
		t.Helper()
		if _, err := guanchao.Query(ctx, c, pcf.ExchangeEndpoint(), sel, q); !errors.Is(err, want) {
			t.Fatal("应在请求前拒绝", err)
		}
	}
	for _, use := range []admission.Use{"", admission.PersonalCalendar} {
		bad := sel
		bad.Use = use
		reject(c, bad, q, model.ErrUnauthorized)
	}
	for _, code := range []string{"5&1234", "51111", "15/987", "159987", "５00001"} {
		bad := q
		bad.ETF.Code = code
		reject(c, sel, bad, model.ErrInvalidRequest)
	}
	bad := q
	bad.Day = "2026-02-30"
	reject(c, sel, bad, model.ErrInvalidRequest)
	bad = q
	bad.ETF.Asset = model.AssetStock
	reject(c, sel, bad, model.ErrInvalidRequest)
	bad = q
	bad.ETF = query(pcf.SZSE10, "").ETF
	reject(c, sel, bad, model.ErrUnsupported)
	if _, err := guanchao.QueryPage(ctx, c, pcf.ExchangeEndpoint(), sel, q, "next"); !errors.Is(err, guanchao.ErrCursor) {
		t.Fatal("清单没有续页", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := guanchao.Query(canceled, c, pcf.ExchangeEndpoint(), sel, q); !errors.Is(err, context.Canceled) {
		t.Fatal("查询取消时必须停止", err)
	}
	blocked, err := pcf.NewExchangeClient(sel.Source, guanchao.WithCatalog(admission.Catalog{}))
	if err != nil {
		t.Fatal(err)
	}
	if err := guanchao.Check(blocked, pcf.ExchangeEndpoint(), sel, q); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal("必须遵守客户端准入快照", err)
	}
	duplicate, err := pcf.NewExchangeClientForTest(sel.Source, rt, guanchao.WithHTTP(guanchao.HTTPConfig{
		Source: sel.Source, Origin: "https://query.sse.com.cn", Transport: rt,
	}))
	if err != nil {
		t.Fatal(err)
	}
	reject(duplicate, sel, q, model.ErrInvalidRequest)
}

func TestExchangeOnlineFailure(t *testing.T) {
	sz := strings.ReplaceAll(szXML, "SyntheticFund", "PCFFile")
	for _, tc := range []struct {
		name        string
		status      int
		media, data string
		want        error
		field       string
	}{
		{"redirect", 302, "", "", model.ErrProtocol, ""},
		{"denied", 403, "", "private", model.ErrUnauthorized, ""},
		{"missing", 404, "", "private", model.ErrNotCovered, ""},
		{"limited", 429, "", "", model.ErrRateLimited, ""},
		{"partial", 206, "application/xml", sz, model.ErrProtocol, ""},
		{"html", 200, "text/html", "<html>private</html>", model.ErrProtocol, ""},
		{"truncated", 200, "application/xml", strings.TrimSuffix(sz, "</PCFFile>"), model.ErrParse, "xml"},
		{"wrong-code", 200, "text/xml", strings.Replace(sz, "159987", "159988", 1), model.ErrData, "SecurityID"},
		{"wrong-day", 200, "text/xml", strings.Replace(sz, "20260112", "20260113", 1), model.ErrData, "TradingDay"},
		{"wrong-root", 200, "text/xml", szXML, model.ErrParse, "root"},
		{"bad-flag", 200, "text/xml", strings.Replace(sz, "SubstituteFlag>0", "SubstituteFlag>private", 1), model.ErrData, "SubstituteFlag"},
		{"stale", 200, "application/octet-stream", strings.Replace(shXML, "20260112", "20260111", 1), model.ErrData, "TradingDay"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			rt := transport(func(req *http.Request) (*http.Response, error) {
				calls++
				return &http.Response{StatusCode: tc.status, Header: http.Header{"Content-Type": {tc.media}, "Location": {"https://example.invalid/private"}},
					Body: io.NopCloser(strings.NewReader(tc.data))}, nil
			})
			source, q := pcf.SZSESource, query(pcf.SZSE10, "")
			if tc.name == "stale" {
				source, q = pcf.SSESource, query(pcf.SSEXML, "")
			}
			c, err := pcf.NewExchangeClientForTest(source, rt)
			if err != nil {
				t.Fatal(err)
			}
			sel := guanchao.Selection{Source: source, Method: model.MethodOnline, Use: admission.PersonalResearch}
			r, err := guanchao.Query(context.Background(), c, pcf.ExchangeEndpoint(), sel, pcf.ExchangeQuery{ETF: q.ETF, Day: q.Day})
			if !errors.Is(err, tc.want) || calls != 1 || len(r.Records) != 0 || strings.Contains(fmt.Sprintf("%v %#v", err, err), "private") {
				t.Fatal("出现错误应停止且不泄露原文", err)
			}
			var at *pcf.Error
			if tc.field != "" && (!errors.As(err, &at) || at.Field != tc.field || at.Line == 0) {
				t.Fatal("应可定位清单错误", err)
			}
			var detail *guanchao.HTTPError
			if tc.status >= 300 && (!errors.As(err, &detail) || detail.StatusCode != tc.status) {
				t.Fatal("应保留安全 HTTP 状态", err)
			}
		})
	}
}

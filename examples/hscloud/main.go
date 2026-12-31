// 使用自编记录和本机临时文件站演示 896 目录、正文与单件 PDF 的独立审批。
// 合成协议只是示例私有映射，不代表持有人实际账户的返回格式。
package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/hscloud"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

const (
	use    = gc.Server | gc.Scheduled
	owner  = "own-demo-file"
	sample = "自编公告文字"
)

var stock = model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000001"}
var ref = hscloud.Reference{Stock: stock, Table: "example", URLID: "9007199254740993"}

// 此版本来自单独核实的自编材料清单，不根据 PID 或发布时间构造。
var id = content.ID{Namespace: hscloud.Source, Value: ref.URLID, Version: "approved-v2"}

type fixture struct{ origin, length string }

func (f fixture) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != "open.hscloud.cn" || r.Header.Get("Authorization") != "Bearer synthetic" {
		return nil, model.ErrUnauthorized
	}
	marker := strings.TrimPrefix(r.URL.Path, "/gildataastock/v1/astockinfo/")
	if marker == string(hscloud.Originals) && !r.URL.Query().Has("secu_code") {
		marker = string(hscloud.MarketOriginals)
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/x-example"}}, Body: io.NopCloser(strings.NewReader(marker))}, nil
}
func (f fixture) decode(_ context.Context, p hscloud.Product, r gc.HTTPResponse) ([]map[string]string, error) {
	if r.ContentType != "application/x-example" || string(r.Body) != string(p) {
		return nil, model.ErrProtocol
	}
	switch p {
	case hscloud.Originals, hscloud.MarketOriginals:
		return []map[string]string{{"secu_code": stock.Code, "tname": ref.Table, "url_id": ref.URLID,
			"info_publ_date": "2025-06-06", "info_type": "70", "info_title": "自编原报", "page_no": "1", "page_count": "1"}}, nil
	case hscloud.Texts:
		return []map[string]string{{"content": sample}}, nil
	case hscloud.Locations:
		return []map[string]string{{"download_url": f.origin + "/approved", "expirationtime": "active", "filelength": f.length, "hashcode": "checked", "lastmodified": "confirmed"}}, nil
	}
	return nil, model.ErrUnsupported
}

func approve(_ context.Context, p hscloud.Product, key hscloud.Reference, r *content.Resource) error {
	if p == hscloud.MarketOriginals && key == (hscloud.Reference{}) && r == nil {
		return nil
	}
	if p == hscloud.Originals && key.Stock == stock && r == nil {
		return nil
	}
	if key == ref && r != nil && r.Origin.ID == id && (p == hscloud.Texts && r.Part == "body" || p == hscloud.Locations && r.Part == "appendix") {
		return nil
	}
	return model.ErrUnauthorized
}

func one[T any](v model.Result[T], err error) T {
	if !errors.Is(err, model.ErrPartial) || len(v.Records) != 1 {
		log.Fatal("示例应返回一件材料并报告覆盖或版次缺口")
	}
	return v.Records[0].Value
}
func main() {
	ctx := context.Background()
	pdf := blank()
	var requests atomic.Int32
	site := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("Authorization") != "" || r.URL.Path != "/approved" {
			w.WriteHeader(403)
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write(pdf)
	}))
	defer site.Close()
	f := fixture{site.URL, strconv.Itoa(len(pdf))}
	cfg := hscloud.Config{Environments: use, Token: gc.NewTokenSource(gc.AccessToken{Value: "synthetic"}, nil),
		Transport: f, Authorize: approve, Decode: f.decode, MaxResponseBytes: 4096, Windows: []gc.HTTPWindow{{Period: time.Minute, Requests: 4}}}
	for _, p := range []hscloud.Product{hscloud.Originals, hscloud.Texts, hscloud.Locations} {
		cfg.Grants = append(cfg.Grants, hscloud.Grant{Venue: stock.Venue, Product: p})
	}
	// 单券批准不会一并开放跨场所目录。
	cfg.Grants = append(cfg.Grants, hscloud.Grant{Product: hscloud.MarketOriginals})
	c, err := hscloud.NewClient(cfg, gc.WithEnvironment(use))
	if err != nil {
		log.Fatal(err)
	}
	sel := gc.Selection{Source: hscloud.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	query := hscloud.DirectoryRequest{Stock: stock, Dates: model.DateRange{Start: "2025-06-06", End: "2025-06-06"}, Page: 1, Size: 5}
	result, err := gc.Query(ctx, c, hscloud.DirectoryEndpoint(), sel, query)
	entry := one(result, err)
	cross := hscloud.MarketRequest{Dates: query.Dates, Page: 1, Size: 5}
	page, err := gc.Query(ctx, c, hscloud.MarketEndpoint(), sel, cross)
	one(page, err)
	// 自编两地名录只含这只深市股票，沪市已有完整空表。名录截止点只约束身份。
	sh := security.Scope{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock}
	sz := security.Scope{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock}
	v := model.Publication{Day: "2025-06-05", Zone: "Asia/Shanghai"}
	d, err := security.NewDirectory("owned", []security.Snapshot{
		{Scope: sh, Dates: query.Dates, Published: v, Complete: true},
		{Scope: sz, Dates: query.Dates, Published: v, Complete: true, Entries: []security.Entry{{ID: "demo", Instrument: stock, Codes: map[string]string{hscloud.Source: stock.Code}}}},
	}, sh, sz)
	if err != nil {
		log.Fatal(err)
	}
	asOf := time.Date(2025, 6, 7, 0, 0, 0, 0, time.UTC)
	match := one(hscloud.CompareDirectories(ctx, d, asOf,
		[]hscloud.MarketPage{{Query: cross, Result: page}}, []hscloud.StockPage{{Query: query, Result: result}}))
	if match.Stock.Reference != entry.Reference || match.Security != "demo" {
		log.Fatal("目录观测不符")
	}
	fmt.Println("已核同窗两页的一条相符记录，未证覆盖完整，不推进续点")
	doc := hscloud.DocumentRequest{Reference: entry.Reference, Resource: content.Resource{
		Origin: content.Origin{ID: id, Publisher: "自编", Published: model.Publication{Day: entry.Day, Zone: "Asia/Shanghai"}},
		Market: stock.Market, AsOf: asOf,
		Kind: content.Transcript, Part: "body", ExpectedBytes: int64(len(sample))}}
	text := one(gc.Query(ctx, c, hscloud.TextEndpoint(), sel, doc))
	if s, err := text.Read(); err != nil || s != sample {
		log.Fatal("文字核对失败")
	}
	doc.Resource.Kind, doc.Resource.Part, doc.Resource.ExpectedBytes = content.PDF, "appendix", int64(len(pdf))
	loc := one(gc.Query(ctx, c, hscloud.LocationEndpoint(), sel, doc))
	fmt.Println("已核目录和文字，来源未证版次，文件请求数", requests.Load())

	// 文件站独立授权，不使用账户令牌。真实场景按已确认的格式、时区和校验算法复核。
	files := gc.NewClient(gc.WithEnvironment(use), gc.WithHTTP(gc.HTTPConfig{Source: owner, Origin: site.URL, Transport: site.Client().Transport, MaxResponseBytes: 4096}))
	err = content.RegisterRemoteFor(files, owner, stock.Market, content.PDF, func(_ context.Context, r content.Resource) (content.Target, error) {
		return loc.Target(r, site.URL, func(v hscloud.File) bool {
			return v.Reference == ref && v.ID == id && v.Part == "appendix" && v.ExpirationTime == "active" && v.LastModified == "confirmed" && v.HashCode == "checked" && v.FileLength == f.length
		})
	}, use)
	if err != nil {
		log.Fatal(err)
	}
	file, err := content.OpenRemote(ctx, files, owner, doc.Resource)
	if err != nil {
		log.Fatal(err)
	}
	b, err := io.ReadAll(file)
	if file.Close() != nil || err != nil || !bytes.Equal(b, pdf) || requests.Load() != 1 {
		log.Fatal("自编附件核对失败")
	}
	fmt.Println("已核自编 PDF 附件，文件请求数", requests.Load())
}

// 用空白单页核对格式和字节。
func blank() []byte {
	var out bytes.Buffer
	out.WriteString("%PDF-1.7\n")
	var offsets []int
	for i, d := range []string{"/Type/Catalog/Pages 2 0 R", "/Type/Pages/Count 1/Kids [3 0 R]", "/Type/Page/Parent 2 0 R/MediaBox [0 0 600 800]/Resources <<>>"} {
		offsets = append(offsets, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n<<%s>>\nendobj\n", i+1, d)
	}
	at := out.Len()
	out.WriteString("xref\n0 4\n0000000000 65535 f \n")
	for _, pos := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", pos)
	}
	fmt.Fprintf(&out, "trailer\n<</Root 1 0 R/Size 4>>\nstartxref\n%d\n%%%%EOF\n", at)
	return out.Bytes()
}

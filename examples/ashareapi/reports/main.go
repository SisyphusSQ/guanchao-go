// 研报目录与获权文字分别运行，每次最多一条请求。默认不读取密钥或联网。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func main() {
	list := flag.Bool("list", false, "已核个人服务器、专业研报目录权限及共享额度")
	text := flag.Bool("text", false, "另已逐件核实阅读权与目录内的原始编号")
	sector := flag.String("sector", "", "使用本人已核分类和适用期的行业板块")
	flag.Parse()
	if !*list && !*text {
		fmt.Println("默认离线。分别选择目录或逐篇获权文字，不下载附件。")
		return
	}
	if *list && *text {
		fmt.Fprintln(os.Stderr, "一次只选一个产品")
		os.Exit(2)
	}
	subject := ashareapi.ReportSubject{Sector: *sector}
	if *sector == "" {
		subject.Stock = model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: "600000"}
	}
	if err := run(subject, *text); err != nil {
		fmt.Println("缺口", model.ErrorKinds(err))
		if !errors.Is(err, model.ErrPartial) || errors.Is(err, model.ErrRateLimited) || errors.Is(err, model.ErrProtocol) || errors.Is(err, model.ErrData) {
			os.Exit(1)
		}
	}
}

func run(s ashareapi.ReportSubject, text bool) error {
	p := ashareapi.ResearchLists
	if text {
		p = ashareapi.ResearchTexts
	}
	token := guanchao.NewTokenSource(guanchao.AccessToken{Value: os.Getenv("ASHAREAPI_KEY")}, nil)
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	c, err := ashareapi.NewAccountClient(ashareapi.AccountConfig{Transport: tr, Token: token, Products: []ashareapi.Product{p}}, guanchao.WithEnvironment(guanchao.Server))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	sel := guanchao.Selection{Source: ashareapi.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	if !text {
		q := ashareapi.ReportListQuery{ReportSubject: s, Limit: 10}
		page, err := guanchao.Query(ctx, c, ashareapi.ReportListEndpoint(), sel, q)
		fmt.Println("目录行", len(page.Records), "失败项", len(page.Failures))
		return err
	}
	q := ashareapi.ReportTextQuery{ReportSubject: s, ID: os.Getenv("ASHAREAPI_REPORT_ID")}
	r, err := guanchao.Query(ctx, c, ashareapi.ReportTextEndpoint(), sel, q)
	for _, row := range r.Records {
		fmt.Println("文字字节", row.Value.Bytes, "未核原始版本")
	}
	return err
}

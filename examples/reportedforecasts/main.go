// 默认离线。已获权的个人服务器每次只调用一个产品，输出条数和错误分类。
package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

func main() {
	source := flag.String("source", "", "已持权的个人服务器产品，选 quantsonar 或 ashareapi，留空不联网")
	flag.Parse()
	if *source == "" {
		fmt.Println("默认离线。示例查询研究机构原报或供应商的一致预期。")
		return
	}
	if err := run(*source); err != nil {
		fmt.Fprintln(os.Stderr, "未完整取得", model.ErrorKinds(err))
		os.Exit(1)
	}
}

func run(source string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	token := func(name string) guanchao.TokenSource {
		return guanchao.NewTokenSource(guanchao.AccessToken{Value: os.Getenv(name)}, nil)
	}
	sel := guanchao.Selection{Source: source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: "600000"}
	switch source {
	case quantsonar.Source:
		c, err := quantsonar.NewClient(quantsonar.Config{Products: []quantsonar.Product{quantsonar.AnalystReports}, Transport: tr, Token: token("QUANTSONAR_API_KEY")}, guanchao.WithEnvironment(guanchao.Server))
		if err != nil {
			return err
		}
		q := quantsonar.AnalystQuery{ID: id, ConfirmedCNY: true, Dates: model.DateRange{Start: "2025-04-01", End: "2025-04-30"}}
		r, err := guanchao.Query(ctx, c, quantsonar.AnalystReportEndpoint(), sel, q)
		fmt.Println("研报预测行", len(r.Records), "缺口", len(r.Failures))
		return err
	case ashareapi.Source:
		c, err := ashareapi.NewAccountClient(ashareapi.AccountConfig{Products: []ashareapi.Product{ashareapi.StockConsensus}, Transport: tr, Token: token("ASHAREAPI_KEY")}, guanchao.WithEnvironment(guanchao.Server))
		if err != nil {
			return err
		}
		r, err := guanchao.Query(ctx, c, ashareapi.ConsensusEndpoint(), sel, id)
		for _, row := range r.Records {
			fmt.Println("供应商目标期行", len(row.Value.Periods))
		}
		fmt.Println("缺口", len(r.Failures))
		return err
	}
	return model.ErrUnsupported
}

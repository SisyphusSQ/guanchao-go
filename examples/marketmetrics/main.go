// 默认离线。已核实本人权益和币种后，一次只选一个产品、证券与日期。
package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	qs "github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

func main() {
	online := flag.Bool("online", false, "已确认本人 PRO 权限、运行环境及人民币口径，发一次请求")
	server := flag.Bool("server", false, "在已获权的本人服务器运行")
	report := flag.Bool("report", false, "查询财务指标，默认查询交易日估值")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	err := run(ctx, *online, *server, *report)
	cancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, model.ErrorKinds(err))
		os.Exit(1)
	}
}

func run(ctx context.Context, online, server, report bool) error {
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "300022"}
	product, day := qs.Fundamentals, model.Date("2025-05-16")
	if report {
		product, day = qs.Indicators, "2025-03-31"
	}
	if !online {
		fmt.Println("未联网", product, id.Code, day)
		return nil
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	env := gc.Local
	if server {
		env = gc.Server
	}
	c, err := qs.NewClient(qs.Config{Token: gc.NewTokenSource(gc.AccessToken{Value: os.Getenv("QUANTSONAR_API_KEY")}, nil), Products: []qs.Product{product}, Transport: tr}, gc.WithEnvironment(env))
	if err != nil {
		return err
	}
	s := gc.Selection{Source: qs.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	var r model.Result[qs.MetricRow]
	if report {
		r, err = gc.Query(ctx, c, qs.IndicatorEndpoint(), s, qs.IndicatorQuery{ID: id, PeriodEnd: day, ConfirmedCNY: true})
	} else {
		r, err = gc.Query(ctx, c, qs.FundamentalEndpoint(), s, qs.FundamentalQuery{ID: id, TradeDate: day, ConfirmedCNY: true})
	}
	if len(r.Records) > 0 {
		fmt.Println(product, r.Completeness, len(r.Records), len(r.Failures))
		for _, record := range r.Records {
			missing := 0
			for _, field := range record.Value.Fields {
				if field.Number == nil {
					missing++
				}
			}
			fmt.Println("已列字段", len(record.Value.Fields), "显式空值", missing)
		}
	}
	return err
}

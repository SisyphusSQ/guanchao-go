// 默认用自编资料复算，仅显式指定产品时发起一次本人已获权的请求。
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
	f "github.com/SisyphusSQ/guanchao-go/v2/finance"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	qs "github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

func main() {
	product := flag.String("product", "", "本人已获 PRO 的产品 balance_sheet、income、cash_flow、forecast、express，默认离线")
	id := flag.String("id", "CN:XSHE:stock:300022", "完整证券标识")
	end := flag.String("end", "2025-12-31", "报告期末")
	parent := flag.Bool("parent", false, "仅母公司报表")
	server := flag.Bool("server", false, "本人获权的非交互服务器")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	err := run(ctx, qs.Product(*product), *id, model.Date(*end), *server, *parent)
	cancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, "报表请求未完成", model.ErrorKinds(err))
		os.Exit(1)
	}
}

func run(ctx context.Context, p qs.Product, raw string, end model.Date, server, parent bool) error {
	id, err := model.ParseInstrumentID(raw)
	if err != nil {
		return err
	}
	scope := f.Consolidated
	if parent {
		scope = f.Parent
	}
	env := gc.Local
	if server {
		env = gc.Server | gc.Scheduled
	}
	if p == "" {
		k := f.ReportKey{ID: id, Period: model.DateRange{Start: "2025-01-01", End: end}, Scope: scope, Standard: "CAS", Currency: "CNY"}
		filing := f.Filing{Report: k, Kind: f.BalanceSheet, Version: "1", Reference: "sample", Published: model.Publication{Day: "2026-03-27", Zone: "Asia/Shanghai"}}
		line := func(a f.Account, n string) f.Line {
			return f.Line{Label: a.Label(), Column: f.Current, Raw: n, Unit: model.UnitThousand, Currency: k.Currency}
		}
		b, err := f.NewBook("sample", []f.Sheet{{Filing: filing, Lines: []f.Line{line(f.Assets, "100"), line(f.Liabilities, "30"), line(f.Equity, "69.999")}}})
		if err != nil {
			return err
		}
		// 自编数据允许离线复算。只开放单表，不注册摘要、期间和指标计算。
		env |= gc.Offline
		c := gc.NewClient(gc.WithEnvironment(env))
		if err := b.RegisterStatementsFor(c, env); err != nil {
			return err
		}
		sel := gc.Selection{Source: "sample", Method: model.MethodCustom}
		r, err := gc.Query(ctx, c, f.StatementEndpoint(), sel, f.FilingQuery{Report: k, Kind: f.BalanceSheet, Latest: true})
		if err != nil {
			return err
		}
		if len(r.Records) != 1 {
			return model.ErrNotCovered
		}
		d, err := r.Records[0].Value.BalanceDifference(f.Current)
		if err == nil {
			fmt.Println("示例资产减负债及权益的差额", d, k.Currency)
		}
		return err
	}
	var endpoint *gc.Endpoint[qs.ReportQuery, qs.Report]
	switch p {
	case qs.Forecasts, qs.ExpressReports:
		if parent {
			return model.ErrInvalidRequest
		}
	case qs.IncomeStatements:
		endpoint = qs.IncomeStatementEndpoint()
	case qs.CashFlowStatements:
		endpoint = qs.CashFlowStatementEndpoint()
	case qs.BalanceSheets:
		endpoint = qs.BalanceSheetEndpoint()
	default:
		return model.ErrUnsupported
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	c, err := qs.NewClient(qs.Config{Transport: tr, Products: []qs.Product{p}, Token: gc.NewTokenSource(gc.AccessToken{Value: os.Getenv("QUANTSONAR_API_KEY")}, nil)}, gc.WithEnvironment(env))
	if err != nil {
		return err
	}
	sel := gc.Selection{Method: model.MethodOnline, Source: qs.Source, Use: admission.PersonalResearch}
	q := qs.BusinessQuery{ID: id, PeriodEnd: end}
	switch p {
	case qs.Forecasts:
		r, err := gc.Query(ctx, c, qs.ForecastEndpoint(), sel, q)
		fmt.Println("预告", len(r.Records), "失败项", len(r.Failures), r.Completeness)
		return err
	case qs.ExpressReports:
		r, err := gc.Query(ctx, c, qs.ExpressEndpoint(), sel, q)
		fmt.Println("快报", len(r.Records), "失败项", len(r.Failures), r.Completeness)
		return err
	}
	r, err := gc.Query(ctx, c, endpoint, sel, qs.ReportQuery{ID: id, PeriodEnd: end, Scope: scope})
	fmt.Println("原报", len(r.Records), "失败项", len(r.Failures), r.Completeness)
	return err
}

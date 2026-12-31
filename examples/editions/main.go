// 默认离线按公告时点读取合成版本。-online 只查询本人已获权的披露日历。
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
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/finance"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

func main() {
	live := flag.Bool("online", false, "确认已有财报披露日历产品权限，查询单只证券")
	server := flag.Bool("server", false, "本人有权使用的非交互服务器")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	id := model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: "stock", Code: "600000"}
	var err error
	if *live {
		err = calendar(ctx, id, *server)
	} else {
		err = replay(ctx, id)
	}
	cancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, "未取得完整结果，请核对授权、时间和缺失项")
		os.Exit(1)
	}
}

func calendar(ctx context.Context, id model.InstrumentID, server bool) error {
	env := guanchao.Local
	if server {
		env = guanchao.Server | guanchao.Scheduled
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	c, err := quantsonar.NewClient(quantsonar.Config{
		Products: []quantsonar.Product{quantsonar.DisclosureDates}, Transport: tr,
		Token: guanchao.NewTokenSource(guanchao.AccessToken{Value: os.Getenv("QUANTSONAR_API_KEY")}, nil),
	}, guanchao.WithEnvironment(env))
	if err != nil {
		return err
	}
	sel := guanchao.Selection{Source: quantsonar.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	r, err := guanchao.Query(ctx, c, quantsonar.DisclosureDateEndpoint(), sel, quantsonar.DisclosureDateQuery{ID: id})
	var known int
	for _, record := range r.Records {
		if record.Value.Actual != "" {
			known++
		}
	}
	fmt.Printf("日历原报 %d 条，已知实际披露日 %d 条，失败 %d 项，完整性 %s\n", len(r.Records), known, len(r.Failures), r.Completeness)
	return err
}

func replay(ctx context.Context, id model.InstrumentID) error {
	collected, err := model.ParseInstant("2025-06-01T10:00:00+08:00")
	if err != nil {
		return err
	}
	first := finance.Edition{
		Issuer: "example", Stage: finance.Formal, Collected: &collected,
		Report: finance.ReportKey{ID: id, Period: model.DateRange{Start: "2025-01-01", End: "2025-03-31"}, Scope: finance.Consolidated, Currency: model.CurrencyCNY, Standard: "sample"},
		Tables: []finance.Kind{finance.BalanceSheet, finance.IncomeStatement, finance.CashFlowStatement},
		Notice: content.Origin{Publisher: "example", ID: content.ID{Namespace: "reports", Value: "q1", Version: "1"},
			Published: model.Publication{Day: "2025-04-18", Zone: "Asia/Shanghai"}},
	}
	revised := first
	revised.Replaces = first.Notice.ID
	revised.Notice.ID.Version = "2"
	revised.Notice.Published.Day = "2025-05-10"
	for _, day := range []int{9, 11} {
		q := finance.EditionQuery{Issuer: first.Issuer, Report: first.Report, AsOf: time.Date(2025, 5, day, 4, 0, 0, 0, time.UTC)}
		history, err := finance.EditionHistory(ctx, "reports", []finance.Edition{first, revised}, q)
		if err != nil {
			return err
		}
		if len(history.Records) == 0 {
			fmt.Println("尚未披露")
			continue
		}
		v := history.Records[len(history.Records)-1].Value
		fmt.Printf("5 月 %d 日可见版本 %s，已核对 %d 张表\n", day, v.Notice.ID.Version, len(v.Tables))
		for _, kind := range v.Tables {
			filing, err := v.Filing(kind)
			if err != nil {
				return err
			}
			fmt.Println(filing.Kind, filing.Published.Day)
		}
	}
	return nil
}

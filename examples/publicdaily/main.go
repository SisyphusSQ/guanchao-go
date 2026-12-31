// publicdaily 演示免注册直连和独立文件核对。未显式确认用途时不打开文件、不联网。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/moneytree"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/reconcile"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/sh1"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

func main() {
	research := flag.Bool("research", false, "已确认个人非商业研究用途、示例证券身份和使用条件，允许匿名直连")
	path := flag.String("sh1", "", "可选的 2023-06-01 SH1 Day 原始 XLSX 路径，- 表示标准输入")
	flag.Parse()
	if flag.NArg() != 0 || !*research && *path != "" {
		fmt.Fprintln(os.Stderr, "用法 publicdaily [-research [-sh1 文件或-]]")
		os.Exit(2)
	}
	if !*research {
		fmt.Println("未联网。核对 docs/reconciliation.md 的使用条件后，用 -research 直连，可加 -sh1 指定自备文件。")
		return
	}
	if err := run(*path); err != nil {
		fmt.Fprintln(os.Stderr, "未完成核验", err)
		os.Exit(1)
	}
}

func run(path string) error {
	var input io.Reader
	switch path {
	case "":
	case "-":
		input = os.Stdin
	default:
		file, err := os.Open(path)
		if err != nil {
			return errors.New("无法打开指定的 SH1 文件")
		}
		defer file.Close()
		input = file
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	return query(ctx, tr, input)
}

func query(ctx context.Context, tr http.RoundTripper, input io.Reader) error {
	// 此处只使用经独立核实的示例身份与历史开市日，不能从行情是否存在推导开休市。
	const date model.Date = "2023-06-01"
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: "601398"}
	dates := model.DateRange{Start: date, End: date}
	q := stock.DailyRequest{ID: id, Dates: dates, Expected: []model.Date{date}}
	c, err := moneytree.NewClient(moneytree.Config{
		Transport: tr, ConfirmedCNY: []model.InstrumentID{id}, ByDate: input != nil,
	})
	if err != nil {
		return err
	}

	// 先确认本地证据可用，避免文件错误时消耗匿名额度。
	var file stock.DailyResult
	if input != nil {
		if _, err := sh1.Register(c, sh1.Input{Day: date, Format: table.XLSX, Reader: input}); err != nil {
			return err
		}
		sel := guanchao.Selection{Source: sh1.Source, Method: model.MethodFile, Use: admission.PersonalResearch}
		file, err = stock.QueryDaily(ctx, c, sel, q)
		if err != nil {
			return diagnostic(file, err)
		}
	}
	sel := guanchao.Selection{Source: moneytree.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	online, err := stock.QueryDaily(ctx, c, sel, q)
	if err != nil {
		return diagnostic(online, err)
	}
	fmt.Println(online.Result.Meta, id.Code, date, "临时快照", len(online.Result.Records), "重复", len(online.Duplicates))
	if input == nil {
		return nil
	}

	// 常规安排取当时生效的上证发〔2023〕32 号和年度休市通知。
	// 事后复核还对照了交易所年鉴。此处仅描述一个已核日，不提供通用日历。
	const zone = "Asia/Shanghai"
	cal, err := calendar.New(calendar.Info{
		Market: id.Market, Venue: id.Venue, Dates: dates, Zone: zone,
		Source: "sse-schedule", Method: model.MethodCustom, Origin: model.OriginDerived,
	}, []calendar.Day{{
		Date: date, Status: calendar.Open, Version: "sse-2023-32-5714459",
		Published: model.Publication{Day: "2023-02-17", Zone: zone},
	}})
	if err != nil {
		return err
	}
	report, err := reconcile.IndependentDaily(reconcile.Request{
		ID: id, Dates: dates, Calendar: cal, AsOf: time.Now(),
	}, online, file)
	if len(report.Days) > 0 {
		day := report.Days[0]
		fmt.Println(day.Status, day.CalendarVersion, report)
		fmt.Println("在线", day.Online.Version, "原行", report.Online.Rows, "文件", day.File.Version, "原行", report.File.Rows)
		fmt.Println("在线异常", day.Online.Issues, "文件异常", day.File.Issues)
		for _, field := range day.Fields {
			fmt.Println(field.Name, field.Online.Source.Unit, field.File.Source.Unit, field.Verdict)
		}
	}
	return err
}

func diagnostic(out stock.DailyResult, err error) error {
	fmt.Fprintln(os.Stderr, "缺日", len(out.Gaps), "冲突", len(out.Conflicts), "重复", len(out.Duplicates))
	for _, failure := range out.Result.Failures {
		fmt.Fprintln(os.Stderr, failure.Object, failure.Err.Kind)
		var online *moneytree.Location
		if errors.As(failure.Err, &online) {
			fmt.Fprintln(os.Stderr, online)
		}
		var local *sh1.Location
		if errors.As(failure.Err, &local) {
			fmt.Fprintln(os.Stderr, local)
		}
	}
	return err
}

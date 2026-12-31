// 默认用自编四行演示。传入文件时只读本人有权本地研究的科创板盘后成交 XLSX。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/sh2"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

const demo = `688001,2023060115050000,10,10,100,1,2,B,1,103
688001,2023060115050000,10,20,200,1,3,S,3,103
688001,2023060115060000,10,5,50,4,5,N,8,103
688001,2023060115300000,10,1,10,7,9,N,10,103`

func main() {
	path := flag.String("file", "", "获权本机 2023-06-01 FpTradeTick 无表头 XLSX")
	research := flag.Bool("personal-research", false, "本人有权核对所选原件，已确认当日证券身份和币种")
	code := flag.String("code", "688001", "六位证券代码")
	channel := flag.Uint64("channel", 103, "来源通道")
	shares := flag.String("shares-ref", "", "已证实按股报告时填写单位依据编号")
	flag.Parse()
	var input io.Reader = strings.NewReader(demo)
	format := table.CSV
	if *path != "" {
		if !*research {
			log.Fatal("请先确认访问权限")
		}
		file, err := os.Open(*path)
		if err != nil {
			log.Fatal("无法打开所选文件")
		}
		defer file.Close()
		input, format = file, table.XLSX
	} else {
		*shares = "demonstration"
	}
	ctx := context.Background()
	f, err := sh2.Read(ctx, admission.PersonalResearch, sh2.Input{Reader: input, Format: format, Layout: sh2.FpTradeTick, Day: "2023-06-01"})
	if err != nil && !errors.Is(err, model.ErrPartial) {
		log.Fatal(err)
	}
	fmt.Printf("可读成交 %d，坏行 %d\n", f.Counts().Trades, f.Counts().Invalid)
	start := time.Date(2023, 6, 1, 15, 5, 0, 0, time.FixedZone("Asia/Shanghai", 8*3600))
	stream := sh2.Stream{ID: model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: *code}, Channel: *channel}
	cfg := sh2.Config{Stream: stream, Times: model.TimeRange{Start: start, End: start.Add(25*time.Minute + time.Nanosecond)}, Reference: "selected-xlsx", PageSize: 2}
	if *shares != "" {
		cfg.VolumeUnit, cfg.Reference = model.UnitShare, *shares
	}
	client, w, err := f.Client(cfg)
	if err != nil {
		log.Fatal(err)
	}
	sel := guanchao.Selection{Source: sh2.Source, Method: model.MethodFile, Use: admission.PersonalResearch}
	r, err := stock.QueryTradeDetails(ctx, client, sel, w)
	fmt.Printf("所选序列 %d 条，状态 %s，缺额 %d，完整覆盖未经独立核实 %t\n", len(r.Result.Records), r.Result.Completeness, r.Missing.Amount, errors.Is(err, sh2.ErrUnconfirmed))
	for _, f := range r.Result.Failures {
		fmt.Printf("待核 %s，原因 %v\n", f.Object, f.Err)
	}
	if err != nil && !errors.Is(err, model.ErrPartial) {
		log.Fatal(err)
	}
	if cfg.VolumeUnit != "" {
		trades, err := stock.QueryTrades(ctx, client, sel, stock.TradeRequest{EventWindow: w, Grain: stock.TradeGrain{Kind: stock.Tick}})
		if err != nil && !errors.Is(err, model.ErrPartial) {
			log.Fatal(err)
		}
		fmt.Printf("按序号核对 %d 笔，冲突 %d 组，状态 %s\n", len(trades.Result.Records), len(trades.Conflicts), trades.Result.Completeness)
	}
}

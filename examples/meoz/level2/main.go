// 已获权的历史逐笔查询。默认仅在本地校验，不读取密钥。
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
	"github.com/SisyphusSQ/guanchao-go/v2/meoz"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "逐笔请求未完成", model.ErrorKinds(err))
		os.Exit(1)
	}
}
func run() error {
	date := flag.String("day", "2026-12-01", "上海日期，仅可选择已核权益、证券和已发布交易日")
	symbol := flag.String("code", "000001", "已核人民币股票六位原码")
	venue := flag.String("venue", "XSHE", "XSHG、XSHE 或 BJSE")
	original := flag.Bool("original920", false, "换码前已核实的北市原生 920 证券")
	size := flag.Int("size", 1000, "每页条数")
	pages := flag.Int("pages", 1, "已为该日预留的最多请求次数")
	online := flag.Bool("online", false, "确认已获本人服务器历史逐笔授权、数据使用许可及额度，允许发送请求")
	flag.Parse()
	q := meoz.Level2Query{
		StockDayQuery: meoz.StockDayQuery{ID: model.InstrumentID{Market: model.MarketCN, Venue: model.Venue(*venue), Asset: model.AssetStock, Code: *symbol}, Day: model.Date(*date), Original920: *original},
		PageSize:      *size, MaxPages: *pages,
	}
	var key gc.TokenSource
	if *online {
		key = gc.NewTokenSource(gc.AccessToken{Value: os.Getenv("MEOZ_API_KEY")}, nil)
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	c, err := meoz.NewHistoryClient(meoz.HistoryConfig{Transport: tr, Token: key, Products: []meoz.Product{meoz.Level2Trades}}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		return err
	}
	sel := gc.Selection{Source: meoz.Source, Use: admission.PersonalResearch, Method: model.MethodOnline}
	if !*online {
		if err := gc.Check(c, meoz.Level2TradeEndpoint(), sel, q); err != nil {
			return err
		}
		fmt.Println("仅核对历史逐笔请求，未读密钥，未联网")
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	r, err := gc.Query(ctx, c, meoz.Level2TradeEndpoint(), sel, q)
	fmt.Println("来源行", len(r.Records), "读取结果", r.Completeness, "缺口", len(r.Failures), "可能含撤单，未核实际成交或同窗汇总")
	return err
}

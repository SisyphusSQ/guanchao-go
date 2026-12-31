// 默认只检查单券单日配置。不读取密钥，不联网。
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
	online := flag.Bool("online", false, "已核个人服务器、交易监管产品、该证券及单次预算")
	day := flag.String("day", "2025-01-10", "交易日 YYYY-MM-DD")
	flag.Parse()
	if err := run(*online, model.Date(*day)); err != nil {
		fmt.Fprintln(os.Stderr, model.ErrorKinds(err))
		os.Exit(1)
	}
}

func run(online bool, day model.Date) error {
	var token gc.TokenSource
	if online {
		token = gc.NewTokenSource(gc.AccessToken{Value: os.Getenv("MEOZ_API_KEY")}, nil)
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	c, err := meoz.NewMonitorClient(meoz.MonitorConfig{Transport: tr, Token: token}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		return err
	}
	sel := gc.Selection{Source: meoz.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	q := meoz.MonitorQuery{ID: model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000001"}, Day: day}
	if !online {
		if err := gc.Check(c, meoz.MonitorEndpoint(), sel, q); err != nil {
			return err
		}
		fmt.Println("仅核对配置，未验证账户或网络")
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	result, err := gc.Query(ctx, c, meoz.MonitorEndpoint(), sel, q)
	fmt.Println("原报数", len(result.Records), "覆盖", result.Completeness, "缺口", len(result.Failures))
	return err
}

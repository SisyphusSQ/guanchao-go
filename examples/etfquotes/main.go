// 默认只检查产品和标识。仅在完成本人权益和额度核对后显式选择一个产品直连。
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
	as "github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/etf"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	tf "github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

func main() {
	product := flag.String("product", "delayed", "选择 delayed、minute、tickflow 或 close")
	sz := flag.Bool("sz", false, "取深圳 159915，默认上海 510300")
	server := flag.Bool("server", false, "本人服务器")
	online := flag.Bool("online", false, "确认本人权益及剩余额度，允许一次请求")
	flag.Parse()
	q := etf.QuoteRequest{ID: model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetETF, Code: "510300"}, Currency: model.CurrencyCNY}
	if *sz {
		q.ID.Venue, q.ID.Code = model.VenueXSHE, "159915"
	}
	env := gc.Local
	if *server {
		env = gc.Server
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	err := run(ctx, *product, q, env, *online)
	cancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, model.ErrorKinds(err))
		os.Exit(1)
	}
}

func run(ctx context.Context, product string, q etf.QuoteRequest, env gc.Environment, online bool) error {
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	token := func(name string) gc.TokenSource {
		key := ""
		if online {
			key = os.Getenv(name)
		}
		return gc.NewTokenSource(gc.AccessToken{Value: key}, nil)
	}
	s := gc.Selection{Method: model.MethodOnline, Use: admission.PersonalResearch, Source: as.Source}
	var c *gc.Client
	var err error
	switch product {
	case "close":
		s.Source = tf.Source
		day := model.Date("2025-12-31")
		confirmed := map[model.InstrumentID]model.DateRange{q.ID: {Start: day, End: day}}
		c, err = tf.NewETFHistoryClient(tf.ETFHistoryConfig{Transport: tr}, confirmed, gc.WithEnvironment(env))
		if err != nil {
			return err
		}
		request := etf.CloseRequest{ID: q.ID, Days: []model.Date{day}}
		if !online {
			fmt.Println("未联网，检查单日收盘")
			return gc.Check(c, etf.ReportedCloseEndpoint(), s, request)
		}
		r, err := gc.Query(ctx, c, etf.ReportedCloseEndpoint(), s, request)
		if len(r.Records) > 0 {
			fmt.Println("已结束日线", r.Completeness, r.Records[0].Value.Day, r.Records[0].Value.Status)
		}
		return err
	case "delayed":
		c, err = as.NewClient(as.Config{Transport: tr, Products: []as.Product{as.ETFQuote}}, gc.WithEnvironment(env))
	case "minute":
		c, err = as.NewAccountClient(as.AccountConfig{Token: token("ASHAREAPI_KEY"), Transport: tr, Products: []as.Product{as.ETFMinute}}, gc.WithEnvironment(env))
	case "tickflow":
		s.Source = tf.Source
		c, err = tf.NewETFQuoteClient(tf.ETFQuoteConfig{Token: token("TICKFLOW_API_KEY"), Transport: tr, ConfirmedCNY: []model.InstrumentID{q.ID}}, gc.WithEnvironment(env))
	default:
		return model.ErrInvalidRequest
	}
	if err != nil {
		return err
	}
	if product == "minute" {
		query := as.ETFMinuteQuery{QuoteRequest: q, Days: 1}
		if !online {
			fmt.Println("未联网，检查当日分时")
			return gc.Check(c, as.ETFMinuteEndpoint(), s, query)
		}
		r, err := gc.Query(ctx, c, as.ETFMinuteEndpoint(), s, query)
		if len(r.Records) > 0 {
			fmt.Println("分时", r.Completeness, len(r.Records), len(r.Failures), "首行含业务日", r.Records[0].Value.Date != "")
		}
		return err
	}
	if !online {
		fmt.Println("未联网，检查场内报价", s.Source)
		return gc.Check(c, etf.ReportedQuoteEndpoint(), s, q)
	}
	r, err := gc.Query(ctx, c, etf.ReportedQuoteEndpoint(), s, q)
	if len(r.Records) > 0 {
		v := r.Records[0].Value
		fmt.Println("报价", r.Completeness, len(r.Failures), "含来源时刻", v.At != nil, "明示停牌", v.Session == "halted", "已知量单位", v.Fields.Volume != nil && v.Fields.Volume.Unit != "")
	}
	return err
}

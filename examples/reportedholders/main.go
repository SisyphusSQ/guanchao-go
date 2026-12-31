// 默认打印产品和查询区间。只在 -online 模式读取相应账户的凭据。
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
	lx "github.com/SisyphusSQ/guanchao-go/v2/lixinger"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	qs "github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

func main() {
	online := flag.Bool("online", false, "本人已获本产品及运行环境权限，确认单次剩余额度")
	server := flag.Bool("server", false, "在本人有权使用的服务器运行")
	product := flag.String("product", "major", "major 前十大，free 流通榜，persons 人数，accounts 户数")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	err := run(ctx, *online, *server, *product)
	cancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, model.ErrorKinds(err))
		os.Exit(1)
	}
}

func run(ctx context.Context, online, server bool, product string) error {
	q := lx.Query{ID: model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000950"}, Dates: model.DateRange{Start: "2022-06-30", End: "2022-06-30"}, Limit: 30}
	env := gc.Local
	if server {
		env = gc.Server
	}
	p := map[string]lx.Product{"major": lx.MajorityShareholders, "free": lx.UnrestrictedShareholders, "persons": lx.ShareholderNumbers}[product]
	if p == "" && product != "accounts" {
		return model.ErrInvalidRequest
	}
	if !online {
		fmt.Println("未联网", product, q.ID.Code, q.Dates)
		return nil
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	s := gc.Selection{Source: lx.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	if product == "accounts" {
		s.Source = qs.Source
		c, err := qs.NewClient(qs.Config{Products: []qs.Product{qs.HolderCounts}, Transport: tr, Token: gc.NewTokenSource(gc.AccessToken{Value: os.Getenv("QUANTSONAR_API_KEY")}, nil)}, gc.WithEnvironment(env))
		if err != nil {
			return err
		}
		r, err := gc.Query(ctx, c, qs.HolderCountEndpoint(), s, qs.HolderQuery{ID: q.ID, End: q.Dates.End})
		for _, row := range r.Records {
			fmt.Println("户数与半年报一致", row.Value.Count == 50651, "具有公告日", row.Value.Announced != "")
		}
		return err
	}
	c, err := lx.NewClient(lx.Config{Products: []lx.Product{p}, Transport: tr, Token: gc.NewTokenSource(gc.AccessToken{Value: os.Getenv("LIXINGER_TOKEN")}, nil), Windows: []gc.HTTPWindow{{Requests: 1, Period: 24 * time.Hour}}}, gc.WithEnvironment(env))
	if err != nil {
		return err
	}
	if p == lx.ShareholderNumbers {
		r, err := gc.Query(ctx, c, lx.ShareholderNumberEndpoint(), s, q)
		if len(r.Records) > 0 {
			fmt.Println("人数记录", r.Completeness, len(r.Records))
		}
		return err
	}
	ep := lx.MajorityShareholderEndpoint()
	if p == lx.UnrestrictedShareholders {
		ep = lx.UnrestrictedShareholderEndpoint()
	}
	r, err := gc.Query(ctx, c, ep, s, q)
	known := 0
	for _, row := range r.Records {
		v := row.Value
		if v.Announced != "" && v.Ratio != nil && v.Denominator != nil {
			known++
		}
	}
	if len(r.Records) > 0 {
		fmt.Println("名单记录", r.Completeness, len(r.Records), "含公告日、比例和分母", known)
	}
	return err
}

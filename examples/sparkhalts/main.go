// 默认离线核对单券、一页和查询区间，不读取任何 Key。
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
	"github.com/SisyphusSQ/guanchao-go/v2/sparkdata"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, model.ErrorKinds(err))
		os.Exit(1)
	}
}

func run() error {
	venue := flag.String("venue", "XSHG", "当期场所 XSHG、XSHE、BJSE")
	code := flag.String("code", "688981", "当期已确认的证券代码")
	start := flag.String("start", "2025-09-01", "查询起日")
	end := flag.String("end", "2025-09-09", "查询止日")
	original := flag.Bool("original920", false, "已确认北市原生 920")
	online := flag.Bool("online", false, "本人已核准产品、订阅、个人服务器、身份和单次预算")
	flag.Parse()
	q := sparkdata.HaltQuery{
		ID:    model.InstrumentID{Market: "CN", Venue: model.Venue(*venue), Asset: "stock", Code: *code},
		Dates: model.DateRange{Start: model.Date(*start), End: model.Date(*end)},
		Page:  1, Size: 5, Original920: *original,
	}
	var token gc.TokenSource
	if *online {
		token = gc.NewTokenSource(gc.AccessToken{Value: os.Getenv("SPARKDATA_API_KEY")}, nil)
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	c, err := sparkdata.NewHaltClient(sparkdata.Config{Transport: tr, Token: token, Windows: []gc.HTTPWindow{{Requests: 1, Period: 24 * time.Hour}}}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		return err
	}
	sel := gc.Selection{Source: sparkdata.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	if !*online {
		if err := gc.Check(c, sparkdata.HaltEndpoint(), sel, q); err != nil {
			return err
		}
		fmt.Println("已核对单券停复牌请求，未访问服务")
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r, err := gc.Query(ctx, c, sparkdata.HaltEndpoint(), sel, q)
	var reasons, dates int
	for _, rec := range r.Records {
		if rec.Value.Reason != nil {
			reasons++
		}
		if rec.Value.Halted != "" && rec.Value.Resumed != "" {
			dates++
		}
	}
	fmt.Println("原报数", len(r.Records), "含事由", reasons, "两日均有", dates, "状态", r.Completeness, "缺口", len(r.Failures))
	return err
}

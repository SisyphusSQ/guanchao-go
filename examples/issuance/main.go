// 默认展示查询范围，只有已获权的使用者才能选择在线查询。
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
	online := flag.Bool("online", false, "本人已核准增发产品、用途及请求预算")
	server := flag.Bool("server", false, "本人已核准使用个人服务器")
	flag.Parse()
	q := sparkdata.IssuanceQuery{ID: model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "301162"}, Page: 1, Size: 10}
	if !*online {
		fmt.Println("未联网", q.ID.Code, "查询增发首页，按发行人上市确认核对 2025-07-30")
		return
	}
	env := gc.Local
	if *server {
		env = gc.Server | gc.Scheduled
	}
	if err := run(q, env); err != nil {
		fmt.Fprintln(os.Stderr, model.ErrorKinds(err))
		os.Exit(1)
	}
}

func run(q sparkdata.IssuanceQuery, env gc.Environment) error {
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	cfg := sparkdata.Config{Transport: tr, Token: gc.NewTokenSource(gc.AccessToken{Value: os.Getenv("SPARKDATA_API_KEY")}, nil), Windows: []gc.HTTPWindow{{Requests: 1, Period: 24 * time.Hour}}}
	c, err := sparkdata.NewClient(cfg, gc.WithEnvironment(env))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	sel := gc.Selection{Source: sparkdata.Source, Use: admission.PersonalResearch, Method: model.MethodOnline}
	r, err := gc.Query(ctx, c, sparkdata.IssuanceEndpoint(), sel, q)
	matches := 0
	for _, row := range r.Records {
		if row.Value.Listed == "2025-07-30" {
			matches++
		}
	}
	fmt.Println(r.Completeness, "原报", len(r.Records), "与公告上市日一致", matches, "待核", len(r.Failures))
	return err
}

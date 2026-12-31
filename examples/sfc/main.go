// 只输出版权、接收时间、条数和状态。默认不联网，不记录通函标题或正文。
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
	"github.com/SisyphusSQ/guanchao-go/v2/sfc"
)

func main() {
	online := flag.Bool("online", false, "单次读取香港证监会繁体通函 RSS")
	terms := flag.Bool("terms-confirmed", false, "本人已确认网站条款、运行环境和私人阅览用途，保留版权通知")
	since := flag.String("since", "", "可选的带偏移 RFC3339 起始时刻，包含边界")
	flag.Parse()
	var start time.Time
	if *since != "" {
		t, err := model.ParseInstant(*since)
		if err != nil {
			fmt.Fprintln(os.Stderr, "起始时刻不合法")
			os.Exit(2)
		}
		start = t.Time()
	}
	fmt.Println(sfc.Copyright)
	if !*online {
		fmt.Println("未联网。请先阅读 docs/sources/sfc.md 并确认本人使用条件。")
		return
	}
	c, err := sfc.NewClient(sfc.Config{TermsConfirmed: *terms, Transport: http.DefaultTransport}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		fmt.Fprintln(os.Stderr, "未发送", model.ErrorKinds(err))
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	sel := gc.Selection{Source: sfc.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	r, err := gc.Query(ctx, c, sfc.CircularEndpoint(), sel, sfc.Query{})
	n := 0
	for _, row := range r.Records {
		if !row.Value.Published.Time().Before(start) {
			n++
		}
	}
	fmt.Println("接收时刻", r.Meta.Collected, "当期条数", len(r.Records), "起始时刻起", n, "状态", r.Completeness)
	if err != nil {
		fmt.Fprintln(os.Stderr, "未完整取得", model.ErrorKinds(err))
		os.Exit(1)
	}
}

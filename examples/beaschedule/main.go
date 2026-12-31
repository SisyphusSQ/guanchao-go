// 默认只核对参数和准入。-online 读取一次美国经济分析局公开日程，不取数据正文。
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
	"github.com/SisyphusSQ/guanchao-go/v2/bea"
	"github.com/SisyphusSQ/guanchao-go/v2/macro"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, model.ErrorKinds(err))
		os.Exit(1)
	}
}

func run() error {
	online := flag.Bool("online", false, "低频读取一次官方订阅")
	server := flag.Bool("server", false, "在本人服务器运行")
	zone := flag.String("zone", "Asia/Shanghai", "展示时区")
	flag.Parse()
	env := gc.Local
	if *server {
		env = gc.Server
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	c, err := bea.NewClient(bea.Config{Transport: tr}, gc.WithEnvironment(env))
	if err != nil {
		return err
	}
	q := bea.ScheduleQuery{Zone: *zone}
	sel := gc.Selection{Source: bea.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	if !*online {
		if err = gc.Check(c, bea.ScheduleEndpoint(), sel, q); err != nil {
			return err
		}
		fmt.Println("未联网，美国经济分析局日程", q.Zone)
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r, err := gc.Query(ctx, c, bea.ScheduleEndpoint(), sel, q)
	fmt.Println("来源 U.S. Bureau of Economic Analysis", r.Completeness, "计划", len(r.Records), "缺口", len(r.Failures))
	if r.Meta.Collected != nil {
		for _, row := range r.Records {
			event := row.Value
			if event.Status == macro.Scheduled && event.LocalTime != nil && event.LocalTime.After(r.Meta.Collected.Time()) {
				fmt.Println("下一项有明确时刻的计划", q.Zone, event.LocalTime.Format(time.RFC3339), event.Summary)
				break
			}
		}
	}
	return err
}

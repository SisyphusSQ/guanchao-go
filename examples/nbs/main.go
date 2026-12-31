// 显式给出 -online 时，按本人研究用途低频读取一次国家统计局网站数据发布 RSS。
// 不保存响应，不请求条目链接。
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/nbs"
)

func run(ctx context.Context, displayZone string, online bool) error {
	transport := &http.Transport{}
	defer transport.CloseIdleConnections()
	c, err := nbs.NewClient(nbs.Config{Transport: transport}, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		return err
	}
	selection := guanchao.Selection{Source: nbs.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	q := nbs.ReleaseQuery{Zone: displayZone}
	ep := nbs.ReleaseEndpoint()
	if err := guanchao.Check(c, ep, selection, q); err != nil {
		return err
	}
	if !online {
		fmt.Println("准入和时区已核对，尚未联网")
		return nil
	}
	r, err := guanchao.Query(ctx, c, ep, selection, q)
	fmt.Printf("引自国家统计局网站 www.stats.gov.cn 采集=%v 状态=%s 条目=%d 失败=%d\n", r.Meta.Collected, r.Completeness, len(r.Records), len(r.Failures))
	for _, row := range r.Records {
		v := row.Value
		fmt.Printf("%s %s 统计期=%s..%s 发布日=%s %s %s 可能日期=%s..%s\n", v.ID, v.Kind, v.Period.Start, v.Period.End, v.Published.Day, v.Published.Zone, v.Zone, v.LocalDates.Start, v.LocalDates.End)
	}
	return err
}

func main() {
	online := flag.Bool("online", false, "已核对本人用途和频率，同意在线订阅一次")
	zone := flag.String("zone", "America/New_York", "显示时区")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := run(ctx, *zone, *online); err != nil {
		log.Fatal(err)
	}
}

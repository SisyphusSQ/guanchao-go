// 按本人研究用途订阅一次全国经济指标，保留统计期和公告日。默认不联网。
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

func run(ctx context.Context, online bool, cutoff string) error {
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	client, err := nbs.NewClient(nbs.Config{Transport: tr}, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		return err
	}
	selection := guanchao.Selection{Source: nbs.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	q := nbs.IndicatorQuery{Latest: cutoff == ""}
	if cutoff != "" {
		q.AsOf, err = time.Parse(time.RFC3339, cutoff)
		if err != nil {
			return model.ErrInvalidRequest
		}
	}
	for _, s := range []nbs.Series{nbs.CPIYoY, nbs.CPIMoM, nbs.PPIYoY, nbs.PPIMoM, nbs.ManufacturingPMI, nbs.NonManufacturingPMI} {
		q.Points = append(q.Points, nbs.Point{Series: s, End: "2026-11-30"})
	}
	for _, s := range []nbs.Series{nbs.GDPCurrent, nbs.GDPYoY} {
		q.Points = append(q.Points, nbs.Point{Series: s, End: "2025-12-31"})
	}
	ep := nbs.IndicatorEndpoint()
	if err := guanchao.Check(client, ep, selection, q); err != nil {
		return err
	}
	if !online {
		fmt.Println("用途和统计期已核对，尚未联网")
		return nil
	}
	r, err := guanchao.Query(ctx, client, ep, selection, q)
	fmt.Printf("引自国家统计局网站 www.stats.gov.cn 采集=%v 状态=%s\n", r.Meta.Collected, r.Completeness)
	for _, row := range r.Records {
		x := row.Value
		fmt.Printf("%s %s..%s %s %s %s\n", x.Definition.Series, x.Period.Start, x.Period.End, x.Definition.Base, x.Definition.Measure, x.Definition.Seasonal)
		for _, v := range append(x.Earlier, x.Selected) {
			fmt.Printf("  %s %s %s %s %s %s %s\n", v.ID, v.Kind, v.Published.Day, v.Published.Zone, v.Value.Number, v.Value.Unit, v.Value.Currency)
		}
	}
	for _, f := range r.Failures {
		fmt.Printf("缺口 %s %v %v\n", f.Object, f.Coverage.Dates, f.Err)
	}
	return err
}

func main() {
	online := flag.Bool("online", false, "已核对本人用途、频率，在线订阅一次")
	cutoff := flag.String("asof", "", "RFC3339 公告截点，默认读取当前最新")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := run(ctx, *online, *cutoff); err != nil {
		log.Fatal(err)
	}
}

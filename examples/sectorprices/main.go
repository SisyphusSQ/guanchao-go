// 本例默认只做本地请求检查。-online 仅发出所选产品的一次请求。
// minute 需要标准版或以上分时权益，按返回条数计费。不要在未核算预算时启用。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	a "github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	qs "github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

func main() {
	product := flag.String("product", "quote", "quote 延迟快照，daily 历史日线，minute 付费分时，concept PRO 单日指标")
	code := flag.String("code", "", "该来源的板块代码")
	days := flag.String("dates", "2026-12-28,2026-12-29,2026-12-30", "日线应有交易日，用逗号分隔")
	window := flag.Int("window", 1, "分时 1 或 5，按返回条数计费")
	day := flag.String("day", "2026-12-30", "概念原报所属交易日")
	online := flag.Bool("online", false, "已确认产品权限、代码及费用，访问一次所选来源")
	server := flag.Bool("server", false, "本人控制的个人服务器")
	flag.Parse()
	env := gc.Local
	if *server {
		env = gc.Server
	}
	tr := &http.Transport{DisableKeepAlives: true}
	defer tr.CloseIdleConnections()
	token := func(name string) gc.TokenSource {
		var v string
		if *online {
			v = os.Getenv(name)
		}
		return gc.NewTokenSource(gc.AccessToken{Value: v}, nil)
	}
	if *product == "concept" {
		if *code == "" {
			*code = "BK0425.DC"
		}
		c, err := qs.NewClient(qs.Config{Transport: tr, Products: []qs.Product{qs.Concepts}, Token: token("QUANTSONAR_API_KEY")}, gc.WithEnvironment(env))
		if err != nil {
			log.Fatal(err)
		}
		run(c, qs.Source, qs.ConceptMetricsEndpoint(), qs.ConceptQuery{Code: *code, Day: model.Date(*day)}, *online)
		return
	}
	if *code == "" {
		*code = "pt01801085"
	}
	if *product == "minute" {
		c, err := a.NewAccountClient(a.AccountConfig{Transport: tr, Products: []a.Product{a.SectorMinute}, Token: token("ASHAREAPI_KEY")}, gc.WithEnvironment(env))
		if err != nil {
			log.Fatal(err)
		}
		run(c, a.Source, a.SectorMinuteEndpoint(), a.SectorMinuteQuery{Code: *code, Days: *window}, *online)
		return
	}
	c, err := a.NewClient(a.Config{Transport: tr, Products: []a.Product{a.SectorDaily, a.SectorQuote}}, gc.WithEnvironment(env))
	if err != nil {
		log.Fatal(err)
	}
	switch *product {
	case "quote":
		run(c, a.Source, a.SectorQuoteEndpoint(), *code, *online)
	case "daily":
		q := a.SectorDays{Code: *code}
		for _, d := range strings.Split(*days, ",") {
			q.Days = append(q.Days, model.Date(d))
		}
		run(c, a.Source, a.SectorDailyEndpoint(), q, *online)
	default:
		log.Fatal("未知产品")
	}
}

func run[Q, T any](c *gc.Client, source string, ep *gc.Endpoint[Q, T], q Q, online bool) {
	sel := gc.Selection{Source: source, Use: admission.PersonalResearch, Method: model.MethodOnline}
	if err := gc.Check(c, ep, sel, q); err != nil {
		log.Fatal(err)
	}
	if !online {
		fmt.Println("请求检查完成，未读取凭据或访问服务")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 70*time.Second)
	defer cancel()
	r, err := gc.Query(ctx, c, ep, sel, q)
	if err != nil && r.Completeness == "" {
		log.Fatal(err)
	}
	fmt.Printf("来源 %s，取得 %v，记录 %d，状态 %s，缺口 %d\n", source, r.Meta.Collected, len(r.Records), r.Completeness, len(r.Failures))
	if errors.Is(err, model.ErrTimeUncertain) {
		fmt.Println("缺少业务日或精确时刻，不能与其他行情对时")
	}
	if errors.Is(err, a.ErrSectorBasis) || errors.Is(err, qs.ErrConceptBasis) {
		fmt.Println("分类版本、涨跌基准等须单独核对")
	}
	if err != nil {
		log.Fatal(err)
	}
}

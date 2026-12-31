// 默认离线检查查询范围。只有已取得对应产品和运行环境许可的本人才能选 -online。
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
	"github.com/SisyphusSQ/guanchao-go/v2/top369"
)

func main() {
	online := flag.Bool("online", false, "本人已核准交易日数据、对应产品权益和一次额度")
	concept := flag.Bool("concept", false, "改查同日概念截面")
	server := flag.Bool("server", false, "本人获准使用个人服务器")
	flag.Parse()
	env := gc.Local
	if *server {
		env = gc.Server | gc.Scheduled
	}
	if err := run(*online, *concept, env); err != nil {
		fmt.Fprintln(os.Stderr, model.ErrorKinds(err))
		os.Exit(1)
	}
}

func run(online, concept bool, env gc.Environment) error {
	q := top369.FlowQuery{Day: "2025-12-31", System: top369.THSIndustry, Code: "881101"}
	p, ep := top369.IndustryFlows, top369.IndustryFlowEndpoint()
	if concept {
		q.System, q.Code = top369.EMConcept, ""
		p, ep = top369.ConceptFlows, top369.ConceptFlowEndpoint()
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	cfg := top369.Config{Products: []top369.Product{p}, Transport: tr, Windows: []gc.HTTPWindow{{Requests: 1, Period: 24 * time.Hour}}}
	if online {
		cfg.Token = gc.NewTokenSource(gc.AccessToken{Value: os.Getenv("TOP369_API_KEY")}, nil)
	}
	c, err := top369.NewClient(cfg, gc.WithEnvironment(env))
	if err != nil {
		return err
	}
	sel := gc.Selection{Source: top369.Source, Use: admission.PersonalResearch, Method: model.MethodOnline}
	if !online {
		if err := gc.Check(c, ep, sel, q); err != nil {
			return err
		}
		fmt.Println("离线核对查询范围", q.System, q.Code, q.Day)
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r, err := gc.Query(ctx, c, ep, sel, q)
	compared, different := 0, 0
	for _, row := range r.Records {
		if d := row.Value.Difference; d != nil {
			compared++
			if d.Sign() != 0 {
				different++
			}
		}
	}
	fmt.Println("覆盖", r.Completeness, "行数", len(r.Records), "可复算", compared, "差额不为零", different, "待核", len(r.Failures))
	return err
}

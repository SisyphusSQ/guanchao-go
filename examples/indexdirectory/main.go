// 本例默认不联网。只有明确确认用途才请求当前目录与详情，不保存来源名录。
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
	"github.com/SisyphusSQ/guanchao-go/v2/index"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

func main() {
	confirm := flag.Bool("personal-research", false, "确认本人非商业研究用途，访问 TickFlow 匿名目录和详情，最多两次请求")
	raw := flag.String("id", "CN:XSHG:index:000300", "完整场所指数标识")
	flag.Parse()
	if !*confirm {
		flag.Usage()
		return
	}
	id, err := model.ParseInstrumentID(*raw)
	if err != nil {
		log.Fatal("请提供完整指数标识")
	}
	if err := run(id); err != nil {
		log.Fatal(err)
	}
}

func run(id model.InstrumentID) error {
	tr := &http.Transport{DisableKeepAlives: true}
	defer tr.CloseIdleConnections()
	c, err := tickflow.NewIndexClient(tickflow.IndexConfig{Transport: tr})
	if err != nil {
		return err
	}
	sel := guanchao.Selection{Source: tickflow.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	if err := guanchao.Check(c, index.DetailEndpoint(), sel, id); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	list, err := guanchao.Query(ctx, c, index.ListEndpoint(), sel, id.Venue)
	fmt.Printf("%s 场所 %s，状态 %s，记录 %d，缺口 %d，取得 %v\n", list.Meta.Source, id.Venue, list.Completeness, len(list.Records), len(list.Failures), list.Meta.Collected)
	if err != nil {
		return err
	}
	for _, row := range list.Records {
		if row.Value.ID != id {
			continue
		}
		detail, err := guanchao.Query(ctx, c, index.DetailEndpoint(), sel, id)
		if err != nil {
			return err
		}
		if len(detail.Records) != 1 || detail.Records[0].Value != row.Value {
			return model.ErrData
		}
		fmt.Println("两次取得的当前资料一致，发布方和历史别名需另核")
		return nil
	}
	return model.ErrNotCovered
}

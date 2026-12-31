// 本例只打印传输摘要、计数及核对结果。显式选择来源并确认用途后才会访问真实服务。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/moneytree"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

func main() {
	source := flag.String("source", "", "选择 moneytree 或 tickflow")
	research := flag.Bool("personal-research", false, "本人已确认有权用于非商业研究，同意消耗匿名请求额度")
	scheduled := flag.Bool("scheduled", false, "按本人控制的服务器定时任务核对准入")
	code := flag.String("id", "CN:XSHE:stock:000001", "需要核对的完整股票身份")
	flag.Parse()
	if *source == "" || !*research {
		flag.Usage()
		return
	}
	id, err := model.ParseInstrumentID(*code)
	if err != nil {
		log.Fatal("请核对证券身份")
	}
	env := guanchao.Local
	if *scheduled {
		env = guanchao.Server | guanchao.Scheduled
	}
	if err := run(*source, id, env); err != nil {
		log.Fatal(err)
	}
}

func run(source string, id model.InstrumentID, env guanchao.Environment) error {
	transport := &http.Transport{DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	cfg := security.StockListConfig{
		Transport: transport,
		Diagnose: func(d guanchao.HTTPDiagnostic) {
			log.Print(d)
		},
	}
	var client *guanchao.Client
	var err error
	switch source {
	case moneytree.Source:
		client, err = moneytree.NewDirectoryClient(cfg, guanchao.WithEnvironment(env))
	case tickflow.Source:
		client, err = tickflow.NewDirectoryClient(cfg, guanchao.WithEnvironment(env))
	default:
		return model.ErrUnsupported
	}
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	sel := guanchao.Selection{Source: source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	if source == tickflow.Source {
		if err := guanchao.Check(client, security.StockDetailEndpoint(), sel, id); err != nil {
			return err
		}
	}
	out, err := guanchao.Query(ctx, client, security.StockListEndpoint(), sel, security.StockListRequest{})
	counts := make(map[model.Venue]int)
	for _, row := range out.Records {
		counts[row.Value.ID.Venue]++
	}
	fmt.Printf("来源 %s，状态 %s，沪 %d，深 %d，北 %d，缺口 %d\n",
		source, out.Completeness, counts[model.VenueXSHG], counts[model.VenueXSHE], counts[model.VenueBJSE], len(out.Failures))
	if err != nil {
		if len(out.Failures) != 1 || !errors.Is(err, security.ErrUnverifiedStockCount) {
			return err
		}
		fmt.Println("来源未报总数，保留部分结果，仅核对此次取得的单券资料。")
	}
	item, err := security.FindStock(out, id)
	if err != nil {
		return err
	}
	p := item.Value
	fmt.Printf("单券命中，名称已报 %t，币种已报 %t，上市状态已报 %t，观察日已报 %t\n",
		p.Name != "", p.Currency != "", p.Listing != "", p.ObservedOn != "")
	if source == tickflow.Source {
		detail, err := guanchao.Query(ctx, client, security.StockDetailEndpoint(), sel, id)
		if err != nil {
			return err
		}
		if len(detail.Records) != 1 || detail.Records[0].Value != p {
			return model.ErrData
		}
		fmt.Println("单券接口与目录一致。")
	}
	return nil
}

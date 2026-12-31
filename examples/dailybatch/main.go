// 本例显式选择来源并确认用途和证券后，查询两天的未复权记录。只打印状态和计数。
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
	"github.com/SisyphusSQ/guanchao-go/v2/moneytree"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

func main() {
	source := flag.String("source", "", "选择 moneytree 或 tickflow")
	confirmed := flag.Bool("personal-research", false, "本人有权用于非商业研究，已核实示例证券、人民币币种及应报日期，同意消耗匿名额度")
	scheduled := flag.Bool("scheduled", false, "在本人控制的个人服务器上定时运行")
	flag.Parse()
	if *source == "" || !*confirmed {
		flag.Usage()
		return
	}
	env := guanchao.Local
	if *scheduled {
		env = guanchao.Server | guanchao.Scheduled
	}
	if err := run(*source, env); err != nil {
		log.Fatal(err)
	}
}

func run(source string, env guanchao.Environment) error {
	ids := []model.InstrumentID{
		{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: "600000"},
		{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000001"},
	}
	tr := &http.Transport{DisableKeepAlives: true}
	defer tr.CloseIdleConnections()
	var c *guanchao.Client
	var err error
	switch source {
	case moneytree.Source:
		ids = append(ids, model.InstrumentID{Market: model.MarketCN, Venue: model.VenueBJSE, Asset: model.AssetStock, Code: "920000"})
		c, err = moneytree.NewClient(moneytree.Config{Transport: tr, ConfirmedCNY: ids, ByDate: true}, guanchao.WithEnvironment(env))
	case tickflow.Source:
		c, err = tickflow.NewClient(tickflow.Config{Transport: tr, ConfirmedCNY: ids}, guanchao.WithEnvironment(env))
	default:
		return model.ErrUnsupported
	}
	if err != nil {
		return err
	}

	// 三只样本均已独立核对这两天应有记录。换标的时须逐只重新确定。
	q := stock.DailyRequest{ID: ids[0], Dates: model.DateRange{Start: "2025-10-09", End: "2025-10-10"},
		Expected: []model.Date{"2025-10-09", "2025-10-10"}}
	parts := []stock.DailyRequest{q}
	if source == moneytree.Source {
		// 同日多只证券连续查询，共用一份截面。TickFlow 可以按证券一次取完两天。
		parts, err = stock.SplitDaily(q, "2025-10-10")
		if err != nil {
			return err
		}
	}
	var batch []stock.DailyRequest
	for _, part := range parts {
		for _, id := range ids {
			part.ID = id
			batch = append(batch, part)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	sel := guanchao.Selection{Source: source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	items, err := stock.QueryDailyBatch(ctx, c, sel, batch)
	for i, item := range items {
		r := item.Daily.Result
		pending := 0
		for _, rec := range r.Records {
			if rec.Value.Status == stock.Provisional {
				pending++
			}
		}
		fmt.Printf("第%d项 %s 已跳过=%t 记录=%d 未定稿=%d 缺日=%d 失败=%d 错误=%v\n",
			i+1, r.Completeness, item.Skipped, len(r.Records), pending, len(item.Daily.Gaps), len(r.Failures), item.Err)
	}
	return err
}

// publictrades 读一只股票在公开教材中的历史明细。默认不联网，不输出原始行情。
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/ddbsample"
)

func main() {
	research := flag.Bool("research", false, "已确认本人有权出于非商业学习目的直连公开教材，读取一只股票的历史样本")
	symbol := flag.String("symbol", "000001.SZ", "000001.SZ 或 600519.SH")
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	if !*research {
		fmt.Println("未联网。核对 docs/stock-intraday.md 中的样本和使用条件后，显式指定 -research 和 -symbol。")
		return
	}
	if err := run(context.Background(), *symbol); err != nil {
		fmt.Fprintln(os.Stderr, "分笔读取未完成", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, symbol string) error {
	id := model.InstrumentID{Market: model.MarketCN, Asset: model.AssetStock}
	switch symbol {
	case "000001.SZ":
		id.Code, id.Venue = "000001", model.VenueXSHE
	case "600519.SH":
		id.Code, id.Venue = "600519", model.VenueXSHG
	default:
		return model.ErrUnsupported
	}
	client, err := ddbsample.NewClient()
	if err != nil {
		return err
	}
	sel := guanchao.Selection{Source: ddbsample.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	out, err := stock.QueryTradeDetails(ctx, client, sel, ddbsample.Window(id))
	if err != nil {
		return err
	}
	seen := make(map[string]bool)
	for _, r := range out.Result.Records {
		seen[r.Value.At.String()] = true
	}
	m := out.Missing
	fmt.Printf("%s %s %s 历史教材 %d 行，%d 个时刻，读取状态 %s\n", symbol, out.Window.Day, out.Window.Version, len(out.Result.Records), len(seen), out.Result.Completeness)
	fmt.Printf("缺源序号 %d 行，缺笔数 %d 行，粒度未知 %d 行，方向含义未知 %d 行\n", m.Sequence, m.Count, m.Grain, m.Direction)
	fmt.Printf("缺价 %d 行，缺量 %d 行，缺额 %d 行，市场覆盖已验证 %t，独立汇总已核对 %t\n", m.Price, m.Volume, m.Amount, out.CoverageVerified, out.SummaryChecked)
	return nil
}

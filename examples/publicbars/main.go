// publicbars 核对同源原生周月线和日线合成值。进行中的周期只查截止日前的日线。默认不联网。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar/cn"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

// 应报日数和末笔标签按深交所休市通知独立核对，见 docs/stock-periods.md。
type sample struct {
	period  stock.Period
	window  model.DateRange
	last    model.Date
	days    int
	running bool
}

func main() {
	research := flag.Bool("research", false, "已确认本人非商业研究用途、示例证券身份与免费服务条件，允许匿名直连")
	scheduled := flag.Bool("scheduled", false, "运行于本人控制的个人服务器定时任务")
	name := flag.String("sample", "month", "month 春节月、year-end 跨年周、spring 春节短周、running 截至周三开盘前")
	flag.Parse()
	samples := map[string]sample{
		"month":    {stock.Month, model.DateRange{Start: "2024-02-01", End: "2024-02-29"}, "2024-02-29", 15, false},
		"year-end": {stock.Week, model.DateRange{Start: "2024-12-30", End: "2025-01-05"}, "2025-01-03", 4, false},
		"spring":   {stock.Week, model.DateRange{Start: "2025-01-27", End: "2025-02-02"}, "2025-01-27", 1, false},
		"running":  {stock.Week, model.DateRange{Start: "2025-01-06", End: "2025-01-12"}, "2025-01-07", 2, true},
	}
	s, ok := samples[*name]
	if flag.NArg() != 0 || !ok {
		flag.Usage()
		os.Exit(2)
	}
	if !*research {
		fmt.Println("未联网。核对 docs/stock-periods.md 的使用条件后，指定 -research 和 -sample。")
		return
	}
	env := guanchao.Local
	if *scheduled {
		env = guanchao.Server | guanchao.Scheduled
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	tr := &http.Transport{}
	err := compare(ctx, tr, env, s)
	tr.CloseIdleConnections()
	cancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, "未完成周期核对", err)
		os.Exit(1)
	}
}

func compare(ctx context.Context, tr http.RoundTripper, env guanchao.Environment, s sample) error {
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000001"}
	cal, err := cn.Plan(id.Venue)
	if err != nil {
		return err
	}
	c, err := tickflow.NewClient(tickflow.Config{Transport: tr, ConfirmedCNY: []model.InstrumentID{id}}, guanchao.WithEnvironment(env))
	if err != nil {
		return err
	}
	sel := guanchao.Selection{Source: tickflow.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	q := stock.BarRequest{ID: id, Period: s.period, Dates: s.window, Calendar: cal, AsOf: time.Now()}
	if s.running {
		// 上海时间 1 月 8 日 08:00。仅按前两天历史日线回算，不证明当时已取得当前版本。
		q.AsOf = time.Date(2025, 1, 8, 0, 0, 0, 0, time.UTC)
		q.Dates.End = s.last
	}
	derived, err := stock.Aggregate(ctx, c, sel, q, stock.Day)
	if err != nil {
		return fmt.Errorf("按日合成: %w", err)
	}
	b, err := oneBar(derived, s, s.days)
	if err != nil {
		return err
	}
	fmt.Println(id.Code, b.Window.Dates, b.Date, derived.Result.Meta.Origin, b.Status, "交易日数", b.Count, "进行中", b.InProgress)
	if s.running {
		return nil
	}
	native, err := stock.QueryBars(ctx, c, sel, q)
	if err != nil {
		return fmt.Errorf("原生周期: %w", err)
	}
	a, err := oneBar(native, s, 1)
	if err != nil {
		return err
	}
	fmt.Println(id.Code, a.Window.Dates, a.Date, native.Result.Meta.Origin, a.Status)
	var mismatch []string
	for _, field := range []struct {
		name        string
		left, right model.Conversion
	}{
		{"开盘", a.Open, b.Open}, {"最高", a.High, b.High}, {"最低", a.Low, b.Low}, {"收盘", a.Close, b.Close}, {"股数", a.Volume, b.Volume}, {"金额", a.Amount, b.Amount},
	} {
		x, y := field.left.Normalized, field.right.Normalized
		if x.Unit != y.Unit || x.Currency != y.Currency || x.Number == nil || y.Number == nil || x.Number.Cmp(*y.Number) != 0 {
			mismatch = append(mismatch, field.name)
		}
	}
	if len(mismatch) > 0 {
		return fmt.Errorf("以下字段存在差异 %v", mismatch)
	}
	fmt.Println("同源未复权量价一致 6/6，未核实历史修订和最终定稿。")
	return nil
}

func oneBar(result stock.BarResult, s sample, count int) (stock.Bar, error) {
	if result.Result.Completeness != model.Complete || len(result.Result.Records) != 1 || len(result.Pending) != 0 || len(result.Duplicates) != 0 || len(result.Gaps) != 0 || len(result.Conflicts) != 0 {
		return stock.Bar{}, errors.New("周期数据不完整或有重复记录")
	}
	b := result.Result.Records[0].Value
	if b.Incomplete || b.InProgress != s.running || b.Window.Dates != s.window || b.Date != s.last || b.Count != count {
		return stock.Bar{}, errors.New("区间、进度、末个交易日或参与记录数不符")
	}
	return b, nil
}

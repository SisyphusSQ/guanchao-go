// publicbars 比对同一来源未复权月线和日线合成值。默认不联网。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/admission"
	"github.com/SisyphusSQ/guanchao-go/calendar"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/stock"
	"github.com/SisyphusSQ/guanchao-go/tickflow"
)

func main() {
	research := flag.Bool("research", false, "已确认本人非商业研究用途、示例证券身份与免费服务条件，允许匿名直连")
	flag.Parse()
	if flag.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "用法 publicbars [-research]")
		os.Exit(2)
	}
	if !*research {
		fmt.Println("未联网。核对 docs/tickflow.md 的使用条件后，用 -research 核对春节所在月的原生与合成月线。")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	tr := &http.Transport{}
	err := compare(ctx, tr)
	tr.CloseIdleConnections()
	cancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, "未完成月线核对", err)
		os.Exit(1)
	}
}

func compare(ctx context.Context, tr http.RoundTripper) error {
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000001"}
	dates := model.DateRange{Start: "2024-02-01", End: "2024-02-29"}
	cal, err := february(id, dates)
	if err != nil {
		return err
	}
	c, err := tickflow.NewClient(tickflow.Config{Transport: tr, ConfirmedCNY: []model.InstrumentID{id}})
	if err != nil {
		return err
	}
	sel := guanchao.Selection{Source: tickflow.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	q := stock.BarRequest{ID: id, Period: stock.Month, Dates: dates, Calendar: cal, AsOf: time.Now()}
	native, err := stock.QueryBars(ctx, c, sel, q)
	if err != nil {
		return fmt.Errorf("原生月线: %w", err)
	}
	a, err := oneBar(native, dates, 1)
	if err != nil {
		return err
	}
	derived, err := stock.Aggregate(ctx, c, sel, q, stock.Day)
	if err != nil {
		return fmt.Errorf("按日合成: %w", err)
	}
	b, err := oneBar(derived, dates, 15)
	if err != nil {
		return err
	}
	fmt.Println(id.Code, a.Window.Dates, native.Result.Meta.Origin, a.Status, derived.Result.Meta.Origin, b.Status, "交易日数", b.Count)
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

func oneBar(result stock.BarResult, dates model.DateRange, count int) (stock.Bar, error) {
	if result.Result.Completeness != model.Complete || len(result.Result.Records) != 1 || len(result.Pending) != 0 || len(result.Duplicates) != 0 || len(result.Gaps) != 0 || len(result.Conflicts) != 0 {
		return stock.Bar{}, errors.New("月份不完整或有重复记录")
	}
	b := result.Result.Records[0].Value
	if b.Incomplete || b.Window.Dates != dates || b.Date != dates.End || b.Count != count {
		return stock.Bar{}, errors.New("区间、末个交易日或参与记录数不符")
	}
	return b, nil
}

// 只适用于这个历史月份。独立依据见 docs/stock-bars.md，不以行情有无推断开市。
// 采用本机确认日历的实际时刻，不能把本次核对倒填为当年可知时间。
func february(id model.InstrumentID, dates model.DateRange) (*calendar.Calendar, error) {
	confirmed, err := model.ParseInstant(time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return nil, err
	}
	var days []calendar.Day
	for d := dates.Start; d <= dates.End; {
		day := calendar.Day{Date: d, Status: calendar.Open, Published: model.Publication{At: &confirmed}}
		switch d {
		case "2024-02-03", "2024-02-04", "2024-02-18", "2024-02-24", "2024-02-25":
			day.Status = calendar.Weekend
		default:
			if d >= "2024-02-09" && d <= "2024-02-17" {
				day.Status = calendar.Holiday
			}
		}
		days = append(days, day)
		d, err = d.AddDays(1)
		if err != nil {
			return nil, err
		}
	}
	return calendar.New(calendar.Info{Market: id.Market, Venue: id.Venue, Zone: "Asia/Shanghai", Source: "february-check", Method: model.MethodCompute, Origin: model.OriginDerived, Dates: dates}, days)
}

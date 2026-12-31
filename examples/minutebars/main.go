// minutebars 离线检查一份已确认口径的单日 1 分钟 CSV，不输出行情明细。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/big"
	"os"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/minutecsv"
)

func main() {
	confirmed := flag.Bool("confirmed", false, "已确认使用权、单日未复权分钟、人民币元及两段各 120 分钟的来源口径")
	instrument := flag.String("id", "", "市场:场所:stock:代码")
	day := flag.String("day", "", "已核实的交易日 YYYY-MM-DD")
	layout := flag.String("layout", "", "zh、en 或 split")
	label := flag.String("label", "", "时间戳方向 start 或 end")
	unit := flag.String("volume", "", "成交量单位 share 或 lot")
	lot := flag.Int64("shares-per-lot", 0, "以手计时填写每手股数")
	flag.Parse()
	if len(os.Args) == 1 {
		fmt.Println("不联网。按 docs/minute-csv.md 确认格式、单位与场次，再从标准输入读取已获权的分钟表。")
		return
	}
	id, err := model.ParseInstrumentID(*instrument)
	if err != nil || !*confirmed || flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	o := minutecsv.Options{
		ID: id, Dates: model.DateRange{Start: model.Date(*day), End: model.Date(*day)},
		Layout: minutecsv.Layout(*layout), Period: stock.Minute1, Label: stock.Label(*label),
		Basis: stock.Unadjusted, Status: stock.Provisional, Currency: model.CurrencyCNY,
		VolumeUnit: model.Unit(*unit), SharesPerLot: *lot, AmountUnit: model.UnitCurrency,
	}
	if err := run(os.Stdin, o); err != nil {
		fmt.Fprintln(os.Stderr, "分钟核对未完成", err)
		os.Exit(1)
	}
}

func run(r io.Reader, o minutecsv.Options) error {
	data, err := minutecsv.Read(r, o)
	if err != nil {
		return err
	}
	sel := guanchao.Selection{Method: model.MethodCustom, Source: "own-minutes"}
	src, err := stock.NewBarSource(sel.Source, data.Series)
	if err != nil {
		return err
	}
	c := guanchao.NewClient()
	if err := src.Register(c); err != nil {
		return err
	}
	cal, err := schedule(o)
	if err != nil {
		return err
	}
	q := stock.BarRequest{ID: o.ID, Dates: o.Dates, Period: stock.Minute1, Calendar: cal, AsOf: time.Now()}
	ctx := context.Background()
	raw, err := stock.QueryBars(ctx, c, sel, q)
	if err != nil || len(raw.Result.Records) != 240 || len(raw.Duplicates) != 0 {
		summary := fmt.Errorf("需要两段完整的 120 分钟，已读 %d，缺口 %d，重复 %d，冲突 %d，待报 %d，场次或标签错位 %t",
			len(raw.Result.Records), len(raw.Gaps), len(raw.Duplicates), len(raw.Conflicts), len(raw.Pending), errors.Is(err, stock.ErrBarAlignment))
		return errors.Join(summary, err)
	}
	fmt.Println(q.Period, raw.Result.Meta.Origin, len(raw.Result.Records), "未定稿")
	for _, width := range []int{5, 15, 30, 60} {
		q.Period = stock.Period(fmt.Sprintf("%dm", width))
		result, err := stock.Aggregate(ctx, c, sel, q, stock.Minute1)
		if err != nil {
			return err
		}
		if len(result.Result.Records) != 240/width {
			return fmt.Errorf("%s 合成条数不符", q.Period)
		}
		for i, row := range result.Result.Records {
			group := raw.Result.Records[i*width : (i+1)*width]
			if !matches(row.Value, group) {
				return fmt.Errorf("%s 第 %d 段与来源分钟不符", q.Period, i+1)
			}
		}
		fmt.Println(q.Period, result.Result.Meta.Origin, len(result.Result.Records), "逐段量价 6/6，未定稿")
	}
	return nil
}

// 仅适合已核实按这两个时段连续分桶的文件。调用方另查竞价如何归属。
// 采用本次实际确认时刻，不表明这些记录在过去某个时刻已经可见。
func schedule(o minutecsv.Options) (*calendar.Calendar, error) {
	zone, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return nil, err
	}
	d, err := time.ParseInLocation(time.DateOnly, string(o.Dates.Start), zone)
	if err != nil {
		return nil, err
	}
	at := func(h, m int) time.Time {
		return time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, zone)
	}
	now := time.Now()
	if now.Before(at(15, 0)) {
		return nil, errors.New("本例只核对已结束的两段分钟")
	}
	confirmed, err := model.ParseInstant(now.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return nil, err
	}
	day := calendar.Day{Date: o.Dates.Start, Published: model.Publication{At: &confirmed}, Status: calendar.Open,
		Sessions: []calendar.Session{
			{Kind: calendar.Continuous, Period: model.TimeRange{Start: at(9, 30), End: at(11, 30)}},
			{Kind: calendar.Continuous, Period: model.TimeRange{Start: at(13, 0), End: at(15, 0)}},
		}}
	return calendar.New(calendar.Info{Market: o.ID.Market, Venue: o.ID.Venue, Zone: zone.String(), Dates: o.Dates,
		Source: "own-calendar", Method: model.MethodCustom, Origin: model.OriginRaw}, []calendar.Day{day})
}

// 对已排序、归一为股和元的原生行独立分组，用有理数复算，避免引入浮点误差。
func matches(b stock.Bar, group []model.Record[stock.Bar]) bool {
	first, last := group[0].Value, group[len(group)-1].Value
	if b.Count != len(group) || b.Incomplete || !b.Window.Times.Start.Equal(first.Window.Times.Start) ||
		!b.Window.Times.End.Equal(last.Window.Times.End) || b.Window.Times.End.Sub(b.Window.Times.Start) != time.Duration(len(group))*time.Minute {
		return false
	}
	high, low := first.High.Normalized.Number, first.Low.Normalized.Number
	var shares, yuan big.Rat
	for _, row := range group {
		v := row.Value
		if v.High.Normalized.Number.Cmp(*high) > 0 {
			high = v.High.Normalized.Number
		}
		if v.Low.Normalized.Number.Cmp(*low) < 0 {
			low = v.Low.Normalized.Number
		}
		shares.Add(&shares, v.Volume.Normalized.Number.Rat())
		yuan.Add(&yuan, v.Amount.Normalized.Number.Rat())
	}
	return b.Open.Normalized.Number.Cmp(*first.Open.Normalized.Number) == 0 &&
		b.High.Normalized.Number.Cmp(*high) == 0 && b.Low.Normalized.Number.Cmp(*low) == 0 &&
		b.Close.Normalized.Number.Cmp(*last.Close.Normalized.Number) == 0 &&
		shares.Cmp(b.Volume.Normalized.Number.Rat()) == 0 && yuan.Cmp(b.Amount.Normalized.Number.Rat()) == 0
}

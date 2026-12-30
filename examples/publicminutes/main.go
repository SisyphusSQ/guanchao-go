// publicminutes 核对一只股票一个历史时段的 09:30 观察和两场分钟窗口。默认不联网。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"math/big"
	"os"
	"time"

	"github.com/SisyphusSQ/guanchao-go/admission"
	"github.com/SisyphusSQ/guanchao-go/ashareminute"
	"github.com/SisyphusSQ/guanchao-go/calendar"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/stock"
)

func main() {
	research := flag.Bool("research", false, "已核实非商业自用权限、文件摘要、证券身份、交易日及分桶口径，允许联网读取一只股票")
	symbol := flag.String("symbol", "600519.SH", "600519.SH、000001.SZ 或 920002.BJ")
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	if !*research {
		fmt.Println("未联网。先核对 docs/stock-bars.md 中的快照、日期及使用条件，再显式指定 -research 和 -symbol。")
		return
	}
	if err := run(context.Background(), *symbol); err != nil {
		fmt.Fprintln(os.Stderr, "分钟核对未完成", err)
		os.Exit(1)
	}
}

// 文件摘要来自固定提交上三个对象各自的 LFS 元数据。其他股票可以让 SDK
// 在首跳核实摘要，证券身份和日历需要单独确认。
func sample(symbol string) (ashareminute.Request, error) {
	id := model.InstrumentID{Market: model.MarketCN, Asset: model.AssetStock}
	span := model.DateRange{Start: "2024-01-02", End: "2024-01-31"}
	var digest string
	switch symbol {
	case "600519.SH":
		id.Code, id.Venue = "600519", model.VenueXSHG
		digest = "59cdc5d938e507b5e96466fec941d12ae1f81514fdb31901e3fa65123616d026"
	case "000001.SZ":
		id.Code, id.Venue = "000001", model.VenueXSHE
		digest = "22fa729ce17cc040429a34ebc2e891c792e794063100dc26132a995d02bbd620"
	case "920002.BJ":
		id.Code, id.Venue = "920002", model.VenueBJSE
		digest = "3f20315799f4236bce095fc0e6afd4b1e5bdb2cb368717dc689abb42b9720eee"
		span = model.DateRange{Start: "2025-07-01", End: "2025-07-31"}
	default:
		return ashareminute.Request{}, model.ErrUnsupported
	}

	// 仅适用这三个已查休市安排的区间，期间没有周末以外的休市日。
	confirmed, err := model.ParseInstant(time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return ashareminute.Request{}, err
	}
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return ashareminute.Request{}, err
	}
	var days []calendar.Day
	for d := span.Start; d <= span.End; d, _ = d.AddDays(1) {
		t, _ := time.ParseInLocation(time.DateOnly, string(d), loc)
		day := calendar.Day{Date: d, Status: calendar.Weekend, Published: model.Publication{At: &confirmed}}
		if t.Weekday() != time.Saturday && t.Weekday() != time.Sunday {
			day.Status = calendar.Open
			// 两段是来源分桶范围。末段包含收盘集合竞价的时间。
			for _, start := range []time.Duration{9*time.Hour + 30*time.Minute, 13 * time.Hour} {
				period := model.TimeRange{Start: t.Add(start), End: t.Add(start + 2*time.Hour)}
				day.Sessions = append(day.Sessions, calendar.Session{Kind: "minute_bars", Period: period})
			}
		}
		days = append(days, day)
	}
	cal, err := calendar.New(calendar.Info{Market: id.Market, Venue: id.Venue, Zone: loc.String(), Dates: span,
		Source: "sample-calendar", Method: model.MethodCustom, Origin: model.OriginRaw}, days)
	if err != nil {
		return ashareminute.Request{}, err
	}
	return ashareminute.Request{ID: id, Dates: span, Calendar: cal, SHA256: digest, Use: admission.PersonalResearch}, nil
}

func run(ctx context.Context, symbol string) error {
	req, err := sample(symbol)
	if err != nil {
		return err
	}
	s, err := ashareminute.NewClient(admission.Builtin()).Open(ctx, req)
	if err != nil {
		return err
	}
	return verify(ctx, s, req.Dates, symbol)
}

// 已知的缺分钟可核对其余记录。冲突、单位错误等不能当成普通缺口继续处理。
func onlyGaps(out stock.BarResult, err error) error {
	if err == nil {
		return nil
	}
	if !errors.Is(err, stock.ErrBarGap) || out.Result.Completeness != model.Partial {
		return err
	}
	for _, f := range out.Result.Failures {
		if !errors.Is(f.Err, stock.ErrBarGap) {
			return err
		}
	}
	return nil
}

func verify(ctx context.Context, s *ashareminute.Snapshot, span model.DateRange, symbol string) error {
	raw, err := s.QueryBars(ctx, span)
	fmt.Println(symbol, span, "09:30 单列", len(s.At0930), "未见 09:30 的日期", s.Missing0930)
	fmt.Println(stock.Minute1, raw.Result.Meta.Origin, raw.Result.Completeness, len(raw.Result.Records), "缺口", len(raw.Gaps), "重复", len(raw.Duplicates), "冲突", len(raw.Conflicts))
	if err := onlyGaps(raw, err); err != nil {
		return err
	}
	if len(raw.Duplicates) != 0 || len(raw.Result.Records)+len(raw.Gaps) != 240*(len(s.At0930)+len(s.Missing0930)) {
		return errors.New("原生时段核对不符")
	}
	missing := map[model.Date]int{}
	for _, gap := range raw.Gaps {
		missing[gap.Window.Dates.Start]++
	}
	if len(missing) > 0 {
		fmt.Println("逐日缺分钟数", missing, "仅核对实际参与值，不补报或推定停牌")
	}
	for _, width := range []int{5, 15, 30, 60} {
		period := stock.Period(fmt.Sprintf("%dm", width))
		result, err := s.Aggregate(ctx, span, period)
		if err := onlyGaps(result, err); err != nil {
			return err
		}
		groups := groupByEnd(raw, width)
		if len(result.Gaps) != len(raw.Gaps) || len(result.Result.Records) != len(groups) {
			return fmt.Errorf("%s 缺口或窗口数不符", period)
		}
		partial := 0
		for i, b := range result.Result.Records {
			end := b.Value.Window.Times.End.Unix()
			if !matches(b.Value, groups[end], width) {
				return fmt.Errorf("%s 第 %d 段量价或边界不符", period, i+1)
			}
			delete(groups, end)
			if b.Value.Incomplete {
				partial++
			}
		}
		fmt.Println(period, result.Result.Meta.Origin, len(result.Result.Records), "其中不完整", partial, "按参与行逐段量价 6/6，未定稿")
	}
	return nil
}

// 按原生右标签独立分组。每场从首个整分重新计时，缺分钟不使后续窗口前移。
func groupByEnd(raw stock.BarResult, width int) map[int64][]stock.Bar {
	groups := make(map[int64][]stock.Bar)
	for _, r := range raw.Result.Records {
		at := r.Value.At.Time()
		start := 9*60 + 30
		if at.Hour() >= 13 {
			start = 13 * 60
		}
		elapsed := at.Hour()*60 + at.Minute() - start
		end := at.Add(time.Duration((width-elapsed%width)%width) * time.Minute).Unix()
		groups[end] = append(groups[end], r.Value)
	}
	return groups
}

// 按有效参与行复算首开、最高、最低、末收、股数和金额。09:30 不入组。
func matches(b stock.Bar, group []stock.Bar, width int) bool {
	if len(group) == 0 || b.Count != len(group) || b.Incomplete != (len(group) != width) || b.Status != stock.Provisional ||
		b.Window.Times.End.Sub(b.Window.Times.Start) != time.Duration(width)*time.Minute {
		return false
	}
	first, last := group[0], group[len(group)-1]
	high, low := first.High.Normalized.Number, first.Low.Normalized.Number
	var shares, yuan big.Rat
	for _, v := range group {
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

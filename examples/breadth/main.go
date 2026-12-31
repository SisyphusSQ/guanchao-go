// 默认使用三个虚构记录演示分母核对。只有来源模式明确传 -online 才会发出一次请求。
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
	"github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/equity"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
	"github.com/SisyphusSQ/guanchao-go/v2/signal"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "未完全核实", model.ErrorKinds(err))
		os.Exit(1)
	}
}

func run() error {
	mode := flag.String("mode", "sample", "sample 为合成截面，changedist 为当期家数，limit 为指定日来源榜")
	day := flag.String("day", "2026-02-27", "仅 limit 指定交易日")
	kind := flag.String("kind", "U", "仅 limit 可选 U、D、Z")
	online := flag.Bool("online", false, "已核本人研究用途、来源权限、额度及对应证券的人民币口径，允许一次查询")
	server := flag.Bool("server", false, "本人服务器环境")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if *mode != "limit" && (*day != "2026-02-27" || *kind != "U") {
		return model.ErrInvalidRequest
	}
	if *mode == "sample" && !*online {
		b, err := signal.AnalyzeBreadth(ctx, sample())
		fmt.Println("合成样本，分母", b.Expected, "上涨", b.Up, "下跌", b.Down, "平盘", b.Flat, "缺报", b.Missing)
		for _, v := range b.Venues {
			fmt.Println(v.Venue, "时点有效", v.WithinWindow, "当前涨停", v.AtUpper, "触及涨停", v.TouchedUpper, "已核收盘", v.FinalCount)
		}
		return err
	}
	env := gc.Local
	if *server {
		env = gc.Server
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	sel := gc.Selection{Source: ashareapi.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	switch *mode {
	case "changedist":
		c, err := ashareapi.NewClient(ashareapi.Config{Products: []ashareapi.Product{ashareapi.MarketBreadth}, Transport: tr}, gc.WithEnvironment(env))
		if err != nil {
			return err
		}
		q := ashareapi.BreadthQuery{}
		if !*online {
			fmt.Println("仅检查配置", sel.Source, *mode)
			return gc.Check(c, ashareapi.BreadthEndpoint(), sel, q)
		}
		r, err := gc.Query(ctx, c, ashareapi.BreadthEndpoint(), sel, q)
		fmt.Println("原报汇总", r.Completeness, "采集", r.Meta.Collected, "缺口", len(r.Failures))
		for _, row := range r.Records {
			v := row.Value
			fmt.Println("有涨跌平三列", v.Up != nil && v.Down != nil && v.Flat != nil, "已读区间行数", len(v.Buckets), "降级", v.Degraded, "陈旧", v.ServiceStale)
		}
		return err
	case "limit":
		key := ""
		if *online {
			key = os.Getenv("QUANTSONAR_TOKEN")
		}
		sel.Source = quantsonar.Source
		c, err := quantsonar.NewClient(quantsonar.Config{Products: []quantsonar.Product{quantsonar.LimitLists}, Token: gc.NewTokenSource(gc.AccessToken{Value: key}, nil), Transport: tr}, gc.WithEnvironment(env))
		if err != nil {
			return err
		}
		q := quantsonar.LimitListQuery{Day: model.Date(*day), Type: quantsonar.LimitType(*kind), ConfirmedCNY: true}
		if !*online {
			fmt.Println("仅检查配置", sel.Source, *mode, q.Day, q.Type)
			return gc.Check(c, quantsonar.LimitListEndpoint(), sel, q)
		}
		r, err := gc.Query(ctx, c, quantsonar.LimitListEndpoint(), sel, q)
		fmt.Println("来源榜", q.Day, q.Type, r.Completeness, "记录", len(r.Records), "缺口", len(r.Failures))
		return err
	}
	return model.ErrInvalidRequest
}

// 实际使用时将 Snapshot 换成 stock.QueryReportedSnapshot 的返回值，
// 由具备对应权限的调用方逐只提供当时可知的限价依据，不能从代码前缀猜测。
func sample() signal.BreadthQuery {
	const day model.Date = "2026-12-31"
	at, _ := model.ParseInstant("2026-12-31T14:00:00+08:00")
	received, _ := model.ParseInstant("2026-12-31T14:00:01+08:00")
	q := signal.BreadthQuery{AsOf: received.Time(), Rules: signal.CNLimitRules(), PercentCuts: []model.Decimal{model.DecimalFromInt(0), model.DecimalFromInt(10)}}
	cov := func(n int) stock.ReportedCoverage {
		return stock.ReportedCoverage{Expected: n, Reported: n, WithinWindow: true, DenominatorKnown: true, Completeness: model.Complete}
	}
	meta := model.Provenance{Source: "example", Method: model.MethodCustom, Origin: model.OriginRaw, Precision: model.PrecisionSecond, Collected: &received, Coverage: model.Coverage{Market: model.MarketCN, Dates: &model.DateRange{Start: day, End: day}}}
	s := &q.Snapshot
	s.Day, s.MembershipAt, s.MaxAge, s.MaxSpan, s.Mode = day, at.Time(), time.Minute, time.Minute, stock.MarketPool
	s.Batch = stock.ReportedBatch{Source: meta.Source, Method: meta.Method, Completeness: model.Complete}
	price := func(value string) *stock.ReportedValue {
		v, _ := model.ParseValue(value, model.UnitCurrency, "CNY")
		return (*stock.ReportedValue)(&v)
	}
	for i, entry := range []struct {
		venue            model.Venue
		board            signal.LimitBoard
		code, last, high string
	}{
		{model.VenueXSHG, signal.LimitMain, "600001", "10.20", "11"},
		{model.VenueXSHE, signal.LimitMain, "000001", "9.95", "10"},
		{model.VenueBJSE, signal.LimitBeijing, "920001", "10", "10"},
	} {
		id := model.InstrumentID{Market: model.MarketCN, Venue: entry.venue, Code: entry.code, Asset: model.AssetStock}
		member := security.Member{Instrument: &id, Day: day, Listed: security.Decision{Status: security.Included}, Listing: security.Listed, Market: calendar.Open, Trading: security.NoHalt, Risk: security.NoWarning, Board: string(entry.board)}
		universe := model.Result[security.Member]{Meta: meta, Completeness: model.Complete, Records: []model.Record[security.Member]{{Value: member}}}
		s.Venues = append(s.Venues, stock.ReportedVenue{Venue: id.Venue, First: i, Universe: &universe, ReportedCoverage: cov(1)})
		quote := stock.ReportedQuote{ID: id, Date: day, At: &at, Received: received, Zone: "Asia/Shanghai", Version: "sample"}
		quote.Fields.Last, quote.Fields.High, quote.Fields.PreviousClose = price(entry.last), price(entry.high), price("10")
		volume := model.DecimalFromInt(100)
		quote.Fields.Volume = &stock.ReportedValue{Number: &volume, Unit: model.UnitShare}
		s.Batch.Items = append(s.Batch.Items, stock.ReportedItem{ID: id, Quote: &quote, Meta: &meta, Status: stock.QuoteReported})
		q.Bases = append(q.Bases, signal.BreadthBasis{ID: id, Day: day, QuoteVersion: quote.Version, Base: (*model.Value)(price("10")), Trading: member.Trading,
			Profile:  signal.LimitProfile{Board: entry.board, Class: equity.AShare, Risk: member.Risk, Stage: signal.LimitRegular},
			Evidence: signal.LimitEvidence{Reference: "example", Version: "sample", Published: model.Publication{At: &at}}})
	}
	s.ReportedCoverage = cov(len(s.Batch.Items))
	return q
}

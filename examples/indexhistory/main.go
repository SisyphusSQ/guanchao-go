// 默认只读本地日历及用户选择的自备估值文件。显式确认后才访问一次指数日线。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar/cn"
	"github.com/SisyphusSQ/guanchao-go/v2/index"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

func main() {
	file := flag.String("file", "", "可选，自有指数 JSON，需含该段有效场所别名")
	method := flag.String("method", "", "自有资料中唯一的估值方法")
	capital := flag.String("capital", "", "自有资料中已核对的股本口径")
	static := flag.Bool("pe", false, "估值文件核对原报 PE、PB 和股息率，默认核对滚动市盈率、PB 和股息率")
	direct := flag.Bool("personal-research", false, "确认本人非商业研究和示例标识在所选日期有效，查询一次 TickFlow")
	flag.Parse()
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetIndex, Code: "000001"}
	span := model.DateRange{Start: "2024-09-30", End: "2024-10-09"}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cal, err := cn.Plan(id.Venue)
	if err != nil {
		log.Fatal(err)
	}
	now := time.Now()
	trading, err := cal.TradingDays(ctx, span, now)
	if err != nil {
		log.Fatal(err)
	}
	q := index.ReportedDailyRequest{ID: id}
	for _, r := range trading.Records {
		q.Days = append(q.Days, r.Value.Date)
	}
	fmt.Printf("场所 %s，应有日期 %v\n", id, q.Days)
	if *file != "" {
		err := valuations(ctx, *file, q, index.Basis{Method: *method, Capital: *capital}, *static, now)
		if err != nil {
			log.Fatal(err)
		}
	}
	if !*direct {
		return
	}
	tr := &http.Transport{DisableKeepAlives: true}
	defer tr.CloseIdleConnections()
	c, err := tickflow.NewIndexHistoryClient(tickflow.IndexConfig{Transport: tr}, map[model.InstrumentID]model.DateRange{id: span})
	if err != nil {
		log.Fatal(err)
	}
	sel := gc.Selection{Source: tickflow.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	r, err := gc.Query(ctx, c, index.ReportedDailyEndpoint(), sel, q)
	fmt.Printf("日线 %s，已取 %d 日，状态 %s，采集 %v\n", r.Meta.Source, len(r.Records), r.Completeness, r.Meta.Collected)
	for _, gap := range r.Failures {
		fmt.Printf("日线 %s，待核 %s，分类 %v\n", gap.Coverage.Dates.Start, gap.Object, gap.Err)
	}
	if err != nil && !errors.Is(err, model.ErrPartial) {
		log.Fatal(err)
	}
}

// 每个业务日按当天有效的别名解析文件身份，不能从场所代码推断方法版本。
func valuations(ctx context.Context, path string, days index.ReportedDailyRequest, basis index.Basis, static bool, asOf time.Time) error {
	f, err := os.Open(path)
	if err != nil {
		return errors.New("无法打开自备估值文件")
	}
	defer f.Close()
	d, err := index.Read("personal-index", f)
	if err != nil {
		return err
	}
	fields := []index.Indicator{index.PETTM, index.PB, index.DividendYield}
	if static {
		fields[0] = index.PE
	}
	for _, day := range days.Days {
		info, err := d.Resolve(ctx, index.Query{Market: days.ID.Market, Alias: &days.ID, Day: day, AsOf: asOf})
		if err == model.ErrNotCovered {
			fmt.Printf("%s 无可核别名\n", day)
			continue
		}
		if err != nil {
			return err
		}
		request := index.Request{Key: info.Key, Days: []model.Date{day}, AsOf: asOf}
		r, err := d.Valuations(ctx, index.ValuationRequest{Request: request, Basis: basis, Fields: fields})
		fmt.Printf("%s 文件估值 %s，待核 %d 项\n", day, r.Completeness, len(r.Failures))
		for _, gap := range r.Failures {
			fmt.Printf("%s 文件待核 %s，分类 %v\n", day, gap.Object, gap.Err)
		}
		if err != nil && err != model.ErrNotCovered && !errors.Is(err, index.ErrMissingField) && !errors.Is(err, index.ErrSnapshotOnly) && !errors.Is(err, index.ErrMissingDay) {
			return err
		}
	}
	return nil
}

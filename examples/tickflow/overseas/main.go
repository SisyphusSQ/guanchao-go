// 默认用自编场次离线检查。联网时必须提供本人的港美股票日历。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/overseas"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

func main() {
	symbol := flag.String("symbol", "", "内置 AAPL.US（默认）或 00700.HK")
	id := flag.String("id", "", "自选普通股完整标识，如 US:XNYS:stock:KO，与 -currency 同用")
	currency := flag.String("currency", "", "已核实的计价币种 HKD 或 USD")
	path := flag.String("calendar", "", "本人有权使用的当地日历 JSON，含 Info 和 Days")
	online := flag.Bool("online", false, "已确认个人研究权限及共享额度，查询一次已结束日线")
	flag.Parse()
	if err := run(*symbol, *id, *currency, *path, *online); err != nil {
		log.Fatal(err)
	}
}

func run(symbol, rawID, currency, path string, online bool) error {
	if rawID == "" && currency == "" {
		switch symbol {
		case "", "AAPL.US":
			rawID, currency = "US:XNAS:stock:AAPL", "USD"
		case "00700.HK":
			rawID, currency = "HK:XHKG:stock:00700", "HKD"
		default:
			return model.ErrUnsupported
		}
	} else if symbol != "" || rawID == "" || currency == "" {
		return errors.New("自选须同时指定 -id 和 -currency，不能与 -symbol 混用")
	}
	id, err := model.ParseInstrumentID(rawID)
	if err != nil {
		return err
	}
	tr := &http.Transport{Proxy: http.ProxyFromEnvironment}
	defer tr.CloseIdleConnections()
	confirmed := map[model.InstrumentID]model.Currency{id: model.Currency(currency)}
	c, err := tickflow.NewOverseasWatchlistClient(tickflow.OverseasHistoryConfig{Transport: tr}, confirmed, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		return err
	}
	var input struct {
		Info calendar.Info
		Days []calendar.Day
	}
	at := time.Now()
	if path != "" {
		body, err := os.ReadFile(path)
		if err != nil || json.Unmarshal(body, &input) != nil {
			return errors.New("无法读取自备日历")
		}
	} else if online {
		return errors.New("联网查询须用 -calendar 提供已核实的真实日历")
	} else {
		zone := "America/New_York"
		if id.Market == "HK" {
			zone = "Asia/Hong_Kong"
		}
		loc, err := time.LoadLocation(zone)
		if err != nil {
			return err
		}
		at = time.Date(2026, 11, 2, 18, 0, 0, 0, loc)
		const date model.Date = "2026-11-02"
		input.Info = calendar.Info{Market: id.Market, Venue: id.Venue, Zone: zone, Source: "fixture", Method: model.MethodCustom, Origin: model.OriginRaw, Dates: model.DateRange{Start: date, End: date}}
		input.Days = []calendar.Day{{Date: date, Version: "fixture", Published: model.Publication{Day: "2026-10-01", Zone: zone}, Status: calendar.Open,
			Sessions: []calendar.Session{{Kind: calendar.Continuous, Period: model.TimeRange{Start: at.Add(-3 * time.Hour), End: at.Add(-2 * time.Hour)}}}}}
	}
	cal, err := calendar.New(input.Info, input.Days)
	if err != nil {
		return err
	}
	d, end, err := overseas.LatestRegular(cal, at)
	if err != nil {
		return err
	}
	ep := overseas.ReportedCloseEndpoint()
	s := gc.Selection{Source: tickflow.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	q := overseas.CloseRequest{ID: id, Days: []model.Date{d.Date}, Calendar: cal}
	if !online {
		if err := gc.Check(c, ep, s, q); err != nil {
			return err
		}
		fmt.Println("已离线核对查询范围和准入，未取行情")
		return nil
	}
	fmt.Println("预期交易日", d.Date, "常规结束边界", end)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	r, err := gc.Query(ctx, c, ep, s, q)
	fmt.Println("状态", r.Completeness, "行数", len(r.Records), "缺口", len(r.Failures))
	for _, record := range r.Records {
		v := record.Value
		fmt.Println("原报日期", v.Day, "币种", v.Close.Currency, "口径", v.Basis, v.Status, "收到时间", v.Received)
	}
	return err
}

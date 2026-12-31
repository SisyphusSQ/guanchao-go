// 默认离线核对标识与产品。确认账户权限和费用后才可授权一次网络请求。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "未完全核实", model.ErrorKinds(err))
		os.Exit(1)
	}
}

func run() error {
	source := flag.String("source", tickflow.Source, "选择 tickflow 或 ashareapi")
	unit := flag.String("unit", "", "仅在独立核实 TickFlow REST 数量单位后填 share 或 lot")
	perLot := flag.Int64("per-lot", 0, "已核实的每手股数，仅配合 lot")
	server := flag.Bool("server", false, "本人服务器")
	online := flag.Bool("online", false, "已确认本人产品、市场权限、人民币标的及额度，允许单次查询")
	flag.Parse()
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: "600000"}
	query := stock.ReportedBookRequest{ID: id, Currency: model.CurrencyCNY}
	env := gc.Local
	if *server {
		env = gc.Server
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	token := func(name string) gc.TokenSource {
		key := ""
		if *online {
			key = os.Getenv(name)
		}
		return gc.NewTokenSource(gc.AccessToken{Value: key}, nil)
	}
	var c *gc.Client
	var err error
	switch *source {
	case tickflow.Source:
		c, err = tickflow.NewDepthClient(tickflow.DepthConfig{StockAccountConfig: tickflow.StockAccountConfig{Transport: tr, Token: token("TICKFLOW_API_KEY"), ConfirmedCNY: []model.InstrumentID{id}}, QuantityUnit: model.Unit(*unit), SharesPerLot: *perLot}, gc.WithEnvironment(env))
	case ashareapi.Source:
		if *unit != "" || *perLot != 0 {
			return model.ErrInvalidRequest
		}
		c, err = ashareapi.NewAccountClient(ashareapi.AccountConfig{Transport: tr, Token: token("ASHAREAPI_KEY"), Products: []ashareapi.Product{ashareapi.StockOrderBook}}, gc.WithEnvironment(env))
	default:
		return model.ErrInvalidRequest
	}
	if err != nil {
		return err
	}
	s := gc.Selection{Method: model.MethodOnline, Use: admission.PersonalResearch, Source: *source}
	if !*online {
		fmt.Println("未联网，仅核对五档请求", s.Source, query.ID.Venue)
		return gc.Check(c, stock.ReportedBookEndpoint(), s, query)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	r, err := gc.Query(ctx, c, stock.ReportedBookEndpoint(), s, query)
	fmt.Println("盘口", r.Completeness, "帧数", len(r.Records), "缺口", len(r.Failures))
	for _, row := range r.Records {
		v := row.Value
		age, e := v.Snapshot.AgeAt(v.Snapshot.Received.Time())
		if e != nil {
			return errors.Join(err, e)
		}
		fmt.Println("原报时刻", v.Snapshot.At, "收到时年龄", age, "有序号", v.Sequence != nil)
		for i := range v.Bids {
			fmt.Println("档位", i+1, "有买量股数", v.Bids[i].Shares != nil, "有卖量股数", v.Asks[i].Shares != nil)
		}
		if v.Snapshot.Fields.Last != nil {
			bid, ask, e := v.CompareLast(v.Snapshot)
			fmt.Println("同帧现价可对照买一", bid != nil, "可对照卖一", ask != nil)
			err = errors.Join(err, e)
		}
	}
	return err
}

// 默认用自编清单演示获权文件回放。-online 另选 AShareHub 成分原报，不下载交易所文件。
package main

import (
	"context"
	"crypto/sha256"
	"flag"
	"fmt"
	"net/http"
	"os"
	"testing/fstest"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/asharehub"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/pcf"
)

func main() {
	online := flag.Bool("online", false, "本人已核对应市场、历史日、服务器使用权与剩余额度，单次查成分原报")
	sz := flag.Bool("sz", false, "在线时选 159919.SZ，否则查 510300.SH")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var err error
	if *online {
		err = reported(ctx, *sz)
	} else {
		err = history(ctx)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "未完整覆盖", model.ErrorKinds(err))
		os.Exit(1)
	}
}

const text = `Fundid1=509998
TradingDay=20260112
PreTradingDay=20260109
CreationRedemptionUnit=200000
EstimateCashComponent=-12.50
CashComponent=0
NAVperCU=230000.00
NAV=1.1500
MaxCashRatio=0.25
Recordnum=1
TAGTAG
600011|甲|200|0||||||
ENDENDEND`

func history(ctx context.Context) error {
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetETF, Code: "509998"}
	public, _ := model.ParseInstant("2026-01-12T08:00:00+08:00")
	got, _ := model.ParseInstant("2026-01-12T08:10:00+08:00")
	entry := pcf.ArchiveFile{
		ETF: id, Day: "2026-01-12", Format: pcf.SSE21, Path: "a.txt", Bytes: int64(len(text)),
		Edition: pcf.Edition{Version: "a", Published: model.Publication{At: &public}, Collected: got, SHA256: sha256.Sum256([]byte(text))},
	}
	// 实际使用时，在合法取得每版时记录摘要，查询时从可信的只读文件系统读入。
	a, err := pcf.NewArchive("own-pcf", fstest.MapFS{entry.Path: {Data: []byte(text)}}, []pcf.ArchiveFile{entry})
	if err != nil {
		return err
	}
	env := guanchao.Server | guanchao.Offline
	c := guanchao.NewClient(guanchao.WithEnvironment(env))
	if err := a.RegisterFor(c, env); err != nil {
		return err
	}
	q := pcf.HistoryQuery{ETF: id, Days: []model.Date{entry.Day}, AsOf: got.Time()}
	sel := guanchao.Selection{Source: "own-pcf", Method: model.MethodFile}
	r, err := guanchao.Query(ctx, c, pcf.HistoryEndpoint(), sel, q)
	for _, record := range r.Records {
		v := record.Value
		fmt.Println("清单", v.Day, "版本", v.Version, "上期", v.Previous.Day, "申赎单位", v.CreationRedemptionUnit.Number, "份，成分数", len(v.Components))
	}
	return err
}

func reported(ctx context.Context, sz bool) error {
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetETF, Code: "510300"}
	product := asharehub.ShanghaiBasket
	if sz {
		id.Venue, id.Code, product = model.VenueXSHE, "159919", asharehub.ShenzhenBasket
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	token := guanchao.NewTokenSource(guanchao.AccessToken{Value: os.Getenv("ASHAREHUB_API_KEY")}, nil)
	c, err := asharehub.NewClient(asharehub.Config{Token: token, Transport: tr, Products: []asharehub.Product{product}}, guanchao.WithEnvironment(guanchao.Server))
	if err != nil {
		return err
	}
	sel := guanchao.Selection{Source: asharehub.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	q := asharehub.BasketQuery{ETF: id, Day: "2026-07-31"}
	r, err := guanchao.Query(ctx, c, asharehub.BasketEndpoint(), sel, q)
	fmt.Println("成分原报", q.ETF.Venue, q.Day, "行数", len(r.Records), "缺口", len(r.Failures))
	return err
}

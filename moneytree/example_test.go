package moneytree_test

import (
	"fmt"
	"net/http"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/moneytree"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// 示例仅演示本地检查。实际取数前请自行核对权益、证券身份、币种和日期。
func ExampleNewClient() {
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000001"}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	client, err := moneytree.NewClient(moneytree.Config{Transport: tr, ConfirmedCNY: []model.InstrumentID{id}})
	if err != nil {
		fmt.Println(err)
		return
	}
	source := guanchao.Selection{Source: moneytree.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	q := stock.DailyRequest{ID: id, Dates: model.DateRange{Start: "2024-01-02", End: "2024-01-03"},
		Expected: []model.Date{"2024-01-02", "2024-01-03"}}
	if err := guanchao.Check(client, stock.DailyEndpoint(), source, q); err != nil {
		fmt.Println(err)
		return
	}
	// 需要实际查询时调用 stock.QueryDaily(context.Background(), client, source, q)。
	fmt.Println("日线端点已注册")
	// Output: 日线端点已注册
}

// 只检查内置路线，不注册 OAuth 应用，不读取账户或发送网络请求。
package main

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/longbridge"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func main() {
	transport := &http.Transport{}
	defer transport.CloseIdleConnections()
	c, err := longbridge.NewClient(longbridge.Config{Region: longbridge.Global, Transport: transport, PageDays: 7})
	if err != nil {
		fmt.Println(err)
		return
	}
	selection := guanchao.Selection{Source: longbridge.Source, Method: model.MethodOnline}
	q := stock.DailyRequest{
		ID:    model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000001"},
		Dates: model.DateRange{Start: "2024-01-02", End: "2024-01-31"},
	}
	switch err := guanchao.Check(c, stock.DailyEndpoint(), selection, q); {
	case errors.Is(err, admission.ErrPending):
		fmt.Println("Longbridge 历史日线仍待准入，未请求行情。")
	case err != nil:
		fmt.Println("日线请求未通过预检", err)
	default:
		fmt.Println("仅通过路线预检，未核实账户、单位或实际行情。")
	}
}

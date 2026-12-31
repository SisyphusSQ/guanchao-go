package sh1_test

import (
	"context"
	"fmt"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/sh1"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

func ExampleRegister() {
	// 合成例子。实际使用前先核对文件来源、使用条件、日期和证券身份。
	const day model.Date = "2001-01-02"
	r := strings.NewReader("HEAD:v1,2001/01/03 01:02:03\n" +
		"600111,20010102,9,10,11,9,10.500,300,3150.000,0,0,0,10.5,241,20010102\n")
	c := guanchao.NewClient()
	file, err := sh1.Register(c, sh1.Input{Reader: r, Format: table.CSV, Day: day})
	if err != nil {
		fmt.Println(err)
		return
	}
	q := stock.DailyRequest{
		ID:    model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: "600111"},
		Dates: model.DateRange{Start: day, End: day},
	}
	ctx := context.Background()
	sel := guanchao.Selection{Source: sh1.Source, Method: model.MethodFile, Use: admission.PersonalResearch}
	out, err := stock.QueryDaily(ctx, c, sel, q)
	if err != nil {
		fmt.Println(out.Result.Completeness, err)
		return
	}
	rows, err := file.Rows(ctx, sel.Use, q.ID)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(file.Version(), len(rows), len(out.Result.Records), len(out.Duplicates))
	// Output: sh1-day-csv-v1-15-20010102 1 1 0
}

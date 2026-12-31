// 此示例只查询自制的封闭名录，代码、名称、板块与来源映射均为合成输入。
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

func main() {
	ctx := context.Background()
	sz := security.Scope{Market: "CN", Venue: "XSHE", Asset: "stock"}
	sh := security.Scope{Market: "CN", Venue: "XSHG", Asset: "index"}
	dates := model.DateRange{Start: "2024-04-01", End: "2024-04-01"}
	published := model.Publication{Day: "2024-04-01", Zone: "Asia/Shanghai"}
	stock := security.Entry{
		ID: "s1", Instrument: model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000007"},
		ShortName: "雨辰", Board: "合成板", Codes: map[string]string{"prefix": "Z.000007", "suffix": "000007.A"},
	}
	index := security.Entry{
		ID: "i1", Instrument: model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: "index", Code: "000007"},
		ShortName: "雨辰指数", Codes: map[string]string{"prefix": "H.000007", "suffix": "000007.B"},
	}
	const source = "local-directory"
	d, err := security.NewDirectory(source, []security.Snapshot{
		{Scope: sz, Dates: dates, Published: published, Complete: true, Entries: []security.Entry{stock}},
		{Scope: sh, Dates: dates, Published: published, Complete: true, Entries: []security.Entry{index}},
	}, sz, sh)
	if err != nil {
		log.Fatal(err)
	}
	c := guanchao.NewClient()
	if err := d.Register(c); err != nil {
		log.Fatal(err)
	}
	q := security.Query{
		Market: "CN", Day: "2024-04-01", AsOf: time.Date(2024, 4, 2, 0, 0, 0, 0, time.UTC),
		Code: "000007",
	}
	sel := guanchao.Selection{Source: source, Method: model.MethodCustom}
	r, err := guanchao.Query(ctx, c, security.DirectoryEndpoint(), sel, q)
	if err != nil {
		log.Fatal(err)
	}
	for _, row := range r.Records {
		fmt.Println(row.Value.Instrument.Venue, row.Value.ShortName)
	}

	q.Venue, q.Code, q.Provider = "XSHE", "Z.000007", "prefix"
	hit, err := d.Resolve(ctx, q)
	if err != nil {
		log.Fatal(err)
	}
	raw, err := hit.CodeFor("suffix")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(hit.ID, hit.Instrument.Code, raw)
}

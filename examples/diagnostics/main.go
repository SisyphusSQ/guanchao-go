// 只打印查询的公开元数据，不打印价格、私有游标或请求内容。
package main

import (
	"encoding/json"
	"log"
	"os"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func request() (guanchao.Selection, guanchao.Scope, model.Provenance) {
	sel := guanchao.Selection{Source: "example-feed", Method: model.MethodCustom}
	dates := model.DateRange{Start: "2024-04-01", End: "2024-04-02"}
	scope := guanchao.Scope{Market: "CN", Venue: "XSHE", Asset: "stock", Granularity: "day", Dates: &dates}
	meta := model.Provenance{Source: sel.Source, Method: sel.Method, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: "CN", Dates: &dates}}
	return sel, scope, meta
}

func main() {
	sel, scope, meta := request()
	lag := 15 * time.Minute
	meta.Delay = &lag
	// 合成行只展示与诊断相关的列。来源明示未定稿且成交额缺报。
	row := stock.DailyInput{Version: "daily-v3", Status: stock.Provisional, Amount: model.Value{Missing: model.MissingPlaceholder, Unit: model.UnitCurrency, Currency: model.CurrencyCNY}}
	result := model.Result[stock.DailyInput]{Meta: meta, Completeness: model.Partial,
		Records:  []model.Record[stock.DailyInput]{{Value: row}},
		Failures: []model.Failure{{Coverage: meta.Coverage, Err: model.NewError(model.ErrNotCovered, guanchao.ErrTruncated)}}}
	report, err := guanchao.Diagnose(sel, scope, result, result.Err())
	if err != nil {
		log.Fatal(err)
	}
	if err := json.NewEncoder(os.Stdout).Encode(report); err != nil {
		log.Fatal(err)
	}
}

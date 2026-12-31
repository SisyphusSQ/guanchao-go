// 用合成的收盘价表演示只实现一种查询能力的外部 Provider。
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const source = "example-archive"

type lookup struct {
	ID  model.InstrumentID
	Day model.Date
}

func describe(q lookup) (guanchao.Scope, error) {
	if err := q.ID.Validate(); err != nil {
		return guanchao.Scope{}, err
	}
	return guanchao.Scope{
		Market: q.ID.Market, Venue: q.ID.Venue, Asset: q.ID.Asset, Granularity: "day",
		Dates: &model.DateRange{Start: q.Day, End: q.Day},
	}, nil
}

// 这份示例只读本地表。来源用人民币元表示每股收盘价。
type archive map[lookup]string

func (a archive) FetchPage(ctx context.Context, q lookup, cursor string) (guanchao.Page[model.Value], error) {
	if err := ctx.Err(); err != nil {
		return guanchao.Page[model.Value]{}, err
	}
	if cursor != "" {
		return guanchao.Page[model.Value]{}, model.ErrInvalidRequest
	}
	result := model.Result[model.Value]{
		Completeness: model.Complete,
		Meta: model.Provenance{
			Source: source, Method: model.MethodCustom, Origin: model.OriginRaw, Precision: model.PrecisionDate,
			Coverage: model.Coverage{Market: q.ID.Market, Dates: &model.DateRange{Start: q.Day, End: q.Day}},
		},
	}
	if raw, ok := a[q]; ok {
		price, err := model.ParseValue(raw, model.UnitCurrency, model.CurrencyCNY)
		if err != nil {
			return guanchao.Page[model.Value]{}, model.NewError(model.ErrParse, err)
		}
		result.Records = []model.Record[model.Value]{{Value: price}}
	}
	return guanchao.Page[model.Value]{Result: result}, nil
}

func main() {
	id, err := guanchao.NewInstrumentID("CN", "XSHE", "stock", "000001")
	if err != nil {
		log.Fatal(err)
	}
	q := lookup{ID: id, Day: "2024-04-01"}
	endpoint := guanchao.NewEndpoint[lookup, model.Value]("example.close", describe)
	client := guanchao.NewClient()
	scope, err := describe(q)
	if err != nil {
		log.Fatal(err)
	}
	table := archive{q: "12.30"}
	if err := guanchao.Register(client, endpoint, source, model.MethodCustom, []guanchao.Scope{scope}, table); err != nil {
		log.Fatal(err)
	}
	selection := guanchao.Selection{Source: source, Method: model.MethodCustom}
	result, err := guanchao.Query(context.Background(), client, endpoint, selection, q)
	if err != nil {
		log.Fatal(err)
	}
	for _, row := range result.Records {
		fmt.Println(result.Meta.Source, q.ID.Code, q.Day, row.Value.Number, row.Value.Currency)
	}
}

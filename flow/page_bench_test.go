package flow

import (
	"context"
	"strconv"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// 只比较构造后的单票单日取页，按日期、证券交错存放合成观察值。
func BenchmarkSecurityFlowPage(b *testing.B) {
	var rows []OrderFlow
	for i := range 30 {
		day, _ := model.Date("2025-05-01").AddDays(i)
		for j := range 200 {
			rows = append(rows, OrderFlow{
				ID:    model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: model.AssetStock, Code: strconv.Itoa(j)},
				Point: FlowPoint{Date: day}, Frequency: Daily, Definition: OrderDefinition{Band: "sample"},
			})
		}
	}
	source, err := NewSecurityFlowSource("demo", 10, rows...)
	if err != nil {
		b.Fatal(err)
	}
	scan := *source
	scan.positions = nil
	q := SecurityFlowRequest{ID: rows[0].ID, Dates: dayRange(rows[0].Point.Date), Band: "sample", Frequency: Daily}
	for name, s := range map[string]*SecurityFlowSource{"scan": &scan, "index": source} {
		b.Run(name, func(b *testing.B) {
			for range b.N {
				p, err := s.FetchPage(context.Background(), q, "")
				if err != nil || len(p.Result.Records) != 1 {
					b.Fatal(err)
				}
			}
		})
	}
}

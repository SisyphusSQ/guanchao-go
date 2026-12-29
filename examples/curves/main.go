// 用自制的两张表复算同日利差。所有曲线和评级均为教学输入。
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/bond"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/table"
)

const header = "date,observed,tenor,yield,unit,published,revised,version,reference\n"

func file(k bond.CurveKey, rows string) bond.CurveFile {
	return bond.CurveFile{CurveKey: k, Reader: strings.NewReader(header + rows), Options: table.Options{Format: table.CSV}}
}

func main() {
	ctx := context.Background()
	gov := bond.CurveKey{Publisher: "example", Family: "government", Market: "CN", Currency: "CNY", Zone: "Asia/Shanghai",
		Kind: bond.GovernmentCurve, YieldType: bond.SpotYield, Convention: "ACT/365F annual close"}
	credit := gov
	credit.Family, credit.Kind, credit.Rating = "industrial", bond.CreditCurve, "AA"
	b, err := bond.ReadCurves("local-curves",
		file(gov, `2024-01-30,2024-01-30,5Y,235,basis_point,2024-01-30,,v1,g1
2024-01-30,2024-01-30,1Y,1.90,percent,2024-01-30,,v1,g1
2024-01-31,2024-01-31,5Y,2.36,percent,2024-01-31,,v1,g2
`),
		file(credit, `2024-01-30,2024-01-30,60M,0.0295,ratio,2024-01-30,,v1,c1
2024-01-31,2024-01-30,5Y,2.95,percent,2024-01-31,,v1,c2
`))
	if err != nil {
		log.Fatal(err)
	}
	q := bond.CurveQuery{CurveKey: gov, Days: []model.Date{"2024-01-30"}, AsOf: time.Date(2024, 2, 1, 0, 0, 0, 0, time.UTC)}
	raw, err := b.Lookup(ctx, q)
	if err != nil {
		log.Fatal(err)
	}
	for _, record := range raw.Records {
		p := record.Value
		fmt.Println(p.Date, p.Tenor, p.Node.Raw, p.Node.Yield.Unit)
	}
	q.CurveKey = credit
	q.Tenor = "5Y"
	q.Days = append(q.Days, "2024-01-31")
	results, err := b.Spreads(ctx, bond.SpreadQuery{CurveQuery: q, Subtract: gov})
	if err != nil && (!errors.Is(err, bond.ErrCurveStale) || len(results.Failures) != 1) {
		log.Fatal(err)
	}
	for _, record := range results.Records {
		p := record.Value
		if p.BasisPoints == nil {
			fmt.Println(p.Left.Date, p.Left.Tenor, "信用曲线观测日", p.Left.Node.Observed, "未更新，利差缺失")
			continue
		}
		fmt.Println(p.Left.Date, p.Left.Tenor, "AA 信用债减国债", p.BasisPoints, "bp")
	}
}

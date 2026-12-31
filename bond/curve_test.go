package bond_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/bond"
	m "github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

func curveKey(rating string) bond.CurveKey {
	k := bond.CurveKey{Market: "CN", Zone: "Asia/Shanghai", Publisher: "sample", Family: "treasury", Kind: bond.GovernmentCurve, Currency: "CNY", YieldType: bond.SpotYield, Convention: "ACT/365F continuous close"}
	if rating != "" {
		k.Family, k.Kind, k.Rating = "company", bond.CreditCurve, rating
	}
	return k
}

const curveColumns = "date,observed,tenor,yield,unit,published,revised,version,reference\n"

func curveFile(k bond.CurveKey, body string) bond.CurveFile {
	return bond.CurveFile{CurveKey: k, Reader: strings.NewReader(curveColumns + body), Options: table.Options{Format: table.CSV}, Placeholders: []string{"NA"}}
}

func readCurves(t *testing.T) *bond.Curves {
	t.Helper()
	b, e := bond.ReadCurves("sample", curveFile(curveKey(""), `2024-01-31,2024-01-31,10Y,3.45,percent,2024-01-31,,A,first
2024-01-31,2024-01-31,1Y,0.0210,ratio,2024-01-31,,A,first
2024-01-31,2024-01-31,30D,0,basis_point,2024-01-31,,A,first
2024-01-31,2024-01-31,1M,-0.2,percent,2024-01-31,,A,first
2024-02-01,2024-02-01,1Y,2.15,percent,2024-02-01,,B,two
`), curveFile(curveKey("AA"), `2024-01-31,2024-01-31,12M,2.700%,percent,2024-01-31,,a,one
2024-01-31,2024-01-31,5Y,240,basis_point,2024-01-31,,a,one
2024-01-31,2024-01-31,1M,0,percent,2024-01-31,,a,one
2024-01-31,2024-01-31,10Y,NA,percent,2024-01-31,,a,one
2024-01-31,2024-01-31,12M,2.65,percent,2024-01-31,2024-02-03T12:00:00+08:00,b,rev
2024-02-01,2024-01-31,1Y,2.7,percent,2024-02-01,,c,mixed
2024-02-01,2024-02-01,3Y,2.8,percent,2024-02-01,,c,mixed
`))
	if e != nil {
		t.Fatal(e)
	}
	return b
}

func TestCurveAndSpread(t *testing.T) {
	ctx := context.Background()
	b := readCurves(t)
	c := gc.NewClient()
	if e := b.RegisterCurves(c); e != nil {
		t.Fatal(e)
	}
	if e := b.RegisterSpreads(c); e != nil {
		t.Fatal(e)
	}
	q := bond.CurveQuery{CurveKey: curveKey(""), Days: []m.Date{"2024-01-31"}, AsOf: asOf("2024-02-02")}
	r, e := gc.Query(ctx, c, bond.CurveEndpoint(), gc.Selection{Source: "sample", Method: m.MethodFile}, q)
	if e != nil || len(r.Records) != 4 || r.Meta.Origin != m.OriginRaw {
		t.Fatal(r, e)
	}
	for i, want := range []bond.Tenor{"1M", "30D", "1Y", "10Y"} {
		if r.Records[i].Value.Tenor != want {
			t.Fatal(r.Records)
		}
	}
	*r.Records[2].Value.Node.Yield.Number = number("99")
	s := bond.SpreadQuery{CurveQuery: q, Subtract: curveKey("AA")}
	v, e := gc.Query(ctx, c, bond.SpreadEndpoint(), gc.Selection{Source: "sample", Method: m.MethodCompute}, s)
	if !errors.Is(e, bond.ErrNodeMissing) || v.Completeness != m.Partial || len(v.Records) != 5 || len(v.Failures) != 3 {
		t.Fatal(v, e)
	}
	for i, want := range []string{"-20", "", "-60", "", ""} {
		p := v.Records[i].Value
		if want == "" && p.BasisPoints != nil || want != "" && (p.BasisPoints == nil || p.BasisPoints.Cmp(number(want)) != 0) {
			t.Fatal(i, p)
		}
	}
	if v.Records[1].Value.Right.Node != nil || v.Records[3].Value.Left.Node != nil || v.Records[4].Value.Right.Node.Yield.Missing != m.MissingPlaceholder {
		t.Fatal(v)
	}
	if p := v.Records[2].Value.Right.Node; p.Row != 2 || p.Tenor != "12M" || p.Raw != "2.700%" {
		t.Fatal(p)
	}
	if _, err := json.Marshal(v); err != nil {
		t.Fatal(err)
	}
	s.CurveKey, s.Subtract = s.Subtract, s.CurveKey
	s.Tenor = "1Y"
	s.Days = []m.Date{"2024-02-01", "2024-01-31", "2024-02-02"}
	v, e = b.Spreads(ctx, s)
	if !errors.Is(e, bond.ErrCurveStale) || !errors.Is(e, bond.ErrCurveMissing) || len(v.Records) != 2 || v.Records[0].Value.BasisPoints.Cmp(number("60")) != 0 ||
		v.Records[1].Value.BasisPoints != nil || v.Records[1].Value.Left.Node.Observed != "2024-01-31" {
		t.Fatal(v, e)
	}
	mixed, e := b.Lookup(ctx, bond.CurveQuery{CurveKey: s.CurveKey, Days: []m.Date{"2024-02-01"}, AsOf: q.AsOf})
	if !errors.Is(e, bond.ErrCurveStale) || len(mixed.Records) != 2 || len(mixed.Failures) != 1 || mixed.Records[1].Value.Node.Observed != "2024-02-01" {
		t.Fatal(mixed, e)
	}
	s.Days = q.Days
	s.AsOf = asOf("2024-02-03")
	v, e = b.Spreads(ctx, s)
	if e != nil || v.Records[0].Value.BasisPoints.Cmp(number("55")) != 0 {
		t.Fatal(v, e)
	}
	s.Tenor = "5Y"
	got, e := b.Lookup(ctx, s.CurveQuery)
	if !errors.Is(e, bond.ErrNodeMissing) || got.Records[0].Value.Node != nil || got.Records[0].Value.Edition.Version != "b" {
		t.Fatal(got, e)
	}
}

func TestCurveGaps(t *testing.T) {
	b := readCurves(t)
	ctx := context.Background()
	q := bond.CurveQuery{CurveKey: curveKey("AA"), Days: []m.Date{"2024-01-31"}, AsOf: asOf("2024-01-31"), Tenor: "12M"}
	if r, e := b.Lookup(ctx, q); !errors.Is(e, m.ErrTimeUncertain) || len(r.Records) > 0 {
		t.Fatal(r, e)
	}
	q.AsOf = asOf("2024-02-02")
	q.Rating = "AAA"
	v, e := b.Spreads(ctx, bond.SpreadQuery{CurveQuery: q, Subtract: curveKey("")})
	if !errors.Is(e, bond.ErrCurveMissing) || len(v.Records) != 1 || v.Records[0].Value.BasisPoints != nil || v.Records[0].Value.Left.Edition != nil || v.Records[0].Value.Right.Node == nil {
		t.Fatal(v, e)
	}
	if _, e := json.Marshal(v); e != nil {
		t.Fatal(e)
	}
	for _, change := range []func(*bond.CurveKey){
		func(k *bond.CurveKey) { k.Zone = "UTC" }, func(k *bond.CurveKey) { k.Currency = "USD" }, func(k *bond.CurveKey) { k.Market = "US" },
		func(k *bond.CurveKey) { k.Convention = "ACT/360 simple" }, func(k *bond.CurveKey) { k.YieldType = bond.ParYield },
	} {
		k := curveKey("")
		change(&k)
		if _, e := b.Spreads(ctx, bond.SpreadQuery{CurveQuery: q, Subtract: k}); !errors.Is(e, bond.ErrCurveBasis) {
			t.Fatal(k, e)
		}
	}
	q.Tenor = "1.5Y"
	if _, e := b.Lookup(ctx, q); !errors.Is(e, bond.ErrTenor) {
		t.Fatal(e)
	}
}

func TestCurveEditions(t *testing.T) {
	const base = "2024-02-01,2024-02-01,1Y,2.10,percent,2024-02-01T16:00:00+08:00,,a,one\n"
	file := func(rows string) (*bond.Curves, error) { return bond.ReadCurves("demo", curveFile(curveKey(""), rows)) }
	if _, e := file(base + strings.Replace(base, "1Y", "12M", 1)); !errors.Is(e, m.ErrVersionConflict) {
		t.Fatal(e)
	}
	if _, e := file(strings.Replace(base, "16:00:00+08:00", "07:00:00+12:00", 1)); e != nil {
		t.Fatal("换算为上海同一日", e)
	}
	if _, e := file(strings.Replace(base, "16:00:00+08:00", "03:59:59+12:00", 1)); !errors.Is(e, m.ErrInvalidTime) {
		t.Fatal(e)
	}
	if _, e := file(strings.Replace(base, "percent", "currency", 1)); !errors.Is(e, m.ErrInvalidUnit) {
		t.Fatal(e)
	}
	q := bond.CurveQuery{CurveKey: curveKey(""), Days: []m.Date{"2024-02-01"}, AsOf: asOf("2024-02-02")}
	b, e := file(base + strings.Replace(base, ",a,", ",b,", 1))
	if e != nil {
		t.Fatal(e)
	}
	if v, e := b.Lookup(context.Background(), q); !errors.Is(e, m.ErrVersionConflict) || v.Completeness != m.Failed {
		t.Fatal(v, e)
	}
	b, e = file(strings.Replace(base, ",,a,", ",2024-02-03,b,", 1))
	if e != nil {
		t.Fatal(e)
	}
	if _, e := b.Lookup(context.Background(), q); !errors.Is(e, bond.ErrHistory) {
		t.Fatal(e)
	}
}

func TestCurveEnvironments(t *testing.T) {
	book := readCurves(t)
	const env = gc.Server | gc.Scheduled
	q := bond.CurveQuery{CurveKey: curveKey("AA"), Days: []m.Date{"2024-01-31"}, Tenor: "1M", AsOf: asOf("2024-02-03")}
	diff := bond.SpreadQuery{CurveQuery: q, Subtract: curveKey("")}
	file := gc.Selection{Source: "sample", Method: m.MethodFile}
	compute := gc.Selection{Source: "sample", Method: m.MethodCompute}
	client := gc.NewClient(gc.WithEnvironment(env))
	if err := book.RegisterCurves(client); err != nil {
		t.Fatal(err)
	}
	if err := book.RegisterSpreadsFor(client, env); err != nil {
		t.Fatal(err)
	}
	if err := gc.Check(client, bond.CurveEndpoint(), file, q); !errors.Is(err, m.ErrUnsupported) {
		t.Fatal("利差不能开放原始节点", err)
	}
	r, err := gc.Query(t.Context(), client, bond.SpreadEndpoint(), compute, diff)
	if !errors.Is(err, bond.ErrNodeMissing) || len(r.Records) != 1 {
		t.Fatal("修订版已删除短端期限", err)
	}
	if v := r.Records[0].Value; v.Left.Node != nil || v.Right.Node == nil || v.BasisPoints != nil {
		t.Fatal("保留国债节点，不从早期版填入信用债")
	}
	client = gc.NewClient(gc.WithEnvironment(env))
	if err := book.RegisterCurvesFor(client, env); err != nil {
		t.Fatal(err)
	}
	if err := book.RegisterSpreadsFor(client, gc.Scheduled); err != nil {
		t.Fatal(err)
	}
	if err := gc.Check(client, bond.SpreadEndpoint(), compute, diff); !errors.Is(err, m.ErrUnsupported) {
		t.Fatal("读取文件不能开放利差计算", err)
	}
	q.AsOf = asOf("2024-02-02")
	before, err := gc.Query(t.Context(), client, bond.CurveEndpoint(), file, q)
	if err != nil || len(before.Records) != 1 || before.Records[0].Value.Node.Yield.Number.Sign() != 0 {
		t.Fatal("修订前真实零值应保留", err)
	}
}

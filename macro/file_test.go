package macro_test

import (
	"context"
	"errors"
	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/macro"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
	"strings"
	"testing"
)

const header = "series,end,published,version,replaces,value,unit,currency,reference\n"

func TestLocalPMI(t *testing.T) {
	ctx := context.Background()
	d := definition()
	d.Region, d.Indicator, d.Measure, d.Seasonal = "CN", macro.ManufacturingPMI, macro.Level, macro.Adjusted
	d.Publisher, d.Name, d.Base, d.Method = "国家统计局", "合成采购经理指数", "临界点50", "模拟输入"
	d.Component = "large"
	d.Code = "sample-pmi"
	d.Ends.End = d.Ends.Start
	s := macro.Sheet{Options: table.Options{Format: table.CSV}, Definitions: map[string]macro.Definition{"large": d}}
	const csv = header + "large,2024-01-31,2024-01-31,one,,52.4%,percent,,example\n"
	r := strings.NewReader(csv)
	if _, err := macro.ReadPMI(ctx, "", r, s); !errors.Is(err, model.ErrUnauthorized) || r.Len() != len(csv) {
		t.Fatal(err)
	}
	if _, err := macro.Read(ctx, macro.PMISource, r, s); !errors.Is(err, model.ErrUnsupported) || r.Len() != len(csv) {
		t.Fatal(err)
	}
	input, err := macro.ReadPMI(ctx, admission.PublishedStatistics, r, s)
	if err != nil {
		t.Fatal(err)
	}
	c := guanchao.NewClient()
	if err = input.RegisterFor(c, guanchao.Local|guanchao.Server); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
	if err = input.Register(c); err != nil {
		t.Fatal(err)
	}
	q := macro.Query{Key: d.Key, Ends: d.Ends, Latest: true}
	sel := guanchao.Selection{Source: macro.PMISource, Method: model.MethodFile}
	if _, err := guanchao.Query(ctx, c, macro.PMIEndpoint(), sel, q); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	sel.Use = admission.PublishedStatistics
	got, err := guanchao.Query(ctx, c, macro.PMIEndpoint(), sel, q)
	if err != nil || len(got.Records) != 1 || got.Records[0].Value.Selected.Value.Number.String() != "52.4" || got.Meta.Method != model.MethodFile {
		t.Fatal(got, err)
	}
	if _, err := guanchao.Query(ctx, c, macro.SeriesEndpoint(), sel, q); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
	d.Unit, d.Currency = model.UnitCurrency, "CNY"
	s.Definitions["large"] = d
	if _, err = macro.ReadPMI(ctx, sel.Use, strings.NewReader(csv), s); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
	d.Unit, d.Currency = model.UnitPercent, ""
	d.Indicator = macro.CPI
	s.Definitions["large"] = d
	if _, err = macro.ReadPMI(ctx, sel.Use, strings.NewReader(csv), s); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
}

func TestFileSeries(t *testing.T) {
	ctx := context.Background()
	d := definition()
	d.Code, d.Indicator, d.Frequency, d.Measure, d.Seasonal = "GDP", macro.GDP, macro.Annual, macro.Level, macro.Unspecified
	d.Name, d.Method, d.Base = "总量", "自编年度", "现价"
	d.Unit, d.Currency = model.UnitHundredMillion, "CNY"
	d.Ends = model.DateRange{Start: "2023-12-31", End: "2023-12-31"}
	s := macro.Sheet{Options: table.Options{Format: table.CSV}, Definitions: map[string]macro.Definition{"year": d}}
	const csv = header + "year,2023-12-31,2024-05-02T09:00:00+08:00,b,a,0.07,hundred_million_currency,CNY,after\n" +
		"year,2023-12-31,2024-02-02T09:00:00+08:00,a,,0.08,hundred_million_currency,CNY,before\n"
	c, err := macro.Read(ctx, "region", strings.NewReader(csv), s)
	if err != nil {
		t.Fatal(err)
	}
	client := guanchao.NewClient()
	if err = c.Register(client); err != nil {
		t.Fatal(err)
	}
	out, err := guanchao.Query(ctx, client, macro.SeriesEndpoint(), guanchao.Selection{Source: "region", Method: model.MethodFile}, macro.Query{Key: d.Key, Ends: d.Ends, Latest: true})
	if err != nil || len(out.Records) != 1 {
		t.Fatal(out, err)
	}
	o := out.Records[0].Value
	v, err := o.Selected.Value.Convert(model.UnitCurrency, nil)
	if err != nil || v.Normalized.Number.String() != "7000000" || o.Period.Start != "2023-01-01" || o.Earlier[0].Version != "a" {
		t.Fatal(o, err)
	}
	for _, tc := range []struct {
		old, repl string
		cause     error
	}{
		{"published", "collected", table.ErrHeader},
		{"hundred_million_currency", "currency", model.ErrUnitMismatch},
		{"year,", "absent,", macro.ErrUnknownSeries},
		{"2024-05-02T09:00:00+08:00", "2024-05-02T09:00:00", model.ErrInvalidTime},
	} {
		bad := strings.NewReader(strings.Replace(csv, tc.old, tc.repl, 1))
		if c, err := macro.Read(ctx, "region", bad, s); c != nil || !errors.Is(err, tc.cause) {
			t.Fatal(tc, err)
		}
	}
}

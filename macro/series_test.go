package macro_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/macro"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func definition() macro.Definition {
	return macro.Definition{
		Key:  macro.Key{Market: "CN", Region: "east", Indicator: macro.IndustrialOutput, Code: "A1", Component: "total", Edition: "class1", Frequency: macro.Monthly, Basis: macro.Current, Measure: macro.YearOnYear, Seasonal: macro.Unadjusted},
		Name: "工业增加值", Publisher: "示例调查", Zone: "Asia/Shanghai", Base: "可比价", Method: "样本工业企业", Unit: model.UnitPercent, Archive: macro.Vintages, Ends: model.DateRange{Start: "2024-01-31", End: "2024-04-30"},
	}
}

func instant(stamp string) model.Publication {
	t, err := model.ParseInstant(stamp)
	if err != nil {
		panic(err)
	}
	return model.Publication{At: &t}
}

func release(day model.Date, raw, stamp string) macro.Release {
	v, err := model.ParseValue(raw, model.UnitPercent, "", "-")
	if err != nil {
		panic(err)
	}
	return macro.Release{End: day, Version: "first", Reference: "sample-1", Value: v, Published: instant(stamp)}
}

func TestVintages(t *testing.T) {
	d := definition()
	first := release("2024-01-31", "-0.8", "2024-02-16T09:30:00+08:00")
	revised := release(first.End, "0.0", "2024-03-01T17:00:00+08:00")
	revised.Version, revised.Replaces, revised.Reference = "revised", "first", "sample-2"
	makeCatalog := func(rows ...macro.Release) *macro.Catalog {
		c, err := macro.NewCatalog("survey", []macro.Series{{Definition: d, Releases: rows}})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	one := makeCatalog(first)
	full := makeCatalog(revised, first, first)
	ctx := context.Background()
	q := macro.Query{Key: d.Key, Ends: model.DateRange{Start: first.End, End: first.End}, AsOf: revised.Published.At.Time().Add(-time.Nanosecond)}
	a, err := one.Lookup(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	*first.Value.Number = model.DecimalFromInt(999)
	b, err := full.Lookup(ctx, q)
	if err != nil || !reflect.DeepEqual(a, b) || len(a.Records) != 1 {
		t.Fatal(a, b, err)
	}
	old := b.Records[0].Value
	if old.Selected.Value.Number.String() != "-0.8" || len(old.Earlier) != 0 {
		t.Fatal(old)
	}
	q.AsOf = q.AsOf.Add(time.Nanosecond)
	now, err := full.Lookup(ctx, q)
	if err != nil || len(now.Records) != 1 {
		t.Fatal(err)
	}
	current := now.Records[0].Value
	if len(current.Earlier) != 1 || current.Earlier[0].Reference != "sample-1" || current.Selected.Version != "revised" || current.Selected.Value.Number.Sign() != 0 {
		t.Fatal(current)
	}
	*current.Earlier[0].Value.Number = model.DecimalFromInt(123)
	*current.Selected.Published.At = model.Instant{}
	q.AsOf, q.Latest = time.Time{}, true
	latest, err := full.Lookup(ctx, q)
	if err != nil || latest.Records[0].Value.Earlier[0].Value.Number.String() != "-0.8" || latest.Records[0].Value.Selected.Published.At.Time().IsZero() {
		t.Fatal(err)
	}
	q.Latest = false
	q.AsOf = first.Published.At.Time().Add(-time.Second)
	r, err := full.Lookup(ctx, q)
	if !errors.Is(err, macro.ErrUnpublished) || len(r.Records) != 0 {
		t.Fatal(r, err)
	}
}

func TestCatalogueAndPeriods(t *testing.T) {
	d := definition()
	row := release("2024-02-29", "7.1", "2024-03-10T10:00:00+08:00")
	empty := release("2024-03-31", "-", "2024-04-10T10:00:00+08:00")
	variants := []macro.Definition{d, d, d, d, d}
	variants[1].Region = "north"
	variants[2].Component = "large"
	variants[3].Basis = macro.YearToDate
	variants[4].Edition = "class2"
	variants[4].Base = "新基期"
	variants[4].Ends.Start = "2024-03-31"
	variants[0].Ends.End = "2024-02-29"
	var inputs []macro.Series
	for i, v := range variants {
		records := []macro.Release{row}
		if i == 4 {
			records = []macro.Release{empty}
		} else if i > 0 {
			records = append(records, empty)
		}
		inputs = append(inputs, macro.Series{Definition: v, Releases: records})
	}
	c, err := macro.NewCatalog("survey", inputs)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Find(macro.Filter{Name: d.Name})) != 5 || len(c.Find(macro.Filter{Key: macro.Key{Region: "east", Component: "total", Edition: "class1"}})) != 2 {
		t.Fatal("筛选未隔离口径")
	}
	client := guanchao.NewClient()
	if err = c.Register(client); err != nil {
		t.Fatal(err)
	}
	q := macro.Query{Key: variants[3].Key, Ends: d.Ends, Latest: true}
	ctx := context.Background()
	out, err := guanchao.Query(ctx, client, macro.SeriesEndpoint(), guanchao.Selection{Source: "survey", Method: model.MethodCustom}, q)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, macro.ErrMissingValue) || !errors.Is(err, macro.ErrPeriod) || len(out.Records) != 2 || len(out.Failures) != 3 {
		t.Fatal(out, err)
	}
	if out.Failures[0].Coverage.Dates.Start != "2024-01-31" || out.Records[0].Value.Period.Start != "2024-01-01" || out.Records[1].Value.Selected.Value.Missing != model.MissingPlaceholder {
		t.Fatal(out)
	}
	q.Key = d.Key
	old, err := c.Lookup(ctx, q)
	if !errors.Is(err, model.ErrPartial) || len(old.Records) != 1 || old.Records[0].Value.Period.Start != "2024-02-01" {
		t.Fatal(old, err)
	}
	q.Ends = model.DateRange{Start: "2024-02-01", End: "2024-02-28"}
	none, err := c.Lookup(ctx, q)
	if err != nil || !none.Empty() {
		t.Fatal(none, err)
	}
	q.Frequency = macro.Quarterly
	if _, err = c.Lookup(ctx, q); !errors.Is(err, macro.ErrFrequency) {
		t.Fatal(err)
	}
	q.Code = "unknown"
	if _, err = c.Lookup(ctx, q); !errors.Is(err, macro.ErrUnknownSeries) {
		t.Fatal(err)
	}
}

func TestDisclosurePrecisionAndArchive(t *testing.T) {
	d := definition()
	d.Frequency = macro.Quarterly
	d.Ends = model.DateRange{Start: "2023-12-31", End: "2024-03-31"}
	prior := release(d.Ends.Start, "-1", "2024-01-19T00:00:00Z")
	current := release(d.Ends.End, "0.1", "2024-04-18T00:00:00Z")
	current.Published = model.Publication{Day: "2024-04-18", Zone: d.Zone}
	ctx := context.Background()
	q := macro.Query{Key: d.Key, Ends: d.Ends, AsOf: time.Date(2024, 4, 18, 15, 59, 59, 0, time.UTC)}
	c, err := macro.NewCatalog("survey", []macro.Series{{Definition: d, Releases: []macro.Release{prior, current}}})
	if err != nil {
		t.Fatal(err)
	}
	r, err := c.Lookup(ctx, q)
	if !errors.Is(err, model.ErrTimeUncertain) || len(r.Records) != 1 || r.Records[0].Value.Period.Start != "2023-10-01" {
		t.Fatal(r, err)
	}
	q.AsOf = q.AsOf.Add(time.Second)
	if r, err = c.Lookup(ctx, q); err != nil || len(r.Records) != 2 || r.Records[1].Value.Period.Start != "2024-01-01" {
		t.Fatal(r, err)
	}
	current.Published = model.Publication{}
	d.Archive = macro.LatestOnly
	last, err := macro.NewCatalog("final", []macro.Series{{Definition: d, Releases: []macro.Release{current}}})
	if err != nil {
		t.Fatal(err)
	}
	q.Ends.Start = q.Ends.End
	if r, err = last.Lookup(ctx, q); !errors.Is(err, macro.ErrArchive) || len(r.Records) > 0 {
		t.Fatal(r, err)
	}
	q.Latest = true
	if _, err = last.Lookup(ctx, q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
	q.AsOf = time.Time{}
	if r, err = last.Lookup(ctx, q); err != nil || len(r.Records) != 1 {
		t.Fatal(r, err)
	}
}

func TestConflict(t *testing.T) {
	d := definition()
	r := release(d.Ends.Start, "5", "2024-02-12T15:00:00+08:00")
	for _, tc := range []struct {
		change func(*macro.Release)
		cause  error
	}{
		{func(v *macro.Release) { v.Version = "other" }, model.ErrVersionConflict},
		{func(v *macro.Release) { v.Version = "new"; v.Replaces = "absent" }, macro.ErrRevision},
		{func(v *macro.Release) {
			v.Version = "new"
			v.Replaces = "first"
			v.Published = instant("2024-02-12T14:59:59+08:00")
		}, macro.ErrRevision},
		{func(v *macro.Release) { v.End = "2024-02-28" }, macro.ErrFrequency},
		{func(v *macro.Release) { v.Value.Unit = model.UnitRatio }, model.ErrUnitMismatch},
	} {
		changed := r
		tc.change(&changed)
		_, err := macro.NewCatalog("survey", []macro.Series{{Definition: d, Releases: []macro.Release{r, changed}}})
		if !errors.Is(err, tc.cause) {
			t.Fatal(tc.cause, err)
		}
	}
	other := d
	other.Base = "新基期"
	if _, err := macro.NewCatalog("survey", []macro.Series{{Definition: d}, {Definition: other}}); !errors.Is(err, model.ErrVersionConflict) {
		t.Fatal(err)
	}
}

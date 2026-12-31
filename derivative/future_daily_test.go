package derivative_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/derivative"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

const (
	shfeHeader  = "交割月份,前结算,今开盘,最高价,最低价,收盘价,结算价,成交手,成交额,持仓手,持仓变化\n"
	czceHeader  = "合约代码,昨结算,今开盘,最高价,最低价,今收盘,今结算,成交量(手),成交额(万元),持仓量,增减量\n"
	cffexHeader = "合约代码,前结算,今开盘,最高价,最低价,今收盘,今结算,成交量,成交金额,持仓量,持仓变化\n"
	gfexHeader  = "合约,前结算价,开盘价,最高价,最低价,收盘价,结算价,成交量,成交额,持仓量,持仓量变化\n"
)

var futuresSource = guanchao.Selection{Source: "own-files", Method: model.MethodFile}

func futureFile(venue model.Venue, body string) derivative.FutureFile {
	return derivative.FutureFile{FutureReport: derivative.FutureReport{
		FutureDay: derivative.FutureDay{Venue: venue, Product: "T", Date: "2024-06-17"},
		Reference: "synthetic", Version: "first", Published: model.Publication{Day: "2024-06-17", Zone: "Asia/Shanghai"},
		VolumeBasis: derivative.SingleSided, PositionBasis: derivative.SingleSided},
		Reader: strings.NewReader(body), Options: table.Options{Format: table.CSV}, PriceUnit: "元/吨"}
}

func book(t *testing.T, data derivative.Data, files ...derivative.FutureFile) *derivative.Futures {
	t.Helper()
	b, err := derivative.ReadFutures(context.Background(), futuresSource.Source, catalog(t, data), files...)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestFutureDailyMarkets(t *testing.T) {
	// 五张表分别提供不同列顺序和写法。成交金额是原表金额，不从收盘倒算。
	cases := []struct {
		venue                   model.Venue
		header, raw, code, tail string
	}{
		{model.VenueSHFE, shfeHeader, "2409", "T2409", `2409,96,98,110,96,106,104,"1,234",19.2300,850,-22`},
		{model.VenueINE, shfeHeader, "2409", "T2409", `2409,96,98,110,96,106,104,1234,19.2300,850,-22`},
		{model.VenueCZCE, czceHeader, "T409", "T409", `T409,96,98,110,96,106,104,1234,19.2300,850,-22`},
		{model.VenueCFFEX, strings.Replace(cffexHeader, "今收盘,今结算", "今结算,今收盘", 1), "T2409", "T2409", `T2409,96,98,110,96,104,106,1234,19.2300,850,-22`},
		{model.VenueGFEX, gfexHeader, "T2409", "T2409", `T2409,96,98,110,96,106,104,1234,19.2300,850,-22`},
	}
	var inputs []derivative.FutureFile
	var data derivative.Data
	for _, tc := range cases {
		c := fixture(tc.venue, tc.code, "2024-09")
		data.Contracts = append(data.Contracts, c)
		data.Rules = append(data.Rules, terms(c))
		inputs = append(inputs, futureFile(tc.venue, tc.header+tc.tail))
	}
	ctx := context.Background()
	b := book(t, data, inputs...)
	client := guanchao.NewClient()
	if err := b.RegisterDaily(client); err != nil {
		t.Fatal(err)
	}
	for i, tc := range cases {
		q := derivative.DailyQuery{FutureDay: inputs[i].FutureDay, Code: tc.code, AsOf: instant(t, "2024-06-18T00:00:00+08:00").Time()}
		v, err := guanchao.Query(ctx, client, derivative.FutureDailyEndpoint(), futuresSource, q)
		if err != nil || len(v.Records) != 1 || v.Meta.Method != model.MethodFile {
			t.Fatal(tc.venue, v, err)
		}
		bar := v.Records[0].Value
		amount, err := bar.Amount.Convert(model.UnitCurrency, nil)
		if err != nil || bar.Spec.Key != data.Contracts[i].Key || bar.RawCode != tc.raw || bar.Open.String() != "98" ||
			bar.Close.String() != "106" || bar.Settlement.String() != "104" || bar.PreviousSettlement.String() != "96" ||
			bar.Volume.Number.String() != "1234" || bar.Volume.Unit != model.UnitLot || bar.OpenInterest.Number.String() != "850" ||
			bar.InterestChange.Number.String() != "-22" || bar.Amount.Number.String() != "19.2300" || amount.Normalized.Number.String() != "192300" {
			t.Fatal(tc.venue, bar, amount, err)
		}
		if _, err := json.Marshal(v); err != nil {
			t.Fatal(err)
		}
	}
	q := derivative.DailyQuery{FutureDay: inputs[0].FutureDay, AsOf: instant(t, "2024-06-20T12:00:00Z").Time()}
	if err := guanchao.Check(client, derivative.FutureDailyEndpoint(), guanchao.Selection{Source: "s29", Method: model.MethodFile}, q); !errors.Is(err, admission.ErrPending) {
		t.Fatal("不得启用待核的交易所文件", err)
	}
	if _, err := derivative.ReadFutures(ctx, "s29", catalog(t, data), inputs[0]); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
}

func TestFutureDailyRevisionsAndRules(t *testing.T) {
	ctx := context.Background()
	c := fixture(model.VenueINE, "T2409", "2024-09")
	old, current := terms(c), terms(c)
	old.Valid.End = "2024-06-16"
	old.OpenInterest = "双边"
	current.Valid.Start = "2024-06-17"
	current.Version = "current"
	first := futureFile(c.ID.Venue, strings.Replace(shfeHeader, "结算价", "结算参考价", 1)+"2409,96,98,110,96,106,102,1234,19.23,850,-22")
	first.ReferenceOnly = true
	at := instant(t, "2024-06-17T15:03:00+08:00")
	first.Published = model.Publication{At: &at}
	later := futureFile(c.ID.Venue, shfeHeader+"2409,96,98,110,96,106,104,1234,19.23,850,-22")
	release := instant(t, "2024-06-17T16:01:30+08:00")
	later.Published = model.Publication{At: &release}
	later.Version = "final"
	data := derivative.Data{Contracts: []derivative.Contract{c}, Rules: []derivative.Rule{old, current}}
	b := book(t, data, later, first)
	q := derivative.DailyQuery{FutureDay: first.FutureDay, AsOf: at.Time()}
	at = release
	v, err := b.Daily(ctx, q)
	if !errors.Is(err, derivative.ErrSettlementMissing) || !errors.Is(err, model.ErrPartial) || len(v.Records) != 1 {
		t.Fatal("参考价不能填入结算", v, err)
	}
	quote := v.Records[0].Value
	if quote.Spec.Rule.Version != "current" || quote.ReferencePrice.String() != "102" || quote.Settlement != nil || quote.Close.String() != "106" ||
		v.Failures[0].Instrument == nil || *v.Failures[0].Instrument != c.ID {
		t.Fatal(quote, v.Failures)
	}
	q.AsOf = release.Time()
	v, err = b.Daily(ctx, q)
	if err != nil || v.Records[0].Value.Version != "final" || v.Records[0].Value.Settlement.String() != "104" || v.Records[0].Value.ReferencePrice != nil {
		t.Fatal(v, err)
	}
	q.Date = "2024-06-16"
	if _, err := b.Daily(ctx, q); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal("不能拿其他交易日补缺", err)
	}
}

func TestFutureDailyCoverage(t *testing.T) {
	ctx := context.Background()
	near := fixture(model.VenueCZCE, "T409", "2024-09")
	next := fixture(model.VenueCZCE, "T410", "2024-10")
	other := fixture(model.VenueCFFEX, "T2409", "2024-09")
	data := derivative.Data{Contracts: []derivative.Contract{near, next, other}, Rules: []derivative.Rule{terms(near), terms(next), terms(other)}}
	partial := futureFile(near.ID.Venue, czceHeader+"T409,80,,,,,--,0,0,0,+0\nT410,100,98,110,96,106,104,1234,19,850,-22\nT410,100,98,110,96,106,102,1234,19,850,-22")
	bad := futureFile(other.ID.Venue, strings.Replace(cffexHeader, "今结算", "新结算", 1))
	good := futureFile(model.VenueCZCE, czceHeader+"T409,100,98,110,96,106,104,1234,19,850,-22")
	good.Date = "2024-06-14"
	dce := futureFile(model.VenueDCE, "unsupported")
	b := book(t, data, partial, bad, good, dce)
	client := guanchao.NewClient()
	if err := b.RegisterDaily(client); err != nil {
		t.Fatal(err)
	}
	q := derivative.DailyQuery{FutureDay: partial.FutureDay, AsOf: instant(t, "2024-06-19T14:00:00Z").Time()}
	got, err := b.Daily(ctx, q)
	if !errors.Is(err, model.ErrVersionConflict) || !errors.Is(err, derivative.ErrSettlementMissing) || len(got.Records) != 1 ||
		got.Records[0].Value.Volume.Number.Sign() != 0 || got.Records[0].Value.Close != nil || got.Records[0].Value.Settlement != nil {
		t.Fatal(got, err)
	}
	qs := []derivative.DailyQuery{q, q, q}
	qs[0].FutureDay = bad.FutureDay
	qs[1].FutureDay = good.FutureDay
	qs[2].FutureDay = dce.FutureDay
	items, err := guanchao.QueryBatch(ctx, client, derivative.FutureDailyEndpoint(), futuresSource, qs,
		guanchao.Pagination[derivative.DailyQuery, derivative.FutureDaily]{Key: func(v derivative.FutureDaily) string { return v.Spec.ID.Code + v.Spec.Month }})
	var detail *derivative.FutureError
	if !errors.Is(err, model.ErrPartial) || !errors.Is(items[0].Err, table.ErrHeader) || !errors.As(items[0].Err, &detail) || detail.Venue != model.VenueCFFEX ||
		items[1].Err != nil || len(items[1].Result.Records) != 1 || !errors.Is(items[2].Err, model.ErrUnsupported) {
		t.Fatal(items, detail, err)
	}
}

func TestFutureDailyRejectInvalidEvidence(t *testing.T) {
	c := fixture(model.VenueSHFE, "T2409", "2024-09")
	data := derivative.Data{Contracts: []derivative.Contract{c}, Rules: []derivative.Rule{terms(c)}}
	for _, tc := range []struct {
		name   string
		change func(*derivative.FutureFile)
		want   error
	}{
		{"units", func(f *derivative.FutureFile) { f.PriceUnit = "元/千克" }, model.ErrUnitMismatch},
		{"count", func(f *derivative.FutureFile) { f.PositionBasis = derivative.DoubleSided }, model.ErrUnitMismatch},
		{"date", func(f *derivative.FutureFile) { f.Published.Day = "2024-06-16" }, model.ErrInvalidTime},
		{"fraction", func(f *derivative.FutureFile) {
			f.Reader = strings.NewReader(shfeHeader + "2409,1,1,1,1,1,1,1.5,10,9,0")
		}, model.ErrInvalidValue},
		{"malformed", func(f *derivative.FutureFile) {
			f.Reader = strings.NewReader(shfeHeader + `2409,1,1,1,1,1,1,"1,2",10,9,0`)
		}, model.ErrParse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := futureFile(c.ID.Venue, shfeHeader+"2409,1,1,1,1,1,1,1,10,9,0")
			tc.change(&f)
			q := derivative.DailyQuery{FutureDay: f.FutureDay, AsOf: instant(t, "2024-06-20T12:00:00Z").Time()}
			got, err := book(t, data, f).Daily(context.Background(), q)
			if !errors.Is(err, tc.want) || len(got.Records) != 0 {
				t.Fatal(got, err)
			}
		})
	}
}
func TestFutureDailyCountingAndExcerpt(t *testing.T) {
	ctx := context.Background()
	c := fixture(model.VenueSHFE, "T2409", "2024-09")
	rule := terms(c)
	rule.OpenInterest = "双边"
	data := derivative.Data{Contracts: []derivative.Contract{c}, Rules: []derivative.Rule{rule}}
	makeFile := func() derivative.FutureFile {
		f := futureFile(c.ID.Venue, shfeHeader+"2409,100,100,102,96,100,98,200,10,40,-10")
		f.VolumeBasis, f.PositionBasis = derivative.DoubleSided, derivative.DoubleSided
		return f
	}
	full := makeFile()
	q := derivative.DailyQuery{FutureDay: full.FutureDay, AsOf: instant(t, "2024-06-20T12:00:00Z").Time()}
	got, err := book(t, data, full).Daily(ctx, q)
	if err != nil || got.Records[0].Value.OpenInterest.Number.String() != "40" ||
		got.Records[0].Value.Volume.Number.String() != "200" || got.Records[0].Value.InterestChange.Number.String() != "-10" {
		t.Fatal("历史双边值不能折半", got, err)
	}
	missing := makeFile()
	missing.VolumeBasis = ""
	got, err = book(t, data, missing).Daily(ctx, q)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, derivative.ErrCountingMissing) || got.Records[0].Value.VolumeBasis != "" {
		t.Fatal("成交口径缺失", got, err)
	}
	excerpt := makeFile()
	excerpt.Excerpt = true
	got, err = book(t, data, excerpt).Daily(ctx, q)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, derivative.ErrReportExcerpt) || got.Records[0].Value.Settlement.String() != "98" {
		t.Fatal("有结算的摘录仍然只有部分覆盖", got, err)
	}
}

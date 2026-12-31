package derivative_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/derivative"
	"github.com/SisyphusSQ/guanchao-go/v2/fund"
	"github.com/SisyphusSQ/guanchao-go/v2/index"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// 日期、代号、挂牌组合、成交和报价均为自制数据，规格对照见 docs/options.md。
type optionFixture struct {
	catalog derivative.Data
	data    derivative.OptionData
	q       derivative.OptionChainQuery
}

func optionSample(t *testing.T, venue model.Venue) *optionFixture {
	t.Helper()
	f := &optionFixture{}
	f.q = derivative.OptionChainQuery{Venue: venue, Product: "test", Date: "2024-06-17", ExpiryMonth: "2024-06",
		AsOf: instant(t, "2024-06-17T17:00:00+08:00").Time()}
	switch venue {
	case model.VenueXSHG:
		f.q.Target.ETF = &derivative.ETFReference{Share: fund.ShareKey{Market: model.MarketCN, Product: "fund50", Share: "listed"},
			Instrument: model.InstrumentID{Market: model.MarketCN, Venue: venue, Asset: model.AssetETF, Code: "510050"}}
	case model.VenueCFFEX:
		f.q.Target.Index = &index.Key{Market: model.MarketCN, Compiler: "CSI", Code: "000300", Version: "sample", Kind: index.Price, Currency: model.CurrencyCNY}
	case model.VenueSHFE:
		underlying := fixture(venue, "cu2407", "2024-07").Key
		underlying.Product = "cu"
		f.q.Target.Future = &underlying
	}
	return f
}

func optionNumber(t *testing.T, raw string) model.Decimal {
	t.Helper()
	d, err := model.ParseDecimal(raw)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func optionValue(t *testing.T, raw string, unit model.Unit, currency model.Currency) *model.Value {
	t.Helper()
	v, err := model.ParseValue(raw, unit, currency)
	if err != nil {
		t.Fatal(err)
	}
	return &v
}

func (f *optionFixture) add(t *testing.T, code string, right derivative.OptionRight, strike, adjustment string, expiry model.Date) {
	t.Helper()
	month := string(expiry)[:7]
	if f.q.Target.Future != nil {
		month = f.q.Target.Future.Month
	}
	c := fixture(f.q.Venue, code, month)
	c.ID.Asset, c.Product, c.LastTrading, c.Expiry = model.AssetOption, f.q.Product, expiry, expiry
	r := terms(c)
	r.Option = &derivative.OptionTerms{Right: right, Strike: optionNumber(t, strike), Adjustment: adjustment, Target: f.q.Target,
		Style: derivative.European, TradingCode: code + "-" + adjustment}
	switch f.q.Venue {
	case model.VenueXSHG:
		r.Tick, r.PriceUnit, r.MultiplierUnit, r.Multiplier = optionNumber(t, "0.0001"), "元/份", "份/张", model.DecimalFromInt(10000)
		if adjustment == "A" {
			r.Multiplier = model.DecimalFromInt(10265)
		}
	case model.VenueCFFEX:
		r.Tick, r.PriceUnit, r.MultiplierUnit, r.Multiplier = optionNumber(t, "0.2"), "指数点", "元/点", model.DecimalFromInt(100)
		r.Settlement = "现金交割"
	case model.VenueSHFE:
		r.Option.Style, r.Tick, r.Multiplier = derivative.American, model.DecimalFromInt(2), model.DecimalFromInt(5)
		r.Settlement = "一手对应月份铜期货"
	}
	if len(f.catalog.Contracts) == 0 {
		session := calendar.Session{Kind: calendar.Continuous, Period: span(t, "2024-06-17T09:00:00", "2024-06-17T15:00:00")}
		f.catalog.Schedules = []derivative.Schedule{schedule(c, day(f.q.Date, calendar.Open, session))}
	}
	f.catalog.Contracts = append(f.catalog.Contracts, c)
	f.catalog.Rules = append(f.catalog.Rules, r)
	ref := derivative.OptionReference{Key: c.Key, Date: f.q.Date, RuleVersion: r.Version, PriceUnit: r.PriceUnit, Reference: "synthetic"}
	unit, amount := model.UnitContract, "900.00"
	switch f.q.Venue {
	case model.VenueXSHG:
		amount = "90000.00"
	case model.VenueSHFE:
		unit, amount = model.UnitLot, "90.00"
	}
	quantity := optionValue(t, "3", unit, "")
	quote := derivative.OptionQuote{OptionReference: ref, At: instant(t, "2024-06-17T10:00:00.123+08:00"), Available: instant(t, "2024-06-17T10:01:00+08:00"),
		Bids: []derivative.OptionLevel{{Number: 2, Price: testNumber(1)}, {Number: 1, Price: testNumber(2), Quantity: quantity}},
		Asks: []derivative.OptionLevel{{Number: 1, Price: testNumber(4)}}, Last: testNumber(3),
		Totals: derivative.OptionTotals{Volume: quantity, Amount: optionValue(t, amount, model.UnitCurrency, model.CurrencyCNY), VolumeBasis: derivative.SingleSided}}
	if f.q.Venue == model.VenueSHFE {
		quote.Bids[0].Price, quote.Bids[1].Price, quote.Asks[0].Price, quote.Last = testNumber(2), testNumber(4), testNumber(8), testNumber(6)
	}
	f.data.Quotes = append(f.data.Quotes, quote)
	pub := instant(t, "2024-06-17T16:00:00+08:00")
	f.data.Dailies = append(f.data.Dailies, derivative.OptionDaily{OptionReference: ref, Published: model.Publication{At: &pub}, Close: testNumber(5), Settlement: testNumber(6)})
}

func (f *optionFixture) options(t *testing.T) *derivative.Options {
	t.Helper()
	book, err := derivative.NewOptions("my-options", catalog(t, f.catalog), f.data)
	if err != nil {
		t.Fatal(err)
	}
	return book
}

func (f *optionFixture) single() derivative.OptionQuery {
	return derivative.OptionQuery{Key: f.catalog.Contracts[0].Key, AsOf: f.q.AsOf, Date: f.q.Date}
}

func TestOptionClasses(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		venue               model.Venue
		strike, month, last string
		style               derivative.ExerciseStyle
	}{
		{model.VenueXSHG, "2.500", "2024-06", "3", derivative.European},
		{model.VenueCFFEX, "4000", "2024-06", "3", derivative.European},
		{model.VenueSHFE, "70000", "2024-07", "6", derivative.American},
	} {
		t.Run(string(tc.venue), func(t *testing.T) {
			f := optionSample(t, tc.venue)
			f.add(t, "C", derivative.Call, tc.strike, derivative.StandardSeries, "2024-06-26")
			f.add(t, "P", derivative.Put, tc.strike, derivative.StandardSeries, "2024-06-26")
			f.q.RequireSettlement = true
			got, err := f.options(t).Chain(ctx, f.q)
			if err != nil || len(got.Records) != 1 || got.Meta.Origin != model.OriginDerived {
				t.Fatal(got, err)
			}
			row := got.Records[0].Value
			if row.Strike.String() != tc.strike || row.Series.Month != tc.month || !row.Series.Target.Equal(f.q.Target) ||
				row.Call.Spec.Rule.Option.Style != tc.style || row.Call.Spec.ID.Code != "C" || row.Put.Spec.ID.Code != "P" {
				t.Fatal(row)
			}
			if row.Call.Quote.Bids[0].Number != 1 || row.Call.Quote.Bids[1].Number != 2 || row.Call.TradingTime.TradingDay != f.q.Date ||
				row.Put.Quote.Last.String() != tc.last || row.Put.Daily.Close.String() != "5" || row.Put.Daily.Settlement.String() != "6" {
				t.Fatal(row.Call, row.Put)
			}
			if _, err := json.Marshal(got); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestOptionSeriesIdentity(t *testing.T) {
	ctx := context.Background()
	f := optionSample(t, model.VenueXSHG)
	for _, adj := range []string{"B", "A", derivative.StandardSeries} {
		f.add(t, "C-"+adj, derivative.Call, "2.4350", adj, "2024-06-26")
		f.add(t, "P-"+adj, derivative.Put, "2.435", adj, "2024-06-26")
	}
	f.add(t, "C10", derivative.Call, "10", "A", "2024-06-26")
	f.add(t, "P10", derivative.Put, "10.0", "A", "2024-06-26")
	f.add(t, "C-other", derivative.Call, "2.435", "A", "2024-06-27")
	f.add(t, "P-other", derivative.Put, "2.435", "A", "2024-06-27")
	f.add(t, "C-A", derivative.Call, "2.435", "A", "2024-07-24")
	f.add(t, "P-A", derivative.Put, "2.435", "A", "2024-07-24")
	c := catalog(t, f.catalog)
	q := query(t, f.catalog.Contracts[0])
	q.Code = "C-A"
	if _, err := c.Resolve(ctx, q); !errors.Is(err, model.ErrAmbiguousCode) {
		t.Fatal("同码异月仍需月份消歧", err)
	}
	b := f.options(t)
	got, err := b.Chain(ctx, f.q)
	if err != nil || len(got.Records) != 5 {
		t.Fatal(got, err)
	}
	for i, adj := range []string{"A", "B", derivative.StandardSeries} {
		row := got.Records[i].Value
		if row.Series.Adjustment != adj || row.Call.Spec.ID.Code != "C-"+adj || row.Put.Spec.ID.Code != "P-"+adj ||
			row.Call.Spec.Rule.Option.Strike.String() != "2.4350" || row.Put.Spec.Rule.Option.Strike.String() != "2.435" {
			t.Fatal("调整批次或原始精度丢失", row)
		}
	}
	if got.Records[0].Value.Call.Spec.Rule.Multiplier.String() != "10265" || got.Records[3].Value.Strike.String() != "10" ||
		got.Records[4].Value.Series.Expiry != "2024-06-27" {
		t.Fatal("行权价未按数值排序或混入异日合约", got)
	}
	f.q.ExpiryMonth, f.q.Expiry, f.q.Adjustment = "2024-07", "2024-07-24", "A"
	july, err := b.Chain(ctx, f.q)
	if err != nil || len(july.Records) != 1 || july.Records[0].Value.Call.Spec.Month != "2024-07" || july.Records[0].Value.Put.Spec.Month != "2024-07" {
		t.Fatal(july, err)
	}
	f.q.ExpiryMonth, f.q.Expiry, f.q.Date = "2024-06", "2024-06-26", "2024-06-27"
	f.q.AsOf = instant(t, "2024-06-27T20:00:00+08:00").Time()
	if expired, err := b.Chain(ctx, f.q); !errors.Is(err, derivative.ErrInactive) || len(expired.Records) != 0 {
		t.Fatal("过期合约不可借用后续月份", expired, err)
	}
}

func TestOptionGaps(t *testing.T) {
	ctx := context.Background()
	f := optionSample(t, model.VenueXSHG)
	f.add(t, "C", derivative.Call, "2.50", "A", "2024-06-26")
	f.add(t, "P", derivative.Put, "2.500", "B", "2024-06-26")
	f.add(t, "P", derivative.Put, "2.50", "A", "2024-07-24")
	f.data.Quotes[0].Bids[1].Price = nil
	f.data.Quotes[0].Asks = nil
	f.q.Depth, f.q.Adjustment = 2, "A"
	got, err := f.options(t).Chain(ctx, f.q)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, derivative.ErrOptionSide) || !errors.Is(err, derivative.ErrOptionDepth) ||
		len(got.Records) != 1 || len(got.Failures) != 3 {
		t.Fatal(got, err)
	}
	row := got.Records[0].Value
	if row.Put != nil || row.Call.Quote.Bids[0].Price != nil || row.Call.Quote.Bids[1].Number != 2 || len(row.Call.Quote.Asks) > 0 ||
		!slices.Equal(row.Call.Gaps, []derivative.DepthGap{{Side: derivative.Bid, From: 1, To: 1}, {Side: derivative.Ask, From: 1, To: 2}}) {
		t.Fatal("缺价不能前移、补零或跨系列", row)
	}
	for _, failure := range got.Failures {
		var cause *derivative.OptionError
		if !errors.As(failure.Err, &cause) || cause.Series.Adjustment != "A" || cause.Strike.Cmp(row.Strike) != 0 ||
			(cause.Right == derivative.Put) != (cause.Gap == nil) {
			t.Fatal("缺口无法定位", failure)
		}
	}
	if _, err := json.Marshal(got); err != nil {
		t.Fatal(err)
	}
	f.data.Quotes = f.data.Quotes[1:]
	one, err := f.options(t).Contract(ctx, f.single())
	if !errors.Is(err, derivative.ErrOptionQuote) || one.Records[0].Value.Quote != nil || one.Records[0].Value.Daily == nil {
		t.Fatal("缺整张报价时保留日表", one, err)
	}
}

func TestOptionClientAndSummary(t *testing.T) {
	ctx := context.Background()
	f := optionSample(t, model.VenueCFFEX)
	f.add(t, "C", derivative.Call, "4000", derivative.StandardSeries, "2024-06-21")
	f.add(t, "P", derivative.Put, "4000", derivative.StandardSeries, "2024-06-21")
	series := derivative.OptionSeries{Venue: f.q.Venue, Product: f.q.Product, Target: f.q.Target,
		Month: "2024-06", Expiry: "2024-06-21", Adjustment: derivative.StandardSeries}
	f.data.Summaries = []derivative.OptionSummary{{Series: series, Date: f.q.Date, Reference: "synthetic-summary", Published: f.data.Dailies[0].Published,
		Totals: derivative.OptionTotals{Volume: optionValue(t, "1000", model.UnitLot, ""), VolumeBasis: derivative.DoubleSided,
			OpenInterest: optionValue(t, "40", model.UnitLot, ""), PositionBasis: derivative.DoubleSided}}}
	b := f.options(t)
	client := guanchao.NewClient()
	for _, register := range []func(*guanchao.Client) error{b.RegisterContracts, b.RegisterChains, b.RegisterSummaries} {
		if err := register(client); err != nil {
			t.Fatal(err)
		}
	}
	selected := guanchao.Selection{Source: "my-options", Method: model.MethodCustom}
	*f.data.Quotes[0].Totals.Volume.Number = model.DecimalFromInt(10)
	*f.data.Summaries[0].Totals.Volume.Number = model.DecimalFromInt(0)
	f.data.Quotes[0].Bids[1].Price = nil
	got, err := guanchao.Query(ctx, client, derivative.OptionChainEndpoint(), selected, f.q)
	if err != nil || len(got.Records) != 1 {
		t.Fatal(got, err)
	}
	call := got.Records[0].Value.Call
	if call.CatalogSource != source.Source || call.Source != selected.Source || call.Quote.Totals.VolumeBasis != derivative.SingleSided ||
		call.Quote.Totals.Volume.Number.String() != "3" || call.Quote.Totals.Amount.Number.String() != "900.00" ||
		call.Quote.Totals.OpenInterest != nil || call.Daily.Totals.OpenInterest != nil {
		t.Fatal("口径串用", call)
	}
	call.Spec.Rule.Option.Target.Index.Version = "changed"
	*call.Quote.Bids[0].Price = model.DecimalFromInt(20)
	*call.Quote.Totals.Volume.Number = model.DecimalFromInt(100)
	*call.Daily.Settlement = model.DecimalFromInt(200)
	one, err := guanchao.Query(ctx, client, derivative.OptionContractEndpoint(), selected, f.single())
	if err != nil || len(one.Records) != 1 {
		t.Fatal(one, err)
	}
	leg := one.Records[0].Value
	if !leg.Spec.Rule.Option.Target.Equal(f.q.Target) || leg.Quote.Bids[0].Price.String() != "2" ||
		leg.Quote.Totals.Volume.Number.String() != "3" || leg.Daily.Settlement.String() != "6" {
		t.Fatal("输入或输出污染了已装载原件", leg)
	}
	sq := derivative.OptionSummaryQuery{Series: series, Date: f.q.Date, AsOf: f.q.AsOf}
	summary, err := guanchao.Query(ctx, client, derivative.OptionSummaryEndpoint(), selected, sq)
	if err != nil || len(summary.Records) != 1 {
		t.Fatal(summary, err)
	}
	totals := summary.Records[0].Value.Totals
	if totals.OpenInterest.Number.String() != "40" || totals.Volume.Number.String() != "1000" || totals.VolumeBasis != derivative.DoubleSided {
		t.Fatal(totals)
	}
	sq.Series.Adjustment = "A"
	if other, err := b.Summary(ctx, sq); !errors.Is(err, model.ErrNotCovered) || len(other.Records) > 0 {
		t.Fatal("无汇总时不借用其他系列", other, err)
	}
}

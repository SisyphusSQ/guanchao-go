package derivative_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/derivative"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

var (
	source      = guanchao.Selection{Source: "my-contracts", Method: model.MethodCustom}
	publication = model.Publication{Day: "2024-01-02", Zone: "Asia/Shanghai"}
	june        = model.DateRange{Start: "2024-06-01", End: "2024-06-30"}
)

func instant(t *testing.T, text string) model.Instant {
	t.Helper()
	v, err := model.ParseInstant(text)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func fixture(venue model.Venue, code, month string) derivative.Contract {
	id := model.InstrumentID{Market: "CN", Venue: venue, Asset: "future", Code: code}
	return derivative.Contract{Key: derivative.Key{ID: id, Product: "T", Month: month, Kind: derivative.Listed},
		Listed: "2024-01-08", LastTrading: model.Date(month + "-15"), Expiry: model.Date(month + "-16"), Published: publication, Reference: "synthetic"}
}

func terms(c derivative.Contract) derivative.Rule {
	return derivative.Rule{Key: c.Key, Valid: june, Published: publication, Version: "initial", Reference: "synthetic",
		Multiplier: model.DecimalFromInt(10), MultiplierUnit: "吨/手", Tick: model.DecimalFromInt(2), PriceUnit: "元/吨", Currency: model.CurrencyCNY,
		OpenInterest: "单边", Settlement: "实物交割"}
}

func catalog(t *testing.T, data derivative.Data) *derivative.Catalog {
	t.Helper()
	c, err := derivative.NewCatalog(source.Source, data)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func query(t *testing.T, c derivative.Contract) derivative.ContractQuery {
	return derivative.ContractQuery{Market: c.ID.Market, Venue: c.ID.Venue, Asset: c.ID.Asset, Date: "2024-06-17", AsOf: instant(t, "2024-06-19T16:00:00+08:00").Time()}
}

func TestContractIdentity(t *testing.T) {
	ctx := context.Background()
	near := fixture(model.VenueCZCE, "T409", "2024-09")
	far := fixture(model.VenueCZCE, "T409", "2034-09")
	next := fixture(model.VenueCZCE, "T410", "2024-10")
	near.Aliases = []string{"T-SEP", "T-SEP"}
	other := fixture(model.VenueDCE, "T409", "2024-09")
	option := fixture(model.VenueCZCE, "T409", "2024-09")
	option.ID.Asset = model.AssetOption
	option.Underlying = &near.ID
	data := derivative.Data{Contracts: []derivative.Contract{next, other, far, option, near, near}}
	for _, row := range data.Contracts {
		data.Rules = append(data.Rules, terms(row))
	}
	c := catalog(t, data)
	near.Aliases[0] = "changed"
	client := guanchao.NewClient()
	if err := c.RegisterContracts(client); err != nil {
		t.Fatal(err)
	}
	q := query(t, near)
	list, err := guanchao.Query(ctx, client, derivative.ContractEndpoint(), source, q)
	if err != nil || len(list.Records) != 3 || list.Records[0].Value.Month != "2024-09" || list.Records[2].Value.Month != "2034-09" {
		t.Fatal("目录按月份和资产分开", list, err)
	}
	q.Code = near.ID.Code
	var choices *derivative.ContractError
	if _, err := c.Resolve(ctx, q); !errors.Is(err, model.ErrAmbiguousCode) || !errors.As(err, &choices) || len(choices.Candidates) != 2 {
		t.Fatal("缩写不应猜年代", err)
	}
	q.Month = far.Month
	chosen, err := c.Resolve(ctx, q)
	if err != nil || chosen.Key != far.Key {
		t.Fatal("完整月份消歧", chosen, err)
	}
	q.Code, q.Month = "T-SEP", ""
	mapped, err := c.Resolve(ctx, q)
	if err != nil || mapped.Key != near.Key {
		t.Fatal("别名", mapped, err)
	}
	q.Code = "t-sep"
	if _, err := c.Resolve(ctx, q); !errors.Is(err, model.ErrCodeNotFound) {
		t.Fatal("未声明的大小写变形", err)
	}
	for _, row := range []derivative.Contract{other, option} {
		q = query(t, row)
		q.Code = row.ID.Code
		got, err := c.Resolve(ctx, q)
		if err != nil || got.Key != row.Key {
			t.Fatal("同代码跨所或跨资产串行", got, err)
		}
	}
}

func TestRuleCoverage(t *testing.T) {
	a := fixture(model.VenueSHFE, "T2409", "2024-09")
	b := fixture(model.VenueSHFE, "T2410", "2024-10")
	first := terms(a)
	corrected := terms(a)
	corrected.Version = "later"
	corrected.Published = model.Publication{Day: "2024-06-20", Zone: "Asia/Shanghai"}
	corrected.Tick = model.DecimalFromInt(1)
	c := catalog(t, derivative.Data{Contracts: []derivative.Contract{a, b}, Rules: []derivative.Rule{corrected, first}})
	ctx := context.Background()
	q := query(t, a)
	got, err := c.Contracts(ctx, q)
	var detail *derivative.ContractError
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, derivative.ErrRuleMissing) || !errors.As(err, &detail) || detail.Key != b.Key ||
		len(got.Records) != 2 || got.Records[0].Value.Rule.Version != "initial" || got.Records[1].Value.Rule != nil {
		t.Fatal("规则缺失不应移借其他月份", got, err)
	}
	q.Code = a.ID.Code
	q.AsOf = instant(t, "2024-06-21T09:00:00+08:00").Time()
	if _, err := c.Resolve(ctx, q); !errors.Is(err, derivative.ErrRuleConflict) {
		t.Fatal("重叠生效的不同规则", err)
	}
	q.Date = "2024-09-16"
	if _, err := c.Resolve(ctx, q); !errors.Is(err, derivative.ErrInactive) {
		t.Fatal("到期前已经停止交易", err)
	}
	q.Date = "2024-01-03"
	if _, err := c.Resolve(ctx, q); !errors.Is(err, derivative.ErrInactive) {
		t.Fatal("尚未上市", err)
	}
	q.Code, q.Date, q.Month = "", "2024-06-03", "409"
	if _, err := c.Contracts(ctx, q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal("短年作为完整月份", err)
	}
}

func TestNonMonthly(t *testing.T) {
	metal := derivative.Contract{Key: derivative.Key{ID: model.InstrumentID{Market: "CN", Venue: "SGE", Asset: "metal", Code: "Test+D"}, Kind: derivative.Deferred, Product: "Test"}, Reference: "synthetic", Published: publication}
	spot := metal
	spot.ID.Code, spot.Kind = "Test", derivative.Spot
	continuous := metal
	continuous.ID = model.InstrumentID{Market: "SG", Venue: "XDEMO", Asset: "future", Code: "T-main"}
	continuous.Kind = derivative.Continuous
	perpetual := continuous
	perpetual.ID.Code, perpetual.Kind = "T-perp", derivative.Perpetual
	data := derivative.Data{Contracts: []derivative.Contract{metal, spot, continuous, perpetual}, Rules: []derivative.Rule{terms(metal), terms(spot), terms(perpetual)}}
	c := catalog(t, data)
	ctx := context.Background()
	for _, row := range data.Contracts {
		q := query(t, row)
		q.Code = row.ID.Code
		result, err := c.Resolve(ctx, q)
		if err != nil || result.Key != row.Key || (result.Rule == nil) != (row.Kind == derivative.Continuous) {
			t.Fatal(result, err)
		}
		if _, err := json.Marshal(result); err != nil {
			t.Fatal("无到期日的序列化", err)
		}
	}
	q := query(t, continuous)
	q.Code = continuous.ID.Code
	result, err := c.Contracts(ctx, q)
	if err != nil || len(result.Records) != 1 || result.Records[0].Meta == nil || result.Records[0].Meta.Origin != model.OriginDerived || result.Records[0].Value.Reference != continuous.Reference {
		t.Fatal("供应商连续标识须保留定义出处和派生标记", result, err)
	}
	_, err = c.Session(ctx, derivative.SessionQuery{Key: continuous.Key, At: instant(t, "2024-06-17T12:00:00Z"), AsOf: query(t, continuous).AsOf})
	if !errors.Is(err, derivative.ErrContinuous) {
		t.Fatal("主连没有独立可交易场次", err)
	}
	if err := model.ValidateMarketVenue("US", model.VenueCZCE); err == nil {
		t.Fatal("已知场所跨市场")
	}
}

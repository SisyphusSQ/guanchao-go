package etf_test

import (
	"errors"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/etf"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestBookEnvironments(t *testing.T) {
	d, data, p := fixture(t, "XSHE")
	b := book(t, d, data)
	q := etf.Query{Listing: p.Listing, Days: []model.Date{day}, AsOf: p.AsOf}
	raw := gc.Selection{Source: "demo-book", Method: model.MethodCustom}
	compute := gc.Selection{Source: "demo-book", Method: model.MethodCompute}
	paths := []struct {
		name     string
		local    func(*gc.Client) error
		register func(*gc.Client, gc.Environment) error
		check    func(*gc.Client) error
	}{
		{"quote", b.RegisterQuote, b.RegisterQuoteFor, func(c *gc.Client) error {
			return gc.Check(c, etf.QuoteEndpoint(), raw, etf.QuoteQuery{Query: q, Kind: etf.Daily})
		}},
		{"shares", b.RegisterShares, b.RegisterSharesFor, func(c *gc.Client) error { return gc.Check(c, etf.SharesEndpoint(), raw, q) }},
		{"reference", b.RegisterReference, b.RegisterReferenceFor, func(c *gc.Client) error { return gc.Check(c, etf.ReferenceEndpoint(), raw, q) }},
		{"premium", b.RegisterPremium, b.RegisterPremiumFor, func(c *gc.Client) error { return gc.Check(c, etf.PremiumEndpoint(), compute, intraday(p)) }},
	}
	const env = gc.Server | gc.Scheduled
	for _, path := range paths {
		t.Run(path.name, func(t *testing.T) {
			for _, declared := range []gc.Environment{gc.Local, gc.Server, gc.Scheduled, env} {
				c := gc.NewClient(gc.WithEnvironment(env))
				var err error
				if declared == gc.Local {
					err = path.local(c)
				} else {
					err = path.register(c, declared)
				}
				if err != nil {
					t.Fatal(err)
				}
				for _, other := range paths {
					err := other.check(c)
					if declared == env && path.name == other.name {
						if err != nil {
							t.Fatal("已声明用途的端点应可用", err)
						}
					} else if !errors.Is(err, model.ErrUnsupported) {
						t.Fatal("不能借用其他端点或不完整的环境声明", declared, other.name, err)
					}
				}
			}
		})
	}
}

func TestBookServerWithoutReference(t *testing.T) {
	d, data, p := fixture(t, "XSHG")
	b := book(t, d, etf.Data{Quotes: data.Quotes[1:]})
	const env = gc.Server | gc.Scheduled
	c := gc.NewClient(gc.WithEnvironment(env))
	for _, register := range []func(*gc.Client, gc.Environment) error{b.RegisterSharesFor, b.RegisterReferenceFor} {
		if err := register(c, env); !errors.Is(err, model.ErrUnsupported) {
			t.Fatal("缺报端点不得注册", err)
		}
	}
	if err := b.RegisterPremiumFor(c, env); err != nil {
		t.Fatal(err)
	}
	sel := gc.Selection{Source: "demo-book", Method: model.MethodCompute}
	if err := gc.Check(c, etf.PremiumEndpoint(), sel, p); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal("只有盘中价格不能声明收盘", err)
	}
	q := intraday(p)
	q.NAV = p.NAV
	r, err := gc.Query(t.Context(), c, etf.PremiumEndpoint(), sel, q)
	if !errors.Is(err, model.ErrNotCovered) || r.Completeness != model.Partial || len(r.Records) != 1 {
		t.Fatal("应保留原报和缺报原因", err)
	}
	if v := r.Records[0].Value; v.Quote == nil || v.Ratio != nil || v.NAV != nil || v.IOPV != nil {
		t.Fatal("不得借用正式净值代替 IOPV")
	}
	q.Instrument.Venue = "XSHE"
	if err := gc.Check(c, etf.PremiumEndpoint(), sel, q); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal("上海报价不覆盖深圳", err)
	}
}

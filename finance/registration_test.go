package finance_test

import (
	"errors"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/finance"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// 每个子项只声明一个端点，共用资料或同一来源都不能放大查询范围。
func checkFinanceRegistration[Q, T any](t *testing.T, name string, local func(*gc.Client) error, register func(*gc.Client, gc.Environment) error, ep *gc.Endpoint[Q, T], sel gc.Selection, q Q) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		env := gc.Server | gc.Scheduled
		for _, restricted := range []func(*gc.Client) error{local, func(c *gc.Client) error { return register(c, gc.Server) }} {
			c := gc.NewClient(gc.WithEnvironment(env))
			if err := restricted(c); err != nil {
				t.Fatal(err)
			}
			if err := gc.Check(c, ep, sel, q); !errors.Is(err, model.ErrUnsupported) {
				t.Fatal("不能按不完整的用途声明分派", err)
			}
		}
		c := gc.NewClient(gc.WithEnvironment(env))
		if err := register(c, env); err != nil {
			t.Fatal(err)
		}
		for _, capability := range c.Capabilities(sel.Source) {
			if capability.Name != name || capability.Method != sel.Method || capability.Builtin {
				t.Fatal("开放了未声明的端点或接入方式", capability)
			}
		}
		result, err := gc.Query(t.Context(), c, ep, sel, q)
		if err != nil || len(result.Records) != 1 {
			t.Fatal("已授权资料应可读", err, len(result.Records))
		}
	})
}

func TestFinanceRegistrationByEnvironment(t *testing.T) {
	income := sheet(finance.IncomeStatement, amount(finance.Revenue, "100"))
	b := newBook(t, income,
		sheet(finance.BalanceSheet, amount(finance.Assets, "80"), amount(finance.Liabilities, "20")),
		sheet(finance.CashFlowStatement, amount(finance.OperatingCash, "3")))
	idx := newIndex(t, income.Filing)
	sel := gc.Selection{Source: "my-reports", Method: model.MethodCustom}
	cut := instant("2024-04-17T12:00:00+08:00").Time()
	query := finance.FilingQuery{Report: report(), Kind: finance.IncomeStatement, AsOf: cut}
	checkFinanceRegistration(t, "finance.versions", idx.Register, idx.RegisterFor, finance.FilingEndpoint(), sel, query)
	checkFinanceRegistration(t, "finance.statements", b.RegisterStatements, b.RegisterStatementsFor, finance.StatementEndpoint(), sel, query)
	checkFinanceRegistration(t, "finance.snapshot", b.RegisterSnapshots, b.RegisterSnapshotsFor, finance.SnapshotEndpoint(), sel, finance.SnapshotQuery{Report: report(), AsOf: cut})

	sel.Method = model.MethodCompute
	period := finance.PeriodQuery{Report: report(), AsOf: cut, Account: finance.Revenue, Metrics: []finance.PeriodMetric{finance.Quarter}}
	checkFinanceRegistration(t, "finance.periods", b.RegisterPeriods, b.RegisterPeriodsFor, finance.PeriodEndpoint(), sel, period)
	checkFinanceRegistration(t, "finance.ratios", b.RegisterRatios, b.RegisterRatiosFor, finance.RatioEndpoint(), sel, ratioQuery(finance.DebtRatio))

	d, err := finance.NewDisclosures("company", syntheticTimeline())
	if err != nil {
		t.Fatal(err)
	}
	sel = gc.Selection{Source: "company", Method: model.MethodCustom}
	disclosure := finance.DisclosureQuery{Report: report(), AsOf: cut}
	checkFinanceRegistration(t, "finance.guidance", d.RegisterGuidance, d.RegisterGuidanceFor, finance.GuidanceEndpoint(), sel, disclosure)
	checkFinanceRegistration(t, "finance.flash", d.RegisterFlash, d.RegisterFlashFor, finance.FlashEndpoint(), sel, disclosure)

	vq := valuationQuery("2024-04-18", finance.PE)
	prices, err := finance.NewValuations("own", []finance.ReportedValuation{{
		ValuationKey: vq.ValuationKey, Metric: finance.PE, Value: val(11, model.UnitRatio), Definition: "上年归母净利润", Version: "v1", Reference: "own-1", Published: exact("2024-04-18T15:05:00+08:00"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	sel.Source = "own"
	checkFinanceRegistration(t, "finance.valuation", prices.Register, prices.RegisterFor, finance.ValuationEndpoint(), sel, vq)
}

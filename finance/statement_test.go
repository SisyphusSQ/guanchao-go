package finance_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/finance"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func amount(a finance.Account, s string) finance.Line {
	return finance.Line{Label: a.Label(), Column: finance.Current, Raw: s, Unit: model.UnitCurrency, Currency: model.CurrencyCNY}
}

func sheet(kind finance.Kind, items ...finance.Line) finance.Sheet {
	f := edition("v1", "", "2024-04-15T17:05:00+08:00")
	f.Kind = kind
	return finance.Sheet{Filing: f, Lines: items}
}

func newBook(t *testing.T, sheets ...finance.Sheet) *finance.Book {
	t.Helper()
	b, err := finance.NewBook("my-reports", sheets)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSnapshotTraceAndUnits(t *testing.T) {
	assets := amount(finance.Assets, "1.85")
	assets.Unit = model.UnitTenThousand
	cost := amount(finance.Cost, "900")
	cost.Account, cost.Label, cost.Mapping = finance.Cost, "主营成本合计", "该合成报表仅有一项营业成本"
	prev := amount(finance.Revenue, "3200")
	prev.Column = finance.Comparative
	prev.Period = model.DateRange{Start: "2023-01-01", End: "2023-03-31"}
	balance := sheet(finance.BalanceSheet, assets, amount(finance.Liabilities, "10000"), amount(finance.Equity, "8500"))
	income := sheet(finance.IncomeStatement, amount(finance.Revenue, "3400"), cost, prev, amount(finance.NetProfit, "0"))
	cash := sheet(finance.CashFlowStatement, amount(finance.OperatingCash, "-45.00"), amount(finance.OpeningCash, "100"), amount(finance.ClosingCash, "55.00"))
	b := newBook(t, balance, income, cash, balance)
	balance.Lines[0].Raw = "99"
	client := guanchao.NewClient()
	if err := b.RegisterStatements(client); err != nil {
		t.Fatal(err)
	}
	if err := b.RegisterSnapshots(client); err != nil {
		t.Fatal(err)
	}
	sel := guanchao.Selection{Source: "my-reports", Method: model.MethodCustom}
	ctx := context.Background()
	q := finance.SnapshotQuery{Report: report(), Latest: true}
	r, err := guanchao.Query(ctx, client, finance.SnapshotEndpoint(), sel, q)
	if err != nil || len(r.Records) != 1 {
		t.Fatalf("snapshot %v", err)
	}
	s := r.Records[0].Value
	if _, err := json.Marshal(r); err != nil {
		t.Fatalf("摘要包含无法导出的来源 %v", err)
	}
	for a, want := range map[finance.Account]string{finance.Assets: "18500", finance.Liabilities: "10000", finance.Equity: "8500", finance.NetProfit: "0", finance.OperatingCash: "-45", finance.Revenue: "3400", finance.Cost: "900"} {
		got := s.Highlights[a]
		n, err := model.ParseDecimal(want)
		if err != nil || got.Amount == nil || got.Amount.Normalized.Number.Cmp(n) != 0 || got.Amount.Normalized.Currency != model.CurrencyCNY || s.Filings[a.Kind()].Version != "v1" {
			t.Fatalf("金额或出处错误 %s", a)
		}
	}
	if s.Highlights[finance.Assets].Period.Start != "2024-03-31" || s.Highlights[finance.Assets].Source.Unit != model.UnitTenThousand || s.Highlights[finance.Cost].Source.Label != cost.Label {
		t.Fatal("原字段、单位或期末时点丢失")
	}
	for _, tc := range []struct {
		account finance.Account
		column  finance.Column
		period  model.DateRange
	}{
		{finance.Revenue, finance.Comparative, prev.Period},
		{finance.OperatingCash, finance.Current, report().Period},
		{finance.OpeningCash, finance.Current, model.DateRange{Start: "2024-01-01", End: "2024-01-01"}},
	} {
		req := finance.FilingQuery{Report: q.Report, Latest: true, Kind: tc.account.Kind()}
		data, err := guanchao.Query(ctx, client, finance.StatementEndpoint(), sel, req)
		if err != nil {
			t.Fatal(err)
		}
		item, err := data.Records[0].Value.Find(tc.account, tc.column)
		wire, encodeErr := json.Marshal(item.Source)
		var source finance.Line
		if encodeErr != nil || json.Unmarshal(wire, &source) != nil || source != item.Source {
			t.Fatalf("原始期间不能回读 %s", tc.account)
		}
		if err != nil || item.Period != tc.period {
			t.Fatalf("期间错误 %s: %v", tc.account, err)
		}
	}
}

func TestBlankAndConflictingRows(t *testing.T) {
	special := finance.Line{Label: "已赚保费", Column: finance.Current, Raw: "17", Mapping: "来源为保险业务"}
	undisclosed := amount(finance.AdminExpenses, "未披露")
	undisclosed.Absence = finance.Undisclosed
	na := amount(finance.ResearchExpenses, "—")
	na.Absence = finance.NotApplicable
	zero := amount(finance.NetProfit, "0")
	badUnit := amount(finance.FinanceExpenses, "10")
	badUnit.Currency = "USD"
	in := sheet(finance.IncomeStatement, amount(finance.Cost, ""), undisclosed, na, zero, special, badUnit, amount(finance.Revenue, "100"), amount(finance.Revenue, "200"))
	q := finance.FilingQuery{Report: report(), Kind: in.Filing.Kind, Latest: true}
	r, err := newBook(t, in).Statement(context.Background(), q)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, finance.ErrLineConflict) || !errors.Is(err, finance.ErrUnmapped) || !errors.Is(err, model.ErrInvalidCurrency) {
		t.Fatalf("诊断缺失 %v", err)
	}
	s := r.Records[0].Value
	if len(r.Failures) != 4 || len(s.Issues) != 4 || s.Issues[0].Position != 5 || s.Issues[0].Line.Mapping != special.Mapping {
		t.Fatal("失败行定位异常")
	}
	for a, want := range map[finance.Account]finance.Absence{finance.Cost: finance.Blank, finance.AdminExpenses: finance.Undisclosed, finance.ResearchExpenses: finance.NotApplicable} {
		item, err := s.Find(a, finance.Current)
		if err != nil || item.Source.Absence != want || item.Amount != nil {
			t.Fatalf("缺失语义被改写 %s", a)
		}
	}
	item, err := s.Find(finance.NetProfit, finance.Current)
	if err != nil || item.Amount == nil || item.Amount.Normalized.Number.Sign() != 0 {
		t.Fatal("零未保留")
	}
	if _, err := s.Find(finance.Revenue, finance.Current); !errors.Is(err, finance.ErrLineConflict) {
		t.Fatal(err)
	}
	if _, err := s.Find(finance.ParentProfit, finance.Current); !errors.Is(err, finance.ErrMissingLine) {
		t.Fatal(err)
	}
}

func TestMissingAndChangingStatements(t *testing.T) {
	ctx := context.Background()
	a := sheet(finance.BalanceSheet, amount(finance.Assets, "100"))
	b := sheet(finance.IncomeStatement, amount(finance.NetProfit, "5"))
	correction := sheet(finance.IncomeStatement, amount(finance.NetProfit, "4"))
	correction.Filing = edition("v2", "v1", "2024-04-25T17:00:00+08:00")
	correction.Filing.Kind = finance.IncomeStatement
	book := newBook(t, a, b, correction)
	q := finance.SnapshotQuery{Report: report(), AsOf: instant("2024-04-20T00:00:00Z").Time()}
	r, err := book.Snapshot(ctx, q)
	if !errors.Is(err, finance.ErrMissingStatement) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || len(r.Records[0].Value.Filings) != 2 || r.Failures[0].Object != "cash_flow" {
		t.Fatalf("缺现金流量表 %v", err)
	}
	if _, ok := r.Records[0].Value.Highlights[finance.OperatingCash]; ok {
		t.Fatal("缺报补零")
	}
	q.AsOf = instant("2024-04-26T00:00:00Z").Time()
	if r, err := book.Snapshot(ctx, q); !errors.Is(err, finance.ErrFilingConflict) || len(r.Records) != 0 {
		t.Fatal("拼接不同版号")
	}
	q.Version = "v1"
	if r, err := book.Snapshot(ctx, q); !errors.Is(err, finance.ErrMissingStatement) || r.Records[0].Value.Version != "v1" {
		t.Fatal("无法回查旧版")
	}
	alternative := sheet(finance.BalanceSheet, amount(finance.Assets, "101"))
	if _, err := newBook(t, a, alternative).Statement(ctx, finance.FilingQuery{Report: report(), Latest: true, Kind: finance.BalanceSheet}); !errors.Is(err, finance.ErrFilingConflict) {
		t.Fatal("未识别冲突的同版来源")
	}
}

func TestInvalidAndCompetingColumns(t *testing.T) {
	direct := amount(finance.Revenue, "18")
	direct.Column, direct.Period = finance.SingleQuarter, report().Period
	comparative := amount(finance.Revenue, "99")
	comparative.Column = finance.Comparative
	conflict := amount(finance.Cost, "?")
	renamed := amount(finance.Cost, "90")
	renamed.Account, renamed.Mapping, renamed.Label = finance.Cost, "来源口径已确认", "更名成本"
	wrong := amount(finance.Assets, "111")
	wrong.Account, wrong.Mapping = finance.OperatingProfit, "错表"
	zero := amount(finance.NetProfit, "0")
	zero.Absence = finance.Undisclosed
	in := sheet(finance.IncomeStatement, direct, comparative, conflict, renamed, wrong, zero)
	q := finance.FilingQuery{Report: report(), Kind: in.Filing.Kind, Latest: true}
	r, err := newBook(t, in).Statement(context.Background(), q)
	if !errors.Is(err, finance.ErrIncomparable) || !errors.Is(err, model.ErrInvalidValue) || len(r.Failures) != 5 {
		t.Fatal(err)
	}
	s := r.Records[0].Value
	if len(s.Items) != 1 || s.Items[0].Source != direct {
		t.Fatal("错表、冲突、无比较期或矛盾的空值进入结果")
	}
	if _, err := s.Find(finance.Cost, finance.Current); !errors.Is(err, finance.ErrLineConflict) {
		t.Fatal(err)
	}
}

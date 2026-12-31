package credit_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/macro"
	c "github.com/SisyphusSQ/guanchao-go/v2/macro/credit"
	m "github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

const (
	jan  m.Date = "2024-01-31"
	feb  m.Date = "2024-02-29"
	data        = "月份,委托,总额,信托\n甲月,-1,3,4.02\n乙月,,,\n注,合成分解,,\n"
)

func flowFile() c.Sheet {
	col := func(i c.Item) c.Column {
		return c.Column{Axis: c.Axis{Item: i}, Kind: c.Flow, Unit: m.UnitHundredMillion}
	}
	return c.Sheet{Reader: strings.NewReader(data), Options: table.Options{Format: table.CSV},
		Publisher: "示例", Region: "全国", Edition: "A", Method: "合成范围甲", Archive: macro.Vintages,
		Version: "a", Reference: "表一", Published: m.Publication{Day: "2024-02-15", Zone: "Asia/Shanghai"},
		Layout: c.Layout{Label: "月份", Note: "合成分解", Columns: map[string]c.Column{"总额": col(c.SocialTotal), "委托": col(c.EntrustedLoans), "信托": col(c.TrustLoans)},
			Rows:      map[string]c.Axis{"甲月": {End: jan}, "乙月": {End: feb, Reserved: true}},
			Partition: c.Partition{Reference: "示例附表", Parts: []c.Item{c.EntrustedLoans, c.TrustLoans}}}}
}

func q(i c.Item, k c.Kind) c.Query {
	return c.Query{Key: c.Key{Item: i, Kind: k, Region: "全国", Edition: "A"}, Ends: m.DateRange{Start: jan, End: jan}, Latest: true}
}

func TestRevisionsAndTotals(t *testing.T) {
	ctx := context.Background()
	a, b := flowFile(), flowFile()
	b.Version, b.Reference, b.Published.Day = "b", "表二", "2024-03-14"
	b.Layout.Rows["乙月"] = c.Axis{End: feb}
	b.Reader = strings.NewReader("月份,总额,信托,委托\n甲月,30200,4.02,-1\n乙月,0,,0\n注,合成分解,,\n")
	b.Layout.Columns["总额"] = c.Column{Axis: c.Axis{Item: c.SocialTotal}, Kind: c.Flow, Unit: m.UnitTenThousand}
	b.Replaces = map[c.Position]string{}
	for _, i := range []c.Item{c.SocialTotal, c.TrustLoans, c.EntrustedLoans} {
		b.Replaces[c.Position{Item: i, Kind: c.Flow, End: jan}] = "a"
	}
	book, err := c.Read(ctx, "test", b, a)
	if err != nil {
		t.Fatal(err)
	}
	a.Layout.Partition.Parts[0] = c.BankLoans
	query := q(c.SocialTotal, c.Flow)
	query.Latest = false
	query.AsOf = time.Date(2024, 3, 13, 15, 59, 0, 0, time.UTC)
	first, err := book.Reconcile(ctx, query)
	if err != nil || first.Difference.String() != "-2000000" || len(first.Total.Earlier) != 0 || first.Total.Selected.Original.Column != 3 {
		t.Fatalf("初版 %+v %v", first, err)
	}
	query.AsOf = query.AsOf.Add(time.Minute)
	if _, err = book.Lookup(ctx, query); !errors.Is(err, m.ErrTimeUncertain) {
		t.Fatal(err)
	}
	query.AsOf = query.AsOf.Add(24 * time.Hour)
	later, err := book.Reconcile(ctx, query)
	if err != nil || later.Difference.Sign() != 0 || len(later.Total.Earlier) != 1 {
		t.Fatal(later, err)
	}
	old, now := later.Total.Earlier[0], later.Total.Selected
	if old.Reference != "表一" || old.Original.Raw != "3" || now.Reference != "表二" || now.Original.Unit != m.UnitTenThousand || now.Original.Column != 2 || now.Value.Number.String() != "302000000" {
		t.Fatal(old, now)
	}
	query.Ends = m.DateRange{Start: feb, End: feb}
	if _, err = book.Reconcile(ctx, query); !errors.Is(err, c.ErrIncomparable) || !errors.Is(err, macro.ErrMissingValue) {
		t.Fatal(err)
	}
	query.Item = c.EntrustedLoans
	r, err := book.Lookup(ctx, query)
	if err != nil || r.Records[0].Value.Selected.Value.Number.Sign() != 0 {
		t.Fatal(r, err)
	}
}

func balanceFile() c.Sheet {
	s := flowFile()
	s.Layout = c.Layout{Label: "项目", Rows: map[string]c.Axis{"余额": {Item: c.SocialTotal}, "机构": {Item: c.BankLoans}, "广义货币": {Item: c.M2}, "狭义货币": {Item: c.M1}},
		Columns: map[string]c.Column{
			"甲月存量": {Axis: c.Axis{End: jan}, Kind: c.Stock, Unit: m.UnitTrillion},
			"甲月同比": {Axis: c.Axis{End: jan}, Kind: c.StockYoY, Unit: m.UnitPercent},
			"乙月存量": {Axis: c.Axis{End: feb, Reserved: true}, Kind: c.Stock, Unit: m.UnitTrillion}},
		Placeholders: []string{"—"}}
	s.Reader = strings.NewReader("项目,甲月存量,甲月同比,乙月存量\n余额,0.04,3.1%,\n机构,1.25,—,\n广义货币,4.1,0,\n狭义货币,1.1,-2.3%,\n")
	return s
}

func TestStockAndMoney(t *testing.T) {
	ctx := context.Background()
	book, err := c.Read(ctx, "privatebook", balanceFile(), flowFile())
	if err != nil {
		t.Fatal(err)
	}
	cli := gc.NewClient()
	if err := book.RegisterCredit(cli); err != nil {
		t.Fatal(err)
	}
	if err := book.RegisterMoney(cli); err != nil {
		t.Fatal(err)
	}
	sel := gc.Selection{Source: "privatebook", Method: m.MethodFile}
	for _, test := range []struct {
		i    c.Item
		k    c.Kind
		want string
	}{
		{c.SocialTotal, c.Stock, "40000000000"}, {c.SocialTotal, c.Flow, "300000000"}, {c.SocialTotal, c.StockYoY, "3.1"},
		{c.BankLoans, c.Stock, "1250000000000"}, {c.M2, c.Stock, "4100000000000"}, {c.M2, c.StockYoY, "0"},
		{c.M1, c.Stock, "1100000000000"}, {c.M1, c.StockYoY, "-2.3"},
	} {
		ep := c.Endpoint()
		if test.i == c.M1 || test.i == c.M2 {
			ep = c.MoneyEndpoint()
		}
		r, err := gc.Query(ctx, cli, ep, sel, q(test.i, test.k))
		if err != nil || r.Meta.Method != m.MethodFile || len(r.Records) != 1 || r.Records[0].Value.Selected.Value.Number.String() != test.want {
			t.Fatal(test, r, err)
		}
	}
	if _, err := gc.Query(ctx, cli, c.Endpoint(), sel, q(c.M2, c.Stock)); !errors.Is(err, m.ErrInvalidRequest) {
		t.Fatal(err)
	}
	if _, err := book.Reconcile(ctx, q(c.SocialTotal, c.Stock)); !errors.Is(err, c.ErrIncomparable) {
		t.Fatal(err)
	}
	r, err := book.Lookup(ctx, q(c.BankLoans, c.StockYoY))
	if !errors.Is(err, macro.ErrMissingValue) || r.Records[0].Value.Selected.Value.Missing != m.MissingPlaceholder {
		t.Fatal(err)
	}
	if _, err := book.Lookup(ctx, q(c.GovernmentBonds, c.Stock)); !errors.Is(err, macro.ErrUnknownSeries) {
		t.Fatal(err)
	}
	other := q(c.M2, c.Stock)
	other.Ends = m.DateRange{Start: feb, End: feb}
	if _, err := book.Lookup(ctx, other); !errors.Is(err, m.ErrNotCovered) {
		t.Fatal(err)
	}
}

func TestLayoutDrift(t *testing.T) {
	for _, input := range []string{
		"月份,委托,总额\n甲月,1,3\n乙月,,\n注,合成分解,\n",
		strings.Replace(data, "总额", "总计", 1),
		strings.Replace(data, "合成分解", "分类变化", 1),
		strings.Replace(data, "乙月,,,", "乙月,0,,", 1),
		strings.Replace(data, "甲月", "乙月", 1),
	} {
		s := flowFile()
		s.Reader = strings.NewReader(input)
		if _, err := c.Read(context.Background(), "privatebook", s); !errors.Is(err, c.ErrLayout) {
			t.Fatal(input, err)
		}
	}
	for _, item := range []c.Item{c.EntrustedLoans, c.SocialTotal, c.BankLoans, c.M1, c.M2} {
		s := flowFile()
		s.Layout.Partition.Parts[1] = item
		if _, err := c.Read(context.Background(), "privatebook", s); !errors.Is(err, c.ErrIncomparable) {
			t.Fatal(item, err)
		}
	}
	if _, err := c.Read(context.Background(), "s18", flowFile()); !errors.Is(err, m.ErrUnsupported) {
		t.Fatal(err)
	}
	s := flowFile()
	s.Published.Day = "2024-01-30"
	if _, err := c.Read(context.Background(), "privatebook", s); !errors.Is(err, m.ErrInvalidTime) {
		t.Fatal(err)
	}
}

func TestDisjointEditions(t *testing.T) {
	ctx := context.Background()
	a, b := flowFile(), flowFile()
	b.Method = "合成范围乙"
	b.Version = "c"
	if _, err := c.Read(ctx, "privatebook", a, b); !errors.Is(err, m.ErrVersionConflict) {
		t.Fatal(err)
	}
	a, b = flowFile(), flowFile()
	b.Method, b.Edition = "合成范围乙", "B"
	delete(b.Layout.Columns, "信托")
	b.Reader = strings.NewReader(strings.Replace(data, "信托", "政府", 1))
	b.Layout.Columns["政府"] = c.Column{Axis: c.Axis{Item: c.GovernmentBonds}, Kind: c.Flow, Unit: m.UnitHundredMillion}
	b.Layout.Partition = c.Partition{}
	book, err := c.Read(ctx, "privatebook", a, b)
	if err != nil {
		t.Fatal(err)
	}
	query := q(c.GovernmentBonds, c.Flow)
	if _, err := book.Lookup(ctx, query); !errors.Is(err, macro.ErrUnknownSeries) {
		t.Fatal(err)
	}
	query.Edition = "B"
	if _, err := book.Lookup(ctx, query); err != nil {
		t.Fatal(err)
	}
	query.Item = c.TrustLoans
	if _, err := book.Lookup(ctx, query); !errors.Is(err, macro.ErrUnknownSeries) {
		t.Fatal(err)
	}
}

func TestCreditFileEnvironments(t *testing.T) {
	const env = gc.Server | gc.Scheduled
	book, err := c.Read(t.Context(), "privatebook", balanceFile())
	if err != nil {
		t.Fatal(err)
	}
	sel := gc.Selection{Source: "privatebook", Method: m.MethodFile}
	paths := []struct {
		local func(*gc.Client) error
		allow func(*gc.Client, gc.Environment) error
		ep    *gc.Endpoint[c.Query, c.Observation]
		item  c.Item
	}{
		{book.RegisterMoney, book.RegisterMoneyFor, c.MoneyEndpoint(), c.M1},
		{book.RegisterCredit, book.RegisterCreditFor, c.Endpoint(), c.BankLoans},
	}
	for i, p := range paths {
		req := q(p.item, c.Stock)
		client := gc.NewClient(gc.WithEnvironment(env))
		if err := p.local(client); err != nil {
			t.Fatal(err)
		}
		if err := gc.Check(client, p.ep, sel, req); !errors.Is(err, m.ErrUnsupported) {
			t.Fatal("默认只声明本机用途", err)
		}
		client = gc.NewClient(gc.WithEnvironment(env))
		if err := p.allow(client, env); err != nil {
			t.Fatal(err)
		}
		other := paths[1-i]
		if err := other.allow(client, gc.Server); err != nil {
			t.Fatal(err)
		}
		if _, err := gc.Query(t.Context(), client, other.ep, sel, q(other.item, c.Stock)); !errors.Is(err, m.ErrUnsupported) {
			t.Fatal("同表不能跨端点借用定时权限", err)
		}
		req.Latest = false
		req.AsOf = time.Date(2024, 2, 15, 4, 0, 0, 0, time.UTC)
		if r, err := gc.Query(t.Context(), client, p.ep, sel, req); !errors.Is(err, m.ErrTimeUncertain) || len(r.Records) != 0 {
			t.Fatal("日期级发布当日不可提前读取", err)
		}
		req.AsOf = req.AsOf.Add(24 * time.Hour)
		req.Ends.End = feb
		r, err := gc.Query(t.Context(), client, p.ep, sel, req)
		if !errors.Is(err, m.ErrPartial) || !errors.Is(err, m.ErrNotCovered) || len(r.Records) != 1 || r.Records[0].Value.Key.Item != p.item || r.Records[0].Value.Selected.End != jan {
			t.Fatal("保留一月原数，预留二月不填充", err)
		}
	}
	creditOnly, err := c.Read(t.Context(), "single", flowFile())
	if err != nil {
		t.Fatal(err)
	}
	if err := creditOnly.RegisterMoneyFor(gc.NewClient(), env); !errors.Is(err, m.ErrNotCovered) {
		t.Fatal(err)
	}
}

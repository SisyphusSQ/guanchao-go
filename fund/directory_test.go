package fund_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/fund"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func dates(first, last model.Date) model.DateRange { return model.DateRange{Start: first, End: last} }
func release(day model.Date) model.Publication {
	return model.Publication{Day: day, Zone: "Asia/Shanghai"}
}
func directory(t *testing.T, batches ...fund.Snapshot) *fund.Directory {
	t.Helper()
	d, err := fund.NewDirectory("demo-funds", batches)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// 纯合成的两个同名产品。A 有场内外两个入口，C 只有场外，另一个产品是跨境 ETF。
func sample() fund.Snapshot {
	return fund.Snapshot{Market: "CN", Dates: dates("2024-02-01", "2024-02-29"), Published: release("2024-02-01"), Complete: true, Entries: []fund.Entry{
		{Product: fund.Product{ID: "P", Name: "示例指数", Code: "007700", Manager: "甲", Categories: []fund.Category{fund.Index, fund.LOF}, Aliases: []fund.Alias{{Source: "main", Value: "A7"}}},
			Shares: []fund.Share{
				{ID: "first", Code: "007700", Class: "A", Currency: "CNY", Aliases: []fund.Alias{{Source: "local", Value: "A7"}},
					Routes: []fund.Route{{Channel: fund.OffExchange, Code: "007700"}, {Channel: fund.Exchange, Venue: "XSHE", Code: "123456"}}},
				{ID: "second", Code: "007701", Class: "C", Currency: "CNY", Routes: []fund.Route{{Channel: fund.OffExchange, Code: "007701"}}},
			}},
		{Product: fund.Product{ID: "Q", Name: "示例指数", Code: "123456", Manager: "乙", Categories: []fund.Category{fund.ETF, fund.Index, fund.QDII}},
			Shares: []fund.Share{{ID: "first", Class: fund.SingleClass, Code: "123456", Routes: []fund.Route{{Channel: fund.Exchange, Venue: "XSHG", Code: "123456"}}}}},
	}}
}

func query() fund.Query {
	return fund.Query{Market: "CN", Day: "2024-02-10", AsOf: time.Date(2024, 3, 2, 0, 0, 0, 0, time.UTC)}
}

func TestShareAndProduct(t *testing.T) {
	ctx := context.Background()
	b := sample()
	d := directory(t, b)
	b.Entries[0].Shares[0].Routes[1].Code = "changed"
	b.Entries[1].Product.Categories[0] = fund.Feeder
	q := query()
	q.Name = "示例指数"
	candidates, err := d.Lookup(ctx, q)
	if err != nil || len(candidates.Records) != 3 {
		t.Fatalf("同名候选: %v", err)
	}
	if _, err := d.Resolve(ctx, q); !errors.Is(err, model.ErrAmbiguousCode) {
		t.Fatalf("不能按名称合并: %v", err)
	}
	q.Name, q.ProductCode = "", "007700"
	if _, err := d.Resolve(ctx, q); !errors.Is(err, model.ErrAmbiguousCode) {
		t.Fatalf("产品主代码不能选定份额: %v", err)
	}
	q.Class = "A"
	a, err := d.Resolve(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	key, err := a.Key()
	if err != nil || key != (fund.ShareKey{Market: "CN", Product: "P", Share: "first"}) {
		t.Fatalf("份额身份: %v", err)
	}
	id, err := a.Instrument("XSHE")
	if err != nil || id.Code != "123456" || id.Asset != model.AssetFund {
		t.Fatalf("场内标识: %v", err)
	}
	a.Share.Routes[1].Code = "overwrite"
	q = query()
	q.ShareCode = "007701"
	c, err := d.Resolve(ctx, q)
	if err != nil || c.Product.ID != key.Product || c.Share.ID == key.Share || c.Share.Class != "C" {
		t.Fatalf("反查 C 类: %v", err)
	}
	if _, err := c.Instrument(""); !errors.Is(err, model.ErrNotCovered) {
		t.Fatalf("场外不生成交易所代码: %v", err)
	}
	q = query()
	q.TradingCode = id.Code
	if _, err := d.Resolve(ctx, q); !errors.Is(err, model.ErrAmbiguousCode) {
		t.Fatalf("跨场所同码: %v", err)
	}
	q.Venue = "XSHG"
	client := guanchao.NewClient()
	if err := d.Register(client); err != nil {
		t.Fatal(err)
	}
	got, err := guanchao.Query(ctx, client, fund.DirectoryEndpoint(), guanchao.Selection{Source: "demo-funds", Method: model.MethodCustom}, q)
	if err != nil || len(got.Records) != 1 {
		t.Fatalf("场内查询: %v", err)
	}
	etf := got.Records[0].Value
	trade, err := etf.Instrument("")
	if err != nil || trade.Asset != model.AssetETF || trade.Venue != "XSHG" || etf.Product.ID == key.Product {
		t.Fatalf("ETF 独立标识: %v", err)
	}
	q.TradingCode, q.Venue = "007700", "XSHE"
	if _, err := d.Resolve(ctx, q); !errors.Is(err, model.ErrCodeNotFound) {
		t.Fatalf("不能跨渠道拼接条件: %v", err)
	}
	q = query()
	q.Source, q.Alias = "local", "A7"
	hit, err := d.Resolve(ctx, q)
	if err != nil || hit.Share.ID != key.Share {
		t.Fatalf("来源别名: %v", err)
	}
	q.Source = "main"
	if _, err := d.Resolve(ctx, q); !errors.Is(err, model.ErrAmbiguousCode) {
		t.Fatalf("产品别名不能选定份额: %v", err)
	}
	q = query()
	q.Contains, q.Category = "指数", fund.QDII
	if one, err := d.Lookup(ctx, q); err != nil || len(one.Records) != 1 || one.Records[0].Value.Product.ID != "Q" {
		t.Fatalf("组合检索: %v", err)
	}
	if _, err := d.Resolve(ctx, q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal("模糊查询即使只有一条也不自动选择")
	}
}

func TestIncompleteIdentity(t *testing.T) {
	b := sample()
	b.Entries[0].Shares[1].Class = ""
	b.Entries[1].Shares = nil
	d := directory(t, b)
	q := query()
	q.ShareCode = "007701"
	ctx := context.Background()
	r, err := d.Lookup(ctx, q)
	if !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || r.Failures[0].Object != "share.class" {
		t.Fatalf("类别缺失: %v", err)
	}
	if _, err := d.Resolve(ctx, q); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal("未知类别不能唯一选取")
	}
	q.ShareCode, q.Product = "", "Q"
	r, err = d.Lookup(ctx, q)
	if !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || r.Records[0].Value.Share != nil {
		t.Fatalf("产品下缺少份额: %v", err)
	}
	q.Day = "2023-12-31"
	r, err = d.Lookup(ctx, q)
	if !errors.Is(err, model.ErrNotCovered) || r.Empty() || len(r.Records) != 0 {
		t.Fatalf("仅当前信息不能用于过去: %v", err)
	}
	b = sample()
	b.Complete = false
	q = query()
	q.ShareCode = "007700"
	if _, err := directory(t, b).Resolve(ctx, q); !errors.Is(err, model.ErrPartial) {
		t.Fatalf("部分名单单一候选不能自动选取: %v", err)
	}
}

func TestSnapshotVisibility(t *testing.T) {
	original := sample()
	revised := sample()
	revised.Published = release("2024-02-15")
	revised.Entries[0].Product.Manager = "修订"
	d := directory(t, revised, original)
	q := query()
	q.ShareCode = "007701"
	ctx := context.Background()
	for _, tc := range []struct {
		day  int
		want string
	}{{14, "甲"}, {15, ""}, {16, "修订"}, {14, "甲"}} {
		q.AsOf = time.Date(2024, 2, tc.day, 0, 0, 0, 0, time.UTC)
		r, err := d.Resolve(ctx, q)
		if tc.want == "" {
			if !errors.Is(err, model.ErrTimeUncertain) {
				t.Fatal("披露日内不能假定已知")
			}
		} else if err != nil || r.Product.Manager != tc.want {
			t.Fatalf("选版: %v", err)
		}
	}
	revised.Published = original.Published
	if _, err := directory(t, original, revised).Lookup(ctx, q); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatalf("同日冲突: %v", err)
	}
}

func TestTransformationMergerAndLiquidation(t *testing.T) {
	// 一份事后整理的历史名录。旧产品转型后换码，再与另一产品合并。份额和产品分开变动。
	step := func(id fund.ProductID, from, to model.Date, kind fund.ChangeKind, prior ...fund.Predecessor) fund.Entry {
		p := fund.Product{ID: id, Code: "000001", Name: "样例", Dates: dates(from, to), Categories: []fund.Category{fund.FOF}}
		if kind != "" {
			p.Life.Change = &fund.Change{Day: from, Kind: kind, From: prior}
		}
		return fund.Entry{Product: p, Shares: []fund.Share{{ID: "one", Code: "000001", Class: "A"}}}
	}
	old := step("old", "2024-02-01", "2024-02-03", "")
	other := step("other", "2024-02-01", "2024-02-05", "")
	other.Product.Code, other.Shares[0].Code = "000002", "000002"
	transformed := step("new", "2024-02-04", "2024-02-05", fund.Transformed, fund.Predecessor{Product: "old"})
	transformed.Product.Code, transformed.Shares[0].Code = "000003", "000003"
	merged := step("combined", "2024-02-06", "2024-02-08", fund.Merged, fund.Predecessor{Product: "new"}, fund.Predecessor{Product: "other"})
	merged.Shares[0].Dates = dates("2024-02-06", "2024-02-06")
	merged.Shares = append(merged.Shares, fund.Share{ID: "two", Class: "B", Code: "000004", Dates: dates("2024-02-07", "2024-02-08"),
		Life: fund.Lifecycle{Change: &fund.Change{Kind: fund.ShareChanged, Day: "2024-02-07", From: []fund.Predecessor{{Product: "combined", Share: "one"}}}}})
	final := step("combined", "2024-02-09", "2024-02-09", fund.Liquidated)
	final.Product.Life.Terminated = "2024-02-09"
	final.Shares = []fund.Share{{ID: "two", Class: "B", Code: "000004", Life: fund.Lifecycle{Terminated: "2024-02-09"}}}
	now := step("replacement", "2024-02-10", "2024-02-29", "")
	now.Product.Categories = []fund.Category{fund.MoneyMarket}
	b := fund.Snapshot{Market: "CN", Dates: dates("2024-02-01", "2024-02-29"), Published: release("2024-03-01"), Complete: true, Entries: []fund.Entry{old, other, transformed, merged, final, now}}
	d := directory(t, b)
	ctx := context.Background()
	for _, tc := range []struct {
		day  model.Date
		code string
		id   fund.ProductID
		kind fund.ChangeKind
	}{
		{"2024-02-03", "000001", "old", ""},
		{"2024-02-04", "000003", "new", fund.Transformed},
		{"2024-02-06", "000001", "combined", fund.Merged},
		{"2024-02-07", "000004", "combined", fund.Merged},
		{"2024-02-09", "000004", "combined", fund.Liquidated},
		{"2024-02-10", "000001", "replacement", ""},
		{"2024-02-03", "000001", "old", ""},
	} {
		q := query()
		q.Day, q.ShareCode = tc.day, tc.code
		got, err := d.Resolve(ctx, q)
		if err != nil || got.Product.ID != tc.id {
			t.Fatalf("历史份额 %s: %v", tc.day, err)
		}
		ch := got.Product.Life.Change
		if tc.kind != "" && (ch == nil || ch.Kind != tc.kind) {
			t.Fatalf("变更类型 %s", tc.day)
		}
		if tc.kind == fund.Merged && len(ch.From) != 2 {
			t.Fatal("合并关系丢失")
		}
		if tc.day == "2024-02-07" && got.Share.Life.Change.From[0].Share != "one" {
			t.Fatal("份额转换关系丢失")
		}
		if tc.kind == fund.Liquidated && got.Share.Life.Terminated != tc.day {
			t.Fatal("清盘日丢失")
		}
	}
	q := query()
	q.ShareCode = "000004"
	if _, err := d.Resolve(ctx, q); !errors.Is(err, model.ErrCodeNotFound) {
		t.Fatal("清盘后不得自动跳转")
	}
	q.Day = "2024-02-09"
	q.AsOf = time.Date(2024, 2, 10, 0, 0, 0, 0, time.UTC)
	if _, err := d.Resolve(ctx, q); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal("事后整理的资料不得冒充历史当时可见")
	}
}

func TestInvalidDirectory(t *testing.T) {
	for _, edit := range []func(*fund.Entry){
		func(e *fund.Entry) { e.Shares = append(e.Shares, e.Shares[0]) },
		func(e *fund.Entry) { e.Shares[0].Routes[0].Venue = "XSHE" },
		func(e *fund.Entry) { e.Shares[0].Dates = dates("2024-02-01", "2024-03-01") },
		func(e *fund.Entry) { e.Product.Life.Change = &fund.Change{Kind: fund.Transformed, Day: "2024-02-12"} },
	} {
		b := sample()
		edit(&b.Entries[0])
		if _, err := fund.NewDirectory("bad", []fund.Snapshot{b}); !errors.Is(err, model.ErrData) {
			t.Fatalf("错误期间或标识应可识别: %v", err)
		}
	}
}

func TestLocalShareKeyNeedsProduct(t *testing.T) {
	d := directory(t, sample())
	q := query()
	q.Share = "second" // 在此版名录中恰好只有一项，也不能跨产品使用局部键。
	ctx := context.Background()
	if _, err := d.Resolve(ctx, q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal("缺少产品键")
	}
	q.Product = "P"
	got, err := d.Resolve(ctx, q)
	if err != nil || got.Share.Class != "C" {
		t.Fatalf("稳定键定位: %v", err)
	}
}

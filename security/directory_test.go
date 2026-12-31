package security_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

// 全部为合成名录，故意让不同证券具有相同名称或本地代码。
var (
	sh     = security.Scope{Market: "CN", Venue: "XSHG", Asset: "index"}
	sz     = security.Scope{Market: "CN", Venue: "XSHE", Asset: "stock"}
	bj     = security.Scope{Market: "CN", Venue: "BJSE", Asset: "stock"}
	cutoff = time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC)
)

func sample(scope security.Scope, key security.ID, code string) security.Snapshot {
	return security.Snapshot{
		Scope: scope, Complete: true,
		Dates:     model.DateRange{Start: "2024-02-01", End: "2024-02-29"},
		Published: model.Publication{Day: "2024-01-31", Zone: "Asia/Shanghai"},
		Entries: []security.Entry{{
			ID:         key,
			Instrument: model.InstrumentID{Market: scope.Market, Venue: scope.Venue, Asset: scope.Asset, Code: code},
			ShortName:  "雨辰", FullName: "雨辰样本" + string(key), Aliases: []string{"YC"},
			Codes:   map[string]string{"prefix": "x." + code, "suffix": code + ".Y"},
			Profile: map[string]string{"region": "示范区"},
		}},
	}
}

func directory(t *testing.T, batches []security.Snapshot, expected ...security.Scope) *security.Directory {
	t.Helper()
	d, err := security.NewDirectory("demo", batches, expected...)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestResolveAndSearch(t *testing.T) {
	ctx := context.Background()
	d := directory(t, []security.Snapshot{sample(sh, "a", "000007"), sample(sz, "b", "000007"), sample(bj, "c", "7")}, sh, sz, bj)
	q := security.Query{Market: "CN", Day: "2024-02-29", AsOf: cutoff, Code: "000007"}
	if _, err := d.Resolve(ctx, q); !errors.Is(err, model.ErrAmbiguousCode) {
		t.Fatalf("同码需要消歧: %v", err)
	}
	q.Venue = "XSHE"
	hit, err := d.Resolve(ctx, q)
	if err != nil || hit.ID != "b" || hit.Instrument.Code != "000007" {
		t.Fatalf("限定深市: %v", err)
	}
	for _, source := range []string{"prefix", "suffix"} {
		q.Provider = source
		q.Code, err = hit.CodeFor(source)
		if err != nil {
			t.Fatal(err)
		}
		back, err := d.Resolve(ctx, q)
		if err != nil || back.ID != hit.ID || back.Instrument != hit.Instrument {
			t.Fatalf("来源原码往返失败: %v", err)
		}
	}
	q.Provider = ""
	if _, err := d.Resolve(ctx, q); !errors.Is(err, model.ErrCodeNotFound) {
		t.Fatalf("来源原码混入规范代码: %v", err)
	}
	q.Venue, q.Code, q.Name = "", "", "雨辰"
	if _, err := d.Resolve(ctx, q); !errors.Is(err, model.ErrAmbiguousCode) {
		t.Fatalf("同名需要消歧: %v", err)
	}
	q.Asset, q.Name = "index", "YC"
	if r, err := d.Resolve(ctx, q); err != nil || r.ID != "a" {
		t.Fatalf("别名和资产: %v", err)
	}
	q.Asset, q.Name, q.Contains = "", "", "样本b"
	r, err := d.Lookup(ctx, q)
	if err != nil || len(r.Records) != 1 || r.Records[0].Value.ID != "b" {
		t.Fatalf("模糊全称: %v", err)
	}
	if _, err := d.Resolve(ctx, q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatalf("模糊候选不能直接当作精确匹配: %v", err)
	}
	q.Contains, q.Code = "", "7"
	if r, err := d.Resolve(ctx, q); err != nil || r.ID != "c" {
		t.Fatalf("不能忽略前导零: %v", err)
	}
}

func TestChangeAndRevision(t *testing.T) {
	ctx := context.Background()
	before := sample(bj, "stable", "830000")
	after := sample(bj, "stable", "920000").Entries[0]
	before.Entries[0].Dates = model.DateRange{Start: "2024-02-01", End: "2024-02-14"}
	after.Dates = model.DateRange{Start: "2024-02-15", End: "2024-02-29"}
	after.ShortName, after.Aliases = "蓝宇", []string{"LY"}
	before.Entries = append(before.Entries, after)
	revision := sample(bj, "stable", "920000")
	revision.Dates = after.Dates
	revision.Published.Day = "2024-02-20"
	revision.Entries[0].ShortName = "蓝宇二号"
	d := directory(t, []security.Snapshot{revision, before}, bj)
	q := security.Query{Market: "CN", Day: "2024-02-14", AsOf: cutoff, ID: "stable"}
	if r, err := d.Resolve(ctx, q); err != nil || r.Instrument.Code != "830000" {
		t.Fatalf("换码前: %v", err)
	}
	q.Day = "2024-02-15"
	for _, tc := range []struct {
		at      string
		name    string
		wantErr error
	}{
		{"2024-02-19T23:59:59+08:00", "蓝宇", nil},
		{"2024-02-20T11:00:00+08:00", "", model.ErrTimeUncertain},
		{"2024-02-21T00:00:00+08:00", "蓝宇二号", nil},
	} {
		q.AsOf, _ = time.Parse(time.RFC3339, tc.at)
		r, err := d.Resolve(ctx, q)
		if !errors.Is(err, tc.wantErr) || err == nil && (r.ShortName != tc.name || r.ID != "stable" || r.Instrument.Code != "920000") {
			t.Fatalf("%s 切换与修订: %v", tc.at, err)
		}
	}
	q.ID, q.Code, q.Provider = "", "x.830000", "prefix"
	if _, err := d.Resolve(ctx, q); !errors.Is(err, model.ErrCodeNotFound) {
		t.Fatalf("旧来源原码越过有效期: %v", err)
	}
	q.AsOf, _ = time.Parse(time.RFC3339, "2024-02-19T23:59:59+08:00")
	q.Code, q.Provider, q.Name = "", "", "YC"
	if _, err := d.Resolve(ctx, q); !errors.Is(err, model.ErrCodeNotFound) {
		t.Fatalf("旧别名越过有效期: %v", err)
	}
}

func TestClientCoverage(t *testing.T) {
	ctx := context.Background()
	d := directory(t, []security.Snapshot{sample(sz, "s", "000007"), sample(sh, "i", "X")})
	client := guanchao.NewClient()
	if err := d.Register(client); err != nil {
		t.Fatal(err)
	}
	sel := guanchao.Selection{Source: "demo", Method: model.MethodCustom}
	// 覆盖手头的端点值不能影响其他使用者。
	local := security.DirectoryEndpoint()
	*local = guanchao.Endpoint[security.Query, security.Candidate]{}
	q := security.Query{Market: "CN", Day: "2024-02-01", AsOf: cutoff, Code: "000007", Asset: "stock"}
	r, err := guanchao.Query(ctx, client, security.DirectoryEndpoint(), sel, q)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrNotCovered) || len(r.Records) != 1 || len(r.Failures) != 2 {
		t.Fatalf("部分覆盖: %v", err)
	}
	gaps := map[string]bool{}
	for _, gap := range r.Failures {
		gaps[gap.Object] = true
	}
	if !gaps["XSHG.stock"] || !gaps["BJSE.stock"] {
		t.Fatal("未指明场所和资产缺口")
	}
	if _, err := d.Resolve(ctx, q); !errors.Is(err, model.ErrPartial) {
		t.Fatalf("残缺目录不能断言唯一: %v", err)
	}
	sameName := security.Query{Market: "CN", Day: q.Day, AsOf: q.AsOf, Name: "雨辰"}
	if _, err := d.Resolve(ctx, sameName); !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrAmbiguousCode) {
		t.Fatalf("缺口不能掩盖已知歧义: %v", err)
	}
	q.Venue = "XSHE"
	if page, err := guanchao.QueryPage(ctx, client, security.DirectoryEndpoint(), sel, q, ""); err != nil ||
		len(page.Result.Records) != 1 || page.Result.Records[0].Value.ID != "s" || page.Next != "" {
		t.Fatalf("完整单页: %v", err)
	}
	q.Code = "missing"
	if r, err := d.Lookup(ctx, q); err != nil || !r.Empty() {
		t.Fatalf("完整空集: %v", err)
	}
	q.Day = "2024-01-31"
	if r, err := d.Lookup(ctx, q); !errors.Is(err, model.ErrNotCovered) || r.Empty() {
		t.Fatalf("不向快照外推断: %v", err)
	}
	q.Market, q.Venue = "ZZ", ""
	if err := guanchao.Check(client, security.DirectoryEndpoint(), sel, q); !errors.Is(err, model.ErrUnsupported) {
		t.Fatalf("未知市场: %v", err)
	}
	q.Name = "重复条件"
	if _, err := d.Lookup(ctx, q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatalf("冲突请求: %v", err)
	}
}

func TestCustomScopeAndIsolation(t *testing.T) {
	ctx := context.Background()
	other := security.Scope{Market: "ZZ", Venue: "XDEMO", Asset: "share"}
	s := sample(other, "one", "Ab/C")
	s.Entries[0].Board = "合成板"
	d := directory(t, []security.Snapshot{s}, other)
	s.Entries[0].Codes["prefix"] = "changed"
	q := security.Query{Market: "ZZ", Code: "x.Ab/C", Provider: "prefix", Day: "2024-02-01", AsOf: cutoff}
	r, err := d.Resolve(ctx, q)
	if err != nil || r.Board != "合成板" {
		t.Fatalf("自定义市场: %v", err)
	}
	r.Aliases[0], r.Profile["region"] = "changed", "changed"
	again, err := d.Resolve(ctx, q)
	if err != nil || again.Profile["region"] != "示范区" || again.Aliases[0] != "YC" {
		t.Fatalf("内部目录被修改: %v", err)
	}
	q.Provider = "absent"
	if _, err := d.Resolve(ctx, q); !errors.Is(err, model.ErrNotCovered) {
		t.Fatalf("缺少来源映射: %v", err)
	}
}

func TestIncompleteAndConflictingSnapshots(t *testing.T) {
	ctx := context.Background()
	q := security.Query{Market: "CN", ID: "one", Day: "2024-02-15", AsOf: cutoff}
	s := sample(sh, "one", "XY")
	s.Complete = false
	d := directory(t, []security.Snapshot{s}, sh)
	if r, err := d.Lookup(ctx, q); len(r.Records) != 1 || !errors.Is(err, model.ErrPartial) {
		t.Fatalf("残缺快照保留候选: %v", err)
	}
	conflict := sample(sh, "one", "AB")
	d = directory(t, []security.Snapshot{s, conflict}, sh)
	if _, err := d.Lookup(ctx, q); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatalf("同日两版缺少精确先后: %v", err)
	}
	instant, err := model.ParseInstant("2024-01-31T15:30:00+08:00")
	if err != nil {
		t.Fatal(err)
	}
	s.Published = model.Publication{At: &instant}
	conflict.Published = s.Published
	d = directory(t, []security.Snapshot{s, conflict}, sh)
	if _, err := d.Lookup(ctx, q); !errors.Is(err, model.ErrVersionConflict) {
		t.Fatalf("不能按输入先后选取冲突快照: %v", err)
	}
	s.Entries = append(s.Entries, conflict.Entries[0])
	if _, err := security.NewDirectory("demo", []security.Snapshot{s}, sh); !errors.Is(err, model.ErrData) {
		t.Fatalf("重叠身份区间: %v", err)
	}
}

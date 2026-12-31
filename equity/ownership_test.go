package equity_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/equity"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func notice(t *testing.T, group, key string, day model.Date) equity.Notice {
	t.Helper()
	d := plan(t, group, "v1", "", string(day)+"T18:00:00+08:00", equity.Implemented).Disclosure
	d.Reference = group + "-" + key
	return equity.Notice{Disclosure: d, RecordID: key, Cutoff: day}
}

func own(t *testing.T, data equity.OwnershipData) *equity.OwnershipBook {
	t.Helper()
	b, err := equity.NewOwnershipBook("archive", data)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func ownershipQuery(t *testing.T) equity.OwnershipQuery {
	return equity.OwnershipQuery{ID: stock, View: equity.Executions, Dates: june, AsOf: instant(t, "2024-07-01T00:00:00+08:00").Time()}
}

func quantity(n int64) *model.Value { return &model.Value{Number: base(n), Unit: model.UnitShare} }

func yuan(t *testing.T, s string) *model.Value {
	v := value(t, s, model.UnitCurrency, "CNY")
	return &v
}

func progress(t *testing.T, key string, day model.Date, n int64, s string) equity.Buyback {
	return equity.Buyback{Trade: equity.Trade{Notice: notice(t, "plan", key, day), Stage: equity.InProgress, AmountBasis: "不含费用",
		Cumulative: &equity.Execution{Shares: quantity(n), Amount: yuan(t, s)}}}
}

var archive = guanchao.Selection{Source: "archive", Method: model.MethodCustom}

func TestBuybackReportTimeline(t *testing.T) {
	// 合成方案。首份累计 100 股，第二份 140 股更正为 150 股，最终 170 股。
	terms := progress(t, "terms", "2024-06-01", 0, "0")
	terms.Stage, terms.Cutoff, terms.Cumulative = equity.Approved, "", nil
	terms.Limits = &equity.TradeLimits{Deadline: "2024-12-01", Amount: equity.Bounds{Lower: yuan(t, "1000"), Upper: yuan(t, "2000")}, Price: equity.Bounds{Upper: yuan(t, "12.00")}}
	first := progress(t, "first", "2024-06-04", 100, "1000")
	second := progress(t, "second", "2024-06-11", 140, "1400")
	fixed := progress(t, "second", "2024-06-11", 150, "1500.15")
	fixed.Disclosure = plan(t, "plan", "v2", "v1", "2024-06-15T09:00:00+08:00", equity.Implemented).Disclosure
	lot := value(t, "0.015", model.UnitTenThousandShares, "")
	fixed.Cumulative.Shares = &lot
	repeated := progress(t, "repeat", "2024-06-17", 150, "1500.15")
	last := progress(t, "result", "2024-06-22", 170, "1700.21")
	last.Current = &equity.Execution{Shares: quantity(5)}
	last.Stage = equity.Finished
	other := progress(t, "first", "2024-06-09", 300, "3000")
	other.PlanID = "another"
	b := own(t, equity.OwnershipData{Buybacks: []equity.Buyback{last, first, first, other, fixed, terms, repeated, second}})
	*last.Cumulative.Shares.Number = *base(999)
	client := guanchao.NewClient()
	if err := b.RegisterBuybacks(client); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	q := ownershipQuery(t)
	q.PlanID = "plan"
	got, err := guanchao.Query(ctx, client, equity.BuybackEndpoint(), archive, q)
	if err != nil || len(got.Records) != 4 {
		t.Fatalf("有效进度 %v %v", got, err)
	}
	if got.Records[0].Value.Change != nil {
		t.Fatal("首份公告无可比前期")
	}
	for i, want := range []int64{50, 0, 20} {
		r := got.Records[i+1]
		if r.Value.Change == nil || r.Value.Change.Shares.Number.Cmp(*base(want)) != 0 || r.Meta == nil || r.Meta.Origin != model.OriginDerived {
			t.Fatalf("第 %d 期间增量错误 %v", i+1, r)
		}
	}
	end := got.Records[3].Value
	if end.Change.Amount.Number.String() != "200.06" || end.Current.Shares.Number.String() != "5" || end.Cumulative.Shares.Number.String() != "170" {
		t.Fatal("本次、期间和累计混淆", end)
	}
	if _, err := json.Marshal(got); err != nil {
		t.Fatal(err)
	}
	*got.Records[1].Value.Cumulative.Shares.Number = *base(3)
	q.Dates.Start = "2024-06-11"
	before := q
	before.AsOf = instant(t, "2024-06-15T08:59:59+08:00").Time()
	old, err := b.Buybacks(ctx, before)
	if err != nil || len(old.Records) != 1 || old.Records[0].Value.Change.Shares.Number.String() != "40" || old.Records[0].Value.Base.RecordID != "first" {
		t.Fatal("窗口左侧基准或更正时刻错误", old, err)
	}
	q.Dates = june
	q.View = equity.PlanNotices
	plans, err := b.Buybacks(ctx, q)
	if err != nil || len(plans.Records) != 1 || plans.Records[0].Value.Limits.Deadline != "2024-12-01" {
		t.Fatal(plans, err)
	}
	q.View = equity.NoticeHistory
	history, err := b.Buybacks(ctx, q)
	if err != nil || len(history.Records) != 6 || history.Records[3].Value.Cumulative.Shares.Number.String() != "0.015" || history.Records[3].Value.Change != nil {
		t.Fatal("未保留更正原值或发生指针污染", history, err)
	}
}

func TestBuybackCoverage(t *testing.T) {
	first := progress(t, "one", "2024-06-02", 9, "90.03")
	last := progress(t, "two", "2024-06-03", 10, "105.75")
	last.Published = model.Publication{Day: "2024-06-04", Zone: "Asia/Shanghai"}
	last.AmountBasis = "含费用"
	b := own(t, equity.OwnershipData{Buybacks: []equity.Buyback{first, last}})
	ctx := context.Background()
	q := ownershipQuery(t)
	all, err := b.Buybacks(ctx, q)
	if err != nil || all.Records[1].Value.Change.Amount != nil {
		t.Fatal("跨费用口径混算", err)
	}
	q.AsOf = instant(t, "2024-06-04T14:00:00+08:00").Time()
	partial, err := b.Buybacks(ctx, q)
	if !errors.Is(err, model.ErrTimeUncertain) || !errors.Is(err, model.ErrPartial) || len(partial.Records) != 1 {
		t.Fatal("日期级尚未知", partial, err)
	}
	last.Cutoff = "2024-06-05"
	b = own(t, equity.OwnershipData{Buybacks: []equity.Buyback{last}})
	_, err = b.Buybacks(ctx, ownershipQuery(t))
	if !errors.Is(err, model.ErrInvalidTime) {
		t.Fatal("截止日前提前披露实际进度", err)
	}
	first.Cumulative.Shares = yuan(t, "1.00")
	if _, err := equity.NewOwnershipBook("archive", equity.OwnershipData{Buybacks: []equity.Buyback{first}}); !errors.Is(err, model.ErrUnitMismatch) {
		t.Fatal("金额混入股数", err)
	}
}

func TestHoldingIdentity(t *testing.T) {
	h := equity.Holder{ID: "reported", Name: "某股东"}
	change := func(key string, d equity.Direction, before, n, after int64) equity.HoldingChange {
		trade := equity.Trade{Notice: notice(t, "plan", key, "2024-06-05"), Stage: equity.Implemented, Method: "集中竞价", Channel: "交易所", Current: &equity.Execution{Shares: quantity(n)}}
		return equity.HoldingChange{Trade: trade, Direction: d, Holder: h, Before: equity.Position{Shares: quantity(before)}, After: equity.Position{Shares: quantity(after)}}
	}
	buy, sell := change("a", equity.Increase, 120, 40, 160), change("b", equity.Decrease, 160, 10, 150)
	missing := value(t, "", model.UnitShare, "")
	anon := change("c", equity.Decrease, 850, 50, 800)
	anon.Holder.ID = ""
	anon.After.Shares = &missing
	b := own(t, equity.OwnershipData{Holdings: []equity.HoldingChange{sell, buy, buy, anon}})
	c := guanchao.NewClient()
	if err := b.RegisterHoldings(c); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	q := ownershipQuery(t)
	q.HolderID = h.ID
	got, err := guanchao.Query(ctx, c, equity.HoldingEndpoint(), archive, q)
	if err != nil || len(got.Records) != 2 || got.Records[1].Value.After.Shares.Number.String() != "150" {
		t.Fatal("同日多笔丢失或匿名误并", got, err)
	}
	q.HolderID = ""
	all, err := b.Holdings(ctx, q)
	if err != nil || len(all.Records) != 3 || all.Records[2].Value.After.Shares.Missing != model.MissingEmpty || all.Records[2].Value.Holder.ID != "" {
		t.Fatal("匿名或缺口被补齐", all, err)
	}
	sell.After.Shares = quantity(149)
	b = own(t, equity.OwnershipData{Holdings: []equity.HoldingChange{buy, sell}})
	partial, err := b.Holdings(ctx, q)
	var business *equity.PlanError
	if !errors.Is(err, equity.ErrShareBalance) || !errors.Is(err, model.ErrPartial) || len(partial.Records) != 2 ||
		!errors.As(err, &business) || business.RecordID != "b" {
		t.Fatal("冲突未定位或原始公告丢失", partial, err)
	}
}

func TestPledgeContract(t *testing.T) {
	step := func(key, previous string, action equity.PledgeAction, day model.Date, n int64) equity.Pledge {
		return equity.Pledge{Notice: notice(t, "agreement", key, day), Holder: equity.Holder{ID: "disclosed"}, Previous: previous, Action: action, Movement: quantity(n)}
	}
	open := step("z", "", equity.PledgeOpened, "2024-06-02", 2000)
	part := step("a", "z", equity.PledgeReleased, "2024-06-02", 500)
	part.Balance = &equity.PledgeBalance{Scope: equity.HolderPledges, Shares: quantity(5000), Ratios: []equity.Proportion{
		{Ratio: value(t, "25%", model.UnitPercent, ""), Denominator: "股东持股"},
		{Ratio: value(t, "2%", model.UnitPercent, ""), Denominator: "发行人总股本"},
	}}
	amended := step("change", "a", equity.PledgeAmended, "2024-06-07", 0)
	amended.Due, amended.Movement, amended.Remaining = "2024-12-31", nil, quantity(1400)
	closed := step("close", "change", equity.PledgeReleased, "2024-06-09", 1400)
	count := int64(4)
	weekly := equity.Pledge{Notice: notice(t, "issuer", "report", "2024-06-14"), Action: equity.PledgeSnapshot, Frequency: "weekly",
		Balance: &equity.PledgeBalance{Scope: equity.IssuerPledges, Count: &count, MarketValue: yuan(t, "400000"), Shares: quantity(40000)}}
	b := own(t, equity.OwnershipData{Pledges: []equity.Pledge{closed, amended, open, weekly, part, part}})
	c := guanchao.NewClient()
	if err := b.RegisterPledges(c); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	q := ownershipQuery(t)
	count = 12
	got, err := guanchao.Query(ctx, c, equity.PledgeEndpoint(), archive, q)
	if err != nil || len(got.Records) != 5 {
		t.Fatal(got, err)
	}
	first := got.Records[0].Value
	if first.ContractShares.Number.String() != "1500" || first.Base.RecordID != "z" || first.Balance.Shares.Number.String() != "5000" || len(first.Balance.Ratios) != 2 {
		t.Fatal("合同余额与股东存量混算", first)
	}
	final := got.Records[3].Value
	if final.ContractShares.Number.Sign() != 0 || final.Base.RecordID != "change" {
		t.Fatal("变更后未完全解押", final)
	}
	snapshot := got.Records[4].Value
	if snapshot.ContractShares != nil || snapshot.Movement != nil || *snapshot.Balance.Count != 4 || snapshot.Balance.MarketValue.Number.String() != "400000" {
		t.Fatal("周度快照口径错误", snapshot)
	}
	if _, err := json.Marshal(got); err != nil {
		t.Fatal(err)
	}
	q.Dates.Start, q.Dates.End = "2024-06-10", "2024-06-13"
	empty, err := b.Pledges(ctx, q)
	if err != nil || !empty.Empty() {
		t.Fatal("虚构日度披露", empty, err)
	}
	q.Dates.Start, q.Dates.End = "2024-06-09", "2024-06-09"
	single, err := b.Pledges(ctx, q)
	if err != nil || len(single.Records) != 1 || single.Records[0].Value.ContractShares.Number.Sign() != 0 {
		t.Fatal("窗口外合同前序丢失", single, err)
	}
}

func TestPledgeLinks(t *testing.T) {
	first := equity.Pledge{Notice: notice(t, "a", "open", "2024-06-01"), Holder: equity.Holder{ID: "1"}, Action: equity.PledgeOpened, Movement: quantity(200)}
	release := equity.Pledge{Notice: notice(t, "a", "part", "2024-06-02"), Holder: first.Holder, Action: equity.PledgeReleased, Movement: quantity(50)}
	ctx := context.Background()
	q := ownershipQuery(t)
	standalone, err := own(t, equity.OwnershipData{Pledges: []equity.Pledge{first, release}}).Pledges(ctx, q)
	if err != nil || standalone.Records[1].Value.ContractShares != nil {
		t.Fatal("未披露关联时推测了合同余额", err)
	}
	release.Previous = "open"
	mismatch := release
	mismatch.Holder.ID = "2"
	excess := release
	excess.Movement = quantity(201)
	cross := release
	cross.PlanID = "b"
	branch := release
	branch.RecordID = "part-again"
	for _, tc := range []struct {
		rows []equity.Pledge
		want error
	}{
		{[]equity.Pledge{first, cross}, model.ErrNotCovered},
		{[]equity.Pledge{first, mismatch}, equity.ErrPlanConflict},
		{[]equity.Pledge{first, excess}, equity.ErrPlanConflict},
		{[]equity.Pledge{first, release, branch}, equity.ErrPlanConflict},
	} {
		got, err := own(t, equity.OwnershipData{Pledges: tc.rows}).Pledges(ctx, q)
		if !errors.Is(err, tc.want) || !errors.Is(err, model.ErrPartial) || got.Records[1].Value.ContractShares != nil {
			t.Fatal("错误合同被计入", got, err)
		}
	}
}

func TestBuybackSameDateConflict(t *testing.T) {
	rows := []equity.Buyback{
		progress(t, "open", "2024-06-01", 5, "50"),
		progress(t, "month", "2024-06-09", 10, "100"),
		progress(t, "update", "2024-06-09", 12, "120"),
		progress(t, "last", "2024-06-16", 20, "200"),
	}
	got, err := own(t, equity.OwnershipData{Buybacks: rows}).Buybacks(context.Background(), ownershipQuery(t))
	if !errors.Is(err, equity.ErrPlanConflict) || len(got.Records) != 4 {
		t.Fatal("同日累计冲突未定位", got, err)
	}
	for _, r := range got.Records {
		if r.Value.Change != nil {
			t.Fatal("使用了有争议的累计数", r)
		}
	}
}

// 同日首行缺失的字段不能掩盖后两份公告冲突。交换记录号及输入顺序都不能改变结论。
func TestBuybackConflictingFields(t *testing.T) {
	for _, field := range []string{"shares", "amount", "amount-basis"} {
		t.Run(field, func(t *testing.T) {
			a := progress(t, "a", "2024-06-09", 10, "100")
			b := progress(t, "b", "2024-06-09", 10, "100")
			c := progress(t, "c", "2024-06-09", 10, "100")
			switch field {
			case "shares":
				a.Cumulative.Shares = nil
				c.Cumulative.Shares = quantity(20)
			case "amount":
				missing := value(t, "", model.UnitCurrency, "CNY")
				a.Cumulative.Amount = &missing
				c.Cumulative.Amount = yuan(t, "200")
			case "amount-basis":
				a.AmountBasis = "含交易费用"
				c.Cumulative.Amount = yuan(t, "200")
			}
			for _, keys := range [][3]string{{"a", "b", "c"}, {"c", "b", "a"}} {
				a.RecordID, b.RecordID, c.RecordID = keys[0], keys[1], keys[2]
				rows := []equity.Buyback{progress(t, "first", "2024-06-01", 5, "50"), c, b, a, progress(t, "last", "2024-06-16", 30, "300")}
				if keys[0] == "c" {
					rows[1], rows[3] = rows[3], rows[1]
				}
				got, err := own(t, equity.OwnershipData{Buybacks: rows}).Buybacks(context.Background(), ownershipQuery(t))
				if !errors.Is(err, equity.ErrPlanConflict) || !errors.Is(err, model.ErrPartial) || len(got.Records) != 5 {
					t.Fatalf("同日冲突被缺值掩盖 %v %v", got, err)
				}
				for _, r := range got.Records {
					if r.Value.Change != nil || r.Value.Base != nil {
						t.Fatal("冲突期参与差分", r)
					}
				}
			}
		})
	}
}

func TestBuybackAcrossAmountBases(t *testing.T) {
	for _, tc := range []struct {
		name, feeID string
		earlier     bool
		want        error
	}{
		{"本期含费在前", "a", false, equity.ErrPlanConflict},
		{"本期不含费在前", "z", false, equity.ErrPlanConflict},
		{"上期含费在前", "a", true, equity.ErrPlanConflict},
		{"未选口径币种改变", "a", true, model.ErrInvalidCurrency},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opening := progress(t, "opening", "2024-06-03", 10, "100")
			middle := progress(t, "middle", "2024-06-04", 11, "99")
			last := progress(t, "last", "2024-06-05", 12, "120")
			fee := progress(t, tc.feeID, middle.Cutoff, 11, "101")
			if tc.earlier {
				fee = progress(t, tc.feeID, opening.Cutoff, 10, "101")
			}
			fee.AmountBasis = "含费用"
			if tc.want == model.ErrInvalidCurrency {
				middle.Cumulative.Amount.Currency = "USD"
			}
			// 更正披露 10050 分，归一为 100.50 元。
			fix := progress(t, "middle", middle.Cutoff, 11, "100.50")
			cents := value(t, "10050", model.UnitCent, "CNY")
			fix.Cumulative.Amount = &cents
			at := instant(t, "2024-06-06T18:00:00+08:00")
			fix.Version, fix.Replaces, fix.Published = "v2", "v1", model.Publication{At: &at}
			book := own(t, equity.OwnershipData{Buybacks: []equity.Buyback{last, fee, fix, middle, opening}})
			q := ownershipQuery(t)
			q.AsOf = at.Time().Add(-time.Nanosecond)
			got, err := book.Buybacks(context.Background(), q)
			if !errors.Is(err, tc.want) || !errors.Is(err, model.ErrPartial) || len(got.Records) != 4 {
				t.Fatal("跨期异常未报告或丢失原公告", got, err)
			}
			for _, r := range got.Records {
				if r.Value.Change != nil || r.Value.Base != nil {
					t.Fatal("冲突组不应参与本期及下一期差分", r)
				}
			}
			q.AsOf = at.Time()
			got, err = book.Buybacks(context.Background(), q)
			if err != nil || len(got.Records) != 4 {
				t.Fatal("更正后应恢复差分", got, err)
			}
			changes := 0
			for _, r := range got.Records {
				p := r.Value
				if p.Change == nil {
					continue
				}
				changes++
				if p.Base == nil || p.Change.Shares == nil || p.Change.Shares.Number.String() != "1" ||
					(p.RecordID == fee.RecordID || p.Base.RecordID == fee.RecordID) && p.Change.Amount != nil {
					t.Fatal("差分必须对应原报，不跨口径拼接", p)
				}
			}
			if changes != 2 {
				t.Fatal("更正后仅两次累计增加", got)
			}
		})
	}
}

func TestBuybackComplementaryReports(t *testing.T) {
	amount := progress(t, "a", "2024-06-09", 10, "100")
	amount.Cumulative.Shares = nil
	shares := progress(t, "b", "2024-06-09", 10, "100")
	shares.Cumulative.Amount = nil
	rows := []equity.Buyback{progress(t, "open", "2024-06-01", 5, "50"), shares, amount, progress(t, "last", "2024-06-16", 12, "120")}
	got, err := own(t, equity.OwnershipData{Buybacks: rows}).Buybacks(context.Background(), ownershipQuery(t))
	if err != nil || len(got.Records) != 4 {
		t.Fatal(got, err)
	}
	money, volume, last := got.Records[1].Value, got.Records[2].Value, got.Records[3].Value
	if money.Cumulative.Shares != nil || money.Change != nil || volume.Cumulative.Amount != nil ||
		volume.Change.Shares.Number.String() != "5" || volume.Change.Amount != nil ||
		last.Base.RecordID != shares.RecordID || last.Change.Amount != nil || last.Change.Shares.Number.String() != "2" {
		t.Fatal("互补公告被拼接或重复差分", got)
	}
	// 第三份同时明确两项时，仅在这份公告上差分，并保留真实的下期基准。
	both := progress(t, "c", "2024-06-09", 10, "100")
	lot := value(t, "0.001", model.UnitTenThousandShares, "")
	both.Cumulative.Shares = &lot
	rows = append(rows, both)
	got, err = own(t, equity.OwnershipData{Buybacks: rows}).Buybacks(context.Background(), ownershipQuery(t))
	if err != nil || len(got.Records) != 5 {
		t.Fatal(got, err)
	}
	full, tail := got.Records[3].Value, got.Records[4].Value
	if got.Records[1].Value.Change != nil || got.Records[2].Value.Change != nil ||
		full.Change.Amount.Number.String() != "50" || full.Change.Shares.Number.String() != "5" ||
		tail.Base.RecordID != "c" || tail.Change.Amount.Number.String() != "20" {
		t.Fatal("同日完整公告未被正确使用", got)
	}
}

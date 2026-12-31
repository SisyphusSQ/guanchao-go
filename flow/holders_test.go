package flow_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/equity"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

var holderSelection = guanchao.Selection{Source: "synthetic-holders", Method: model.MethodCustom}

func holderClient(t *testing.T, rows ...flow.HolderEdition) *guanchao.Client {
	t.Helper()
	s, err := flow.NewHolderSource(holderSelection.Source, 1, rows...)
	if err != nil {
		t.Fatal(err)
	}
	c := guanchao.NewClient()
	if err := s.Register(c); err != nil {
		t.Fatal(err)
	}
	return c
}

func holderReports(t *testing.T, table flow.HolderTable) (flow.HolderQuery, flow.HolderEdition, flow.HolderEdition) {
	t.Helper()
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "EXAMPLE"}
	pool := flow.SharePool{Class: "ordinary"}
	req := flow.HolderRequest{ID: id, Date: "2024-03-31", Table: table, Scope: flow.HolderScope{Shares: pool, Basis: pool, Method: "recorded"}}
	q := flow.HolderQuery{HolderRequest: req, AsOf: time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)}
	now := flow.HolderEdition{HolderRequest: req, Version: "first", Reference: "example-Q1", Published: model.Publication{Day: "2024-04-27", Zone: "Asia/Shanghai"}, Capital: value(t, "2", model.UnitTenThousandShares, "")}
	prev := now
	prev.Reference = "example-annual"
	prev.Date = "2023-12-31"
	prev.Published.Day = "2024-04-24"
	if table == flow.HolderCounts {
		a, b := int64(120), int64(100)
		now.Count, prev.Count = &a, &b
	} else {
		now.Positions = []flow.Holding{{Subject: equity.Holder{ID: "A", Name: "合成机构"}, Rank: 1, Shares: value(t, "300", model.UnitShare, ""), Ratio: value(t, "1.5%", model.UnitPercent, "")}}
		prev.Positions = []flow.Holding{{Subject: equity.Holder{ID: "A", Name: "原用名"}, Rank: 1, Shares: value(t, "0.04", model.UnitTenThousandShares, ""), Ratio: value(t, "0.02", model.UnitRatio, "")}}
	}
	return q, now, prev
}

func TestHolderCorrectionTimeline(t *testing.T) {
	q, initial, previous := holderReports(t, flow.MajorHolders)
	ctx := context.Background()
	correction := initial
	correction.Version, correction.Replaces, correction.Reference = "corrected", "first", "example-correction"
	correction.Published.Day = "2024-04-30"
	correction.Positions = []flow.Holding{{Subject: initial.Positions[0].Subject, Rank: 1, Shares: value(t, "250", model.UnitShare, ""), Ratio: initial.Positions[0].Ratio}}
	client := holderClient(t, correction, initial, previous, initial)
	initial.Positions[0].Shares.Number = nil
	for _, scenario := range []struct {
		month, day int
		version    string
		uncertain  bool
	}{
		{4, 26, "", false}, {4, 27, "", true}, {4, 28, "first", false}, {4, 30, "", true}, {5, 1, "corrected", false},
	} {
		q.AsOf = time.Date(2024, time.Month(scenario.month), scenario.day, 0, 0, 0, 0, time.UTC)
		r, err := flow.QueryHolderPositions(ctx, client, holderSelection, q)
		if scenario.uncertain {
			if !errors.Is(err, model.ErrTimeUncertain) || r.Current.Selected != nil || len(r.Changes) > 0 {
				t.Fatalf("不确定时仍选版 %d %v", scenario.day, err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if scenario.version == "" {
			if r.Current.Status != flow.HolderUnpublished || r.Current.Selected != nil || len(r.Changes) > 0 || len(r.Current.History) > 0 {
				t.Fatal("泄露尚未公布信息")
			}
			continue
		}
		current := r.Current
		if current.Selected.Value.Version != scenario.version || current.Selected.Meta.Source != holderSelection.Source || len(r.Changes) != 1 {
			t.Fatal("选版或归并错误")
		}
		change := r.Changes[0]
		if change.Status != flow.HoldingReduced || change.RatioDelta.String() != "-0.005" {
			t.Fatalf("环比方向或比例错误 %+v", change)
		}
		if scenario.version == "first" {
			if len(current.History) > 0 || change.ShareDelta.String() != "-100" {
				t.Fatal("带入未来更正")
			}
		} else if len(current.History) != 1 || current.History[0].Value.Version != "first" || change.ShareDelta.String() != "-150" || current.Positions[0].CalculatedRatio.String() != "0.01250000" {
			t.Fatal("披露占比与复算结果应并存，变化基准为上季")
		}
	}
}

func TestHolderCounts(t *testing.T) {
	q, now, prev := holderReports(t, flow.HolderCounts)
	query := func(rows ...flow.HolderEdition) flow.HolderReport {
		t.Helper()
		r, err := flow.QueryHolderCounts(context.Background(), holderClient(t, rows...), holderSelection, q)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := query(prev, now)
	if *r.CountDelta != 20 || r.CountGrowth.String() != "0.20000000" || r.Current.Average.String() != "166.66666667" || r.Previous.Date != "2023-12-31" {
		t.Fatalf("户数变化 %+v", r)
	}
	*prev.Count = 0
	if r = query(now, prev); r.CountGrowth != nil || *r.CountDelta != 120 || r.Previous.Average != nil {
		t.Fatal("以零为分母")
	}
	prev.Count = nil
	if r = query(prev, now); r.CountDelta != nil || r.Previous.Selected == nil {
		t.Fatal("把未披露字段当作零")
	}
	prev.Date = "2023-09-30"
	if r = query(now, prev); r.CountDelta != nil || r.Previous.Status != flow.HolderUnavailable {
		t.Fatal("跨季补算")
	}
	prev.Date = "2023-12-31"
	prev.Scope.Shares.Unrestricted = true
	if r = query(now, prev); r.Previous.Selected != nil {
		t.Fatal("误取流通样本")
	}
	q.Scope.Basis.Unrestricted = true
	now.Scope = q.Scope
	if r = query(now); r.Current.Average != nil {
		t.Fatal("股东范围与股本不一致")
	}
}

func TestHolderListingAndIdentity(t *testing.T) {
	ctx := context.Background()
	q, now, prev := holderReports(t, flow.InstitutionHoldings)
	now.Depth, prev.Depth, now.Complete, prev.Complete = 2, 2, true, true
	// 两份前二名单分别有并列第二名。重名主体各有不同的明确标识。
	row := func(id string) flow.Holding {
		return flow.Holding{Rank: 2, Subject: equity.Holder{ID: id, Name: "同名机构"}, Shares: value(t, "200", model.UnitShare, "")}
	}
	now.Positions = append(now.Positions, row("B"), row("C"))
	prev.Positions = append(prev.Positions, row("D"), row("B"))
	query := func() []flow.PositionChange {
		t.Helper()
		r, err := flow.QueryHolderPositions(ctx, holderClient(t, now, prev), holderSelection, q)
		if err != nil {
			t.Fatal(err)
		}
		return r.Changes
	}
	changes := query()
	if len(changes) != 4 || changes[1].Status != flow.HoldingUnchanged || changes[1].ShareDelta.Sign() != 0 ||
		changes[2].Status != flow.NewlyListed || changes[2].Before != nil || changes[2].ShareDelta != nil ||
		changes[3].Status != flow.NoLongerListed || changes[3].After != nil || changes[3].ShareDelta != nil {
		t.Fatalf("并列排名、新列示或未列示错误 %+v", changes)
	}
	now.Complete = false
	changes = query()
	if changes[2].Status != flow.HoldingUnresolved || changes[3].Status != flow.HoldingUnresolved {
		t.Fatal("截断榜单推断进出")
	}
	now.Complete = true
	now.Positions[0].Nominee = true
	now.Positions[1].Subject.ID = ""
	prev.Positions[1].Subject.ID = ""
	now.Positions[2].Subject.ID = "B"
	changes = query()
	if len(changes) != 5 || changes[2].Status != flow.HoldingUnchanged {
		t.Fatal("同名行或名义账户误归并")
	}
	now.Positions[1].Subject.ID = "B"
	changes = query()
	if len(changes) != 6 {
		t.Fatal("同标识多行被当成同一持仓")
	}
	for _, ch := range changes {
		if ch.Status != flow.HoldingUnresolved || ch.ShareDelta != nil || ch.RatioDelta != nil {
			t.Fatal("无法消歧却仍计算变化")
		}
	}
}

func TestHolderMissingEvidence(t *testing.T) {
	q, now, prev := holderReports(t, flow.InstitutionHoldings)
	ctx := context.Background()
	q.Scope.Basis = flow.SharePool{}
	now.Scope, prev.Scope = q.Scope, q.Scope
	now.Positions[0].Shares = value(t, "--", model.UnitShare, "")
	r, err := flow.QueryHolderPositions(ctx, holderClient(t, now, prev), holderSelection, q)
	if err != nil || len(r.Changes) != 1 || r.Changes[0].Status != flow.HoldingMatched || r.Changes[0].ShareDelta != nil ||
		r.Changes[0].RatioDelta != nil || r.Previous.Positions[0].CalculatedRatio != nil || r.Current.Positions[0].Shares.Source.Missing != model.MissingPlaceholder {
		t.Fatalf("缺列或比例基准不明 %v", err)
	}
	now.Replaces = "absent"
	now.Version = "correction"
	released, err := model.ParseInstant("2024-04-21T08:00:00+08:00")
	if err != nil {
		t.Fatal(err)
	}
	now.Published = model.Publication{At: &released}
	client := holderClient(t, now)
	q.AsOf = released.Time().Add(-time.Nanosecond)
	r, err = flow.QueryHolderPositions(ctx, client, holderSelection, q)
	if !errors.Is(err, model.ErrNotCovered) || r.Current.Status != flow.HolderUnavailable || r.Current.Selected != nil {
		t.Fatal("仅收更正，不能断言原版尚未披露")
	}
	q.AsOf = released.Time()
	r, err = flow.QueryHolderPositions(ctx, client, holderSelection, q)
	if err != nil || !r.Current.MissingOriginal || r.Current.Selected == nil || r.Previous.Status != flow.HolderUnavailable || len(r.Changes) != 0 {
		t.Fatal("缺失上期或缺少初版未注明")
	}
	q.Table = flow.MajorHolders
	if _, err = flow.QueryHolderPositions(ctx, client, holderSelection, q); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal("机构持仓替代主要股东")
	}
}

func TestHolderConflictsAndTruncation(t *testing.T) {
	ctx := context.Background()
	q, a, _ := holderReports(t, flow.MajorHolders)
	b := a
	b.Published.Day = "2024-04-28"
	b.Version, b.Replaces = "b", "first"
	branch := b
	branch.Version = "branch"
	branch.Published.Day = "2024-04-29"
	if r, err := flow.QueryHolderPositions(ctx, holderClient(t, a, b, branch), holderSelection, q); !errors.Is(err, flow.ErrHolderConflict) || r.Current.Selected != nil {
		t.Fatal("从分叉更正选版")
	}
	src, err := flow.NewHolderSource(holderSelection.Source, 1, a, b)
	if err != nil {
		t.Fatal(err)
	}
	c := guanchao.NewClient(guanchao.WithPageLimit(1))
	if err = src.Register(c); err != nil {
		t.Fatal(err)
	}
	if r, err := flow.QueryHolderPositions(ctx, c, holderSelection, q); !errors.Is(err, guanchao.ErrPageLimit) || !errors.Is(err, model.ErrPartial) || r.Current.Selected != nil {
		t.Fatalf("未取全仍选版 %v", err)
	}
	a.Depth, a.Complete = 2, true
	if _, err = flow.QueryHolderPositions(ctx, holderClient(t, a), holderSelection, q); !errors.Is(err, model.ErrInvalidValue) {
		t.Fatal("虚报完整排名")
	}
	a.Complete = false
	a.Positions[0].Shares = value(t, "1", model.UnitFundShare, "")
	if _, err = flow.QueryHolderPositions(ctx, holderClient(t, a), holderSelection, q); !errors.Is(err, model.ErrUnitMismatch) {
		t.Fatal("基金份额当作股")
	}
	if _, err = flow.QueryHolderCounts(ctx, c, holderSelection, q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal("表类型交叉")
	}
}

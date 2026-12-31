package stock_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// 同一身份先改名、后换码；摘牌后另一只股票使用其原始代码。
func historicalDates(t *testing.T) (*security.History, *security.Directory, stock.HistoricalDailyRequest) {
	t.Helper()
	s := security.Scope{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock}
	pub := model.Publication{Day: "2000-03-01", Zone: "Asia/Shanghai"}
	q := stock.HistoricalDailyRequest{ID: "first", Scope: s, AsOf: time.Date(2000, 3, 2, 0, 0, 0, 0, time.UTC)}
	line := security.Timeline{Scope: s, ID: q.ID}
	snap := security.Snapshot{Scope: s, Published: pub, Dates: model.DateRange{Start: "2000-01-20", End: "2000-02-03"}}
	for _, v := range []struct {
		day        model.Date
		phase      security.Listing
		code, name string
	}{
		{"2000-01-20", security.BeforeListing, "", ""},
		{"2000-01-24", security.Listed, "000001", "旧名"},
		{"2000-01-25", security.Listed, "000001", "新名"},
		{"2000-01-26", security.ListingSuspended, "000001", "新名"},
		{"2000-01-27", security.Listed, "000002", "新名"},
		{"2000-01-28", security.DelistingPeriod, "000002", "新名退"},
		{"2000-01-31", security.TradingEnded, "000002", "新名退"},
		{"2000-02-01", security.Delisted, "000001", "另一证券"},
		{"2000-02-02", security.Listed, "", ""},
	} {
		q.Days = append(q.Days, v.day)
		dates := model.DateRange{Start: v.day, End: v.day}
		line.Listings = append(line.Listings, security.Period[security.Listing]{Key: string(v.day), Value: v.phase, Dates: dates, Published: pub})
		if v.code != "" {
			stable := q.ID
			if v.phase == security.Delisted {
				stable = "second"
			}
			id := request().ID
			id.Code = v.code
			snap.Entries = append(snap.Entries, security.Entry{ID: stable, Instrument: id, Dates: dates, ShortName: v.name})
		}
	}
	h, err := security.NewHistory("events", []security.Timeline{line})
	if err != nil {
		t.Fatal(err)
	}
	d, err := security.NewDirectory("identity", []security.Snapshot{snap}, s)
	if err != nil {
		t.Fatal(err)
	}
	return h, d, q
}

func TestHistoricalDailyIdentityAndGaps(t *testing.T) {
	h, d, q := historicalDates(t)
	calls := 0
	c, sel := client(t, func(_ context.Context, r stock.DailyRequest, _ string) (guanchao.Page[stock.DailyInput], error) {
		calls++
		if r.ID == request().ID {
			return page(r, row("2000-01-24"), row("2000-01-25")), nil
		}
		return page(r), nil
	})
	got, err := stock.QueryHistoricalDaily(t.Context(), c, sel, h, d, q)
	if calls != 2 || len(got.States) != len(q.Days) || len(got.Quotes) != 2 || !errors.Is(err, model.ErrNotCovered) || !errors.Is(err, stock.ErrMissingDay) || !errors.Is(err, model.ErrPartial) {
		t.Fatal("未区分身份缺失和行情缺报", calls, got.Quotes, err)
	}
	first, last := got.Quotes[0], got.Quotes[1]
	if first.Err != nil || len(first.Daily.Result.Records) != 2 || !slices.Equal(first.Request.Expected, q.Days[1:3]) ||
		last.Request.ID.Code != "000002" || !slices.Equal(last.Daily.Gaps, q.Days[4:6]) {
		t.Fatal("查询跨越停市、未知身份或终止日")
	}
	for i, state := range got.States {
		if len(state.Records) != 1 {
			t.Fatal(i, state)
		}
		v := state.Records[0].Value
		if v.ID != q.ID || v.Day != q.Days[i] || v.Listing == nil || v.DirectorySource != "identity" {
			t.Fatal(i, v)
		}
	}
	if got.States[0].Records[0].Value.Listing.Value != security.BeforeListing ||
		got.States[1].Records[0].Value.ShortName != "旧名" || got.States[2].Records[0].Value.ShortName != "新名" ||
		got.States[7].Records[0].Value.Identity != nil || got.States[7].Records[0].Value.Listing.Value != security.Delisted ||
		got.States[8].Completeness != model.Partial {
		t.Fatal("同码、名称或存续期混用")
	}
}

func TestHistoricalDailyUncertainAndDenied(t *testing.T) {
	h, d, q := historicalDates(t)
	calls := 0
	c, sel := client(t, func(context.Context, stock.DailyRequest, string) (guanchao.Page[stock.DailyInput], error) {
		calls++
		return guanchao.Page[stock.DailyInput]{}, model.ErrUnauthorized
	})
	for _, tc := range []struct {
		visibleOffset int
		want          error
	}{{-1, model.ErrNotCovered}, {0, model.ErrTimeUncertain}} {
		cutoff := q
		cutoff.AsOf = time.Date(2000, 3, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, tc.visibleOffset)
		got, err := stock.QueryHistoricalDaily(t.Context(), c, sel, h, d, cutoff)
		if calls != 0 || !errors.Is(err, tc.want) || len(got.Quotes) != 0 {
			t.Fatal(cutoff.AsOf, calls, got.Quotes, err)
		}
	}
	invalid := q
	invalid.Days = []model.Date{"2000-01-24", "2000-03-02"}
	if _, err := stock.QueryHistoricalDaily(t.Context(), c, sel, h, d, invalid); !errors.Is(err, model.ErrInvalidRequest) || calls != 0 {
		t.Fatal("当日日线或在校验日期前即发请求", err, calls)
	}
	got, err := stock.QueryHistoricalDaily(t.Context(), c, sel, h, d, q)
	if calls != 1 || !errors.Is(err, model.ErrUnauthorized) || len(got.Quotes) != 2 || !got.Quotes[1].Skipped {
		t.Fatal("拒权后仍查新码", calls, got.Quotes, err)
	}
}

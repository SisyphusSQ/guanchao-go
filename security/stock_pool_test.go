package security_test

import (
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

func TestHistoricalStockPool(t *testing.T) {
	h := history(t, lifecycle())
	early := sample(sz, "one", "000007")
	late := sample(sz, "one", "000017")
	early.Entries[0].Dates = model.DateRange{Start: "2024-02-03", End: "2024-02-03"}
	late.Entries[0].Dates = model.DateRange{Start: "2024-02-04", End: "2024-02-11"}
	late.Entries[0].ShortName = ""
	early.Entries = append(early.Entries, late.Entries[0])
	d := directory(t, []security.Snapshot{early}, sz)
	for _, tc := range []struct {
		day        model.Date
		code, name string
		phase      security.Listing
		decision   security.Membership
	}{
		{"2024-02-03", "000007", "雨辰", security.Listed, security.Included},
		{"2024-02-04", "000017", "蓝宇", security.Listed, security.Included},
		{"2024-02-07", "000017", "*ST蓝宇", security.ListingSuspended, security.Included},
		{"2024-02-08", "000017", "蓝宇", security.Listed, security.Included},
		{"2024-02-11", "000017", "蓝宇退", security.TradingEnded, security.Included},
		{"2024-02-12", "", "蓝宇退", security.Delisted, security.Excluded},
	} {
		r, err := h.StockPool(t.Context(), d, sz, tc.day, cutoff)
		if err != nil || len(r.Records) != 1 || r.Meta.Origin != model.OriginDerived || r.Meta.Source != "sample-history" {
			t.Fatal(tc.day, r, err)
		}
		v := r.Records[0].Value
		if v.ID != "one" || v.DirectorySource != "demo" || v.ShortName != tc.name || v.Listed.Status != tc.decision || v.Listing == nil || v.Listing.Value != tc.phase {
			t.Fatal(tc.day, v)
		}
		if tc.code == "" {
			if v.Identity != nil {
				t.Fatal("摘牌后用旧代码补齐当日身份")
			}
		} else {
			if v.Identity == nil || v.Identity.Instrument.Code != tc.code || v.Identity.Codes["prefix"] != "x."+tc.code {
				t.Fatal(tc.day, v.Identity)
			}
			v.Identity.Codes["prefix"] = "mutated"
		}
	}
	// 只有该日后才披露的上市记录不能提前泄露摘牌身份。
	r, err := h.StockPool(t.Context(), d, sz, "2024-02-12", time.Date(2024, 2, 19, 0, 0, 0, 0, time.UTC))
	if err != nil || !r.Empty() {
		t.Fatal(r, err)
	}
}

func TestHistoricalStockPoolUncertainty(t *testing.T) {
	h := history(t, lifecycle())
	current := sample(sz, "one", "000077")
	current.Dates.Start = "2024-02-26"
	d := directory(t, []security.Snapshot{current}, sz)
	r, err := h.StockPool(t.Context(), d, sz, "2024-02-04", cutoff)
	if !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || r.Records[0].Value.Identity != nil || r.Records[0].Value.ShortName != "蓝宇" {
		t.Fatal(r, err)
	}
	r, err = h.StockPool(t.Context(), d, sz, "2024-02-26", cutoff)
	if !errors.Is(err, model.ErrNotCovered) || len(r.Records) != 1 || r.Records[0].Value.Listed.Status != security.Undetermined {
		t.Fatal(r, err)
	}
	other := sample(sz, "one", "000077")
	d = directory(t, []security.Snapshot{other}, sz)
	r, err = h.StockPool(t.Context(), d, sz, "2024-02-04", cutoff)
	if !errors.Is(err, security.ErrHistoryConflict) || len(r.Records) != 1 || r.Records[0].Value.ShortName != "" || r.Records[0].Value.NamePeriod == nil || r.Records[0].Value.Identity.ShortName == "" {
		t.Fatal(r, err)
	}
	r, err = h.StockPool(t.Context(), d, sz, "2024-02-04", time.Date(2024, 2, 20, 0, 0, 0, 0, time.UTC))
	if !errors.Is(err, model.ErrTimeUncertain) || len(r.Records) != 1 || r.Records[0].Value.ShortName != "" || r.Records[0].Value.Listing != nil {
		t.Fatal(r, err)
	}
}

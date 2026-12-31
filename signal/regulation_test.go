package signal_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/signal"
)

func regulationOrigin(id string, day model.Date) content.Origin {
	o := moveOrigin(id, day)
	o.ID.Namespace = "szse"
	o.Publisher = "深圳证券交易所"
	return o
}

func regulationIndex(t *testing.T, f signal.RegulationFile) *signal.RegulationIndex {
	t.Helper()
	raw, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := signal.ReadRegulation(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	return idx
}

func TestFormalRelease(t *testing.T) {
	at, _ := model.ParseInstant("2025-01-20T18:00:00+08:00")
	entry := signal.WatchEntry{Stock: moveStock(), Kind: signal.WatchPriority, Origin: regulationOrigin("A", "2025-01-02"), Effective: "2025-01-06", Through: "2025-01-17", Release: &signal.WatchRelease{Origin: regulationOrigin("B", "2025-01-09"), Effective: "2025-01-10"}}
	f := signal.RegulationFile{Venue: model.VenueXSHE, Dates: model.DateRange{Start: "2025-01-01", End: "2025-01-20"}, Collected: at, Complete: true, Kind: entry.Kind, Entries: signal.WatchList{entry}}
	idx := regulationIndex(t, f)
	q := signal.WatchQuery{Kind: entry.Kind, Stock: &entry.Stock, Day: "2025-01-10"}
	for _, tc := range []struct {
		cutoff int
		want   signal.WatchStatus
		cause  error
	}{
		{1, "", nil}, {2, "", model.ErrTimeUncertain}, {8, signal.WatchActive, nil}, {9, signal.WatchUnknown, model.ErrTimeUncertain}, {10, signal.WatchReleased, nil}, {21, signal.WatchReleased, model.ErrNotCovered},
	} {
		q.AsOf = time.Date(2025, 1, tc.cutoff, 1, 0, 0, 0, time.UTC)
		out, err := idx.Watch(t.Context(), q)
		if !errors.Is(err, tc.cause) {
			t.Fatal(tc, err, out)
		}
		if tc.want == "" {
			if len(out.Records) != 0 || out.Empty() != (tc.cause == nil) {
				t.Fatal(tc, out)
			}
			continue
		}
		if len(out.Records) != 1 || out.Records[0].Value.Status != tc.want || (out.Records[0].Value.Entry.Release != nil) != (tc.want == signal.WatchReleased) {
			t.Fatal(tc, out)
		}
	}
	q.Kind = signal.WatchRisk
	if _, err := idx.Watch(t.Context(), q); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
	f.Entries[0].Origin.Publisher = "券商风险转告"
	raw, _ := json.Marshal(f)
	if _, err := signal.ReadRegulation(bytes.NewReader(raw)); !errors.Is(err, model.ErrData) {
		t.Fatal(err)
	}
}

func TestFormalEvents(t *testing.T) {
	at, _ := model.ParseInstant("2025-01-20T18:00:00+08:00")
	f := signal.RegulationFile{Venue: model.VenueXSHE, Dates: model.DateRange{Start: "2025-01-01", End: "2025-01-20"}, Collected: at, Complete: true, Events: []signal.MoveEvent{}}
	q := signal.MoveQuery{Stock: moveStock(), Dates: f.Dates, AsOf: at.Time()}
	if out, err := regulationIndex(t, f).Events(t.Context(), q); err != nil || !out.Empty() {
		t.Fatal(err, out)
	}
	f.Complete, f.Truncated = false, true
	event := signal.MoveEvent{Stock: q.Stock, ID: signal.MoveIdentity{Rule: "原件分类", Version: "原版", EventID: "01"}, Day: "2025-01-08", Origin: regulationOrigin("A", "2025-01-09")}
	f.Events = []signal.MoveEvent{event, event}
	idx := regulationIndex(t, f)
	if out, err := idx.Events(t.Context(), q); !errors.Is(err, guanchao.ErrTruncated) || len(out.Records) != 1 || out.Meta.Source != "szse" || out.Meta.Method != model.MethodFile {
		t.Fatal(err, out)
	}
	q.AsOf = time.Date(2025, 1, 9, 1, 0, 0, 0, time.UTC)
	if out, err := idx.Events(t.Context(), q); !errors.Is(err, model.ErrTimeUncertain) || len(out.Records) != 0 {
		t.Fatal(err, out)
	}
}

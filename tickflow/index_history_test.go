package tickflow_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/index"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

var indexID = model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetIndex, Code: "000001"}

func historyClient(t *testing.T, id model.InstrumentID, response providertest.Reply) (*gc.Client, *providertest.Recorder) {
	t.Helper()
	rec := providertest.NewRecorder(time.Time{}, response)
	confirmed := map[model.InstrumentID]model.DateRange{id: daily.Dates}
	c, err := tickflow.NewIndexHistoryClient(tickflow.IndexConfig{Transport: rec}, confirmed, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	delete(confirmed, id)
	return c, rec
}

func TestIndexHistoryScope(t *testing.T) {
	ep := index.ReportedDailyEndpoint()
	c, rec := historyClient(t, indexID, reply(`{"data":{}}`))
	days := []model.Date{daily.Dates.Start, daily.Dates.End}
	other := indexID
	other.Code = "000300"
	missingUse := selected
	missingUse.Use = ""
	if _, err := gc.Query(t.Context(), c, ep, missingUse, index.ReportedDailyRequest{ID: indexID, Days: days}); err == nil {
		t.Fatal("未声明用途")
	}
	for _, tc := range []struct {
		id   model.InstrumentID
		days []model.Date
		want error
	}{
		{sh, days, model.ErrInvalidRequest},
		{other, days, model.ErrUnsupported},
		{indexID, nil, model.ErrInvalidRequest},
		{indexID, []model.Date{daily.Dates.End, daily.Dates.Start}, model.ErrInvalidRequest},
		{indexID, []model.Date{daily.Dates.Start, daily.Dates.Start}, model.ErrInvalidRequest},
		{indexID, []model.Date{"2024-01-01"}, model.ErrNotCovered},
	} {
		if _, err := gc.Query(t.Context(), c, ep, selected, index.ReportedDailyRequest{ID: tc.id, Days: tc.days}); !errors.Is(err, tc.want) {
			t.Fatal(tc, err)
		}
	}
	if len(rec.Calls()) != 0 {
		t.Fatal("无效请求耗费额度")
	}
	if _, err := tickflow.NewIndexHistoryClient(tickflow.IndexConfig{Transport: rec}, map[model.InstrumentID]model.DateRange{sh: daily.Dates}); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
}

func TestIndexHistory(t *testing.T) {
	for venue, symbol := range map[model.Venue]string{model.VenueXSHG: "000001.SH", model.VenueXSHE: "399001.SZ", model.VenueBJSE: "899050.BJ"} {
		id := indexID
		id.Venue, id.Code = venue, symbol[:6]
		fixture := strings.NewReplacer("000008.SZ", symbol, "[5,3]", "[0,3]").Replace(rows)
		c, rec := historyClient(t, id, reply(fixture))
		q := index.ReportedDailyRequest{ID: id, Days: []model.Date{"2024-01-02", "2024-01-03"}}
		r, err := gc.Query(t.Context(), c, index.ReportedDailyEndpoint(), selected, q)
		if !errors.Is(err, index.ErrUnverifiedTurnover) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 2 || len(r.Failures) != 2 || len(rec.Calls()) != 1 {
			t.Fatal(r, err)
		}
		a, b := r.Records[0].Value, r.Records[1].Value
		if r.Meta.Collected == nil || r.Meta.Precision != model.PrecisionDate || r.Records[0].Meta.Coverage.Dates.End != a.Day || a.ID != id || a.Symbol != symbol || a.Zone != "Asia/Shanghai" || a.High.String() != "10.50" || a.RawVolume.String() != "0" || b.RawAmount.String() != "3120" {
			t.Fatal(r)
		}
		if _, err := json.Marshal(r); err != nil {
			t.Fatal(err)
		}
	}
}

func TestIndexHistoryGaps(t *testing.T) {
	closeOnly := `{"data":{"000001.SH":{"timestamp":[1704211200000],"close":[13.40]}}}`
	duplicate := strings.NewReplacer("[1704211200000]", "[1704124800000,1704211200000,1704124800000]", "[13.40]", "[13.41,13.40,13.42]").Replace(closeOnly)
	invalid := strings.NewReplacer("000008.SZ", "000001.SH", "10.50", "9.9", "[5,3]", "[null,-1]").Replace(rows)
	for _, tc := range []struct {
		name       string
		response   providertest.Reply
		want, also error
		n          int
	}{
		{"only close", reply(closeOnly), index.ErrMissingDay, index.ErrMissingField, 1},
		{"unresolved duplicates", reply(duplicate), gc.ErrKeyConflict, gc.ErrTruncated, 1},
		{"bad points", reply(invalid), model.ErrData, index.ErrMissingField, 2},
		{"misaligned", reply(strings.Replace(closeOnly, "[13.40]", "[]", 1)), model.ErrProtocol, nil, 0},
		{"wrong date", reply(strings.Replace(closeOnly, "1704211200000", "1704211200001", 1)), model.ErrProtocol, nil, 0},
		{"wrong symbol", reply(rows), model.ErrProtocol, nil, 0},
		{"uncovered", reply(`{"data":{}}`), model.ErrNotCovered, nil, 0},
		{"denied", providertest.Reply{Status: http.StatusForbidden}, model.ErrUnauthorized, nil, 0},
		{"limited", providertest.Reply{Status: http.StatusTooManyRequests}, model.ErrRateLimited, nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, rec := historyClient(t, indexID, tc.response)
			q := index.ReportedDailyRequest{ID: indexID, Days: []model.Date{"2024-01-02", "2024-01-03"}}
			r, err := gc.Query(t.Context(), c, index.ReportedDailyEndpoint(), selected, q)
			if !errors.Is(err, tc.want) || tc.also != nil && !errors.Is(err, tc.also) || len(r.Records) != tc.n || len(rec.Calls()) != 1 {
				t.Fatal(r, err)
			}
			if tc.n == 1 {
				v := r.Records[0].Value
				if v.Day != q.Days[1] || v.Close.String() != "13.40" || v.Open != nil || v.RawAmount != nil {
					t.Fatal(v, r.Failures)
				}
			}
			if tc.name == "only close" {
				found := false
				for _, gap := range r.Failures {
					if errors.Is(gap.Err, index.ErrMissingDay) && gap.Coverage.Dates.Start == q.Days[0] {
						found = true
					}
				}
				if !found {
					t.Fatal("缺报日期不明确")
				}
			}
			if tc.n == 2 && (r.Records[0].Value.Close != nil || r.Records[0].Value.RawAmount == nil || r.Records[1].Value.RawVolume != nil) {
				t.Fatal(r)
			}
			if _, err := json.Marshal(r); err != nil {
				t.Fatal(err)
			}
		})
	}
}

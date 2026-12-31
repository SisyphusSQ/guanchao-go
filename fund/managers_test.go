package fund_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/fund"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestManagerHistoryHandover(t *testing.T) {
	at := func(s string) time.Time { return navAt("2025-05-" + s + "+08:00").At.Time() }
	old := fund.ManagerTerm{TermID: "one", PersonID: "A", Name: "同名", Appointment: "2025-04-01", Published: release("2025-04-30"), Reference: "roster", Version: "1", ServedThrough: "2025-04-30"}
	other := old
	other.PersonID, other.TermID = "B", "two"
	depart := old
	depart.Published = release("2025-05-03")
	depart.Reference, depart.Version = "handover", "2"
	depart.Departure = "2025-05-05"
	join := fund.ManagerTerm{TermID: "three", PersonID: "C", Name: "接任", Appointment: depart.Departure, Reference: "handover", Version: "1", Published: depart.Published}
	serving := other
	serving.Published, serving.Version, serving.ServedThrough = release("2025-05-06"), "2", "2025-05-06"
	h := fund.ManagerHistory{Source: "issuer", Product: "demo", Dates: dates("2025-04-01", "2025-05-31"), Through: at("20T00:00:00"), Terms: []fund.ManagerTerm{old, other, old, depart, join, serving}}
	r, err := h.Lookup("2025-04-30", at("01T00:00:00"))
	if err != nil || len(r.Records) != 2 || r.Records[0].Value.State != fund.ManagerServing || r.Records[1].Value.State != fund.ManagerServing || r.Records[0].Value.DepartureKnown || r.Records[0].Value.Departure != "" {
		t.Fatal(r, err)
	}
	r, err = h.Lookup("2025-05-02", at("03T11:00:00"))
	if !errors.Is(err, model.ErrTimeUncertain) || len(r.Records) != 1 || r.Records[0].Value.PersonID != "B" || r.Records[0].Value.State != fund.ManagerUnconfirmed {
		t.Fatal(r, err)
	}
	r, err = h.Lookup("2025-05-04", at("04T00:00:00"))
	if !errors.Is(err, fund.ErrManagerCoverage) || len(r.Records) != 3 || r.Records[0].Value.State != fund.ManagerServing || !r.Records[0].Value.DepartureKnown || r.Records[2].Value.State != fund.ManagerUpcoming {
		t.Fatal(r, err)
	}
	r, err = h.Lookup("2025-05-05", at("07T00:00:00"))
	if err != nil || len(r.Records) != 3 || r.Records[0].Value.State != fund.ManagerDeparted || r.Records[1].Value.State != fund.ManagerServing || r.Records[2].Value.State != fund.ManagerServing || r.Records[2].Value.DepartureKnown {
		t.Fatal(r, err)
	}
	if _, err := json.Marshal(r); err != nil {
		t.Fatal(err)
	}
	h.Through = time.Time{}
	if _, err = h.Lookup("2025-05-05", at("07T00:00:00")); !errors.Is(err, model.ErrPartial) || !errors.Is(err, fund.ErrManagerCoverage) {
		t.Fatal(err)
	}
}

func TestManagerConflict(t *testing.T) {
	pub := navAt("2025-05-01T00:00:00+08:00")
	v := fund.ManagerTerm{TermID: "1", PersonID: "one", Name: "一", Appointment: "2025-05-01", Published: pub, Version: "1", Reference: "notice"}
	h := fund.ManagerHistory{Source: "issuer", Product: "fund", Dates: dates(v.Appointment, v.Appointment), Through: pub.At.Time()}
	dup := v
	dup.TermID = "2"
	h.Terms = []fund.ManagerTerm{v, dup}
	r, err := h.Lookup(v.Appointment, h.Through)
	if !errors.Is(err, model.ErrVersionConflict) || len(r.Records) != 2 || r.Records[0].Value.State != fund.ManagerUnconfirmed || r.Records[1].Value.State != fund.ManagerUnconfirmed {
		t.Fatal(err, r)
	}
	dup.TermID = v.TermID
	dup.PersonID = "two"
	dup.Published = navAt("2025-05-01T15:00:00+08:00")
	h.Terms[1] = dup
	h.Through = dup.Published.At.Time()
	if r, err = h.Lookup(v.Appointment, pub.At.Time()); err != nil || len(r.Records) != 1 {
		t.Fatal(err, r)
	}
	if r, err = h.Lookup(v.Appointment, h.Through); !errors.Is(err, model.ErrVersionConflict) || len(r.Records) != 0 {
		t.Fatal(err, r)
	}
}

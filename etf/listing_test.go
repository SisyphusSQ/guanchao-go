package etf_test

import (
	"errors"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2/etf"
	"github.com/SisyphusSQ/guanchao-go/v2/fund"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestResolveListing(t *testing.T) {
	id := model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: "etf", Code: "510300"}
	want := etf.Listing{Instrument: id, Key: fund.ShareKey{Market: "CN", Product: "issuer-fund", Share: "issued-unit"}}
	d := directory(t, want)
	now := at("2025-06-09T15:00:00+08:00").Time()
	if got, err := etf.ResolveListing(t.Context(), d, id, day, now); err != nil || got != want {
		t.Fatal(got, err)
	}
	if _, err := etf.ResolveListing(t.Context(), d, id, day, at("2025-05-03T13:59:59Z").Time()); err == nil {
		t.Fatal("用了未来目录")
	}
	wrong := id
	wrong.Venue = "XSHE"
	if _, err := etf.ResolveListing(t.Context(), d, wrong, day, now); !errors.Is(err, model.ErrCodeNotFound) {
		t.Fatal(err)
	}
	wrong = id
	wrong.Asset = "fund"
	if _, err := etf.ResolveListing(t.Context(), d, wrong, day, now); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
}

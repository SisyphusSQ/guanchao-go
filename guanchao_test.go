package guanchao_test

import (
	"errors"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestNewInstrumentID(t *testing.T) {
	want := model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000001"}
	got, err := guanchao.NewInstrumentID(want.Market, want.Venue, want.Asset, want.Code)
	if err != nil || got != want {
		t.Fatalf("NewInstrumentID() = %+v, %v, want %+v, nil", got, err, want)
	}

	for _, id := range []model.InstrumentID{
		{Venue: "XSHE", Asset: "stock", Code: "000001"},
		{Market: "CN", Asset: "stock", Code: "000001"},
		{Market: "CN", Venue: "XSHE", Code: "000001"},
		{Market: "CN", Venue: "XSHE", Asset: "stock", Code: " 000001"},
	} {
		got, err := guanchao.NewInstrumentID(id.Market, id.Venue, id.Asset, id.Code)
		if !errors.Is(err, model.ErrInvalidInstrumentID) || got != (model.InstrumentID{}) {
			t.Errorf("invalid ID %+v: got %+v, %v", id, got, err)
		}
	}
}

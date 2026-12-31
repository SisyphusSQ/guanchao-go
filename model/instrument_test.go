package model_test

import (
	"encoding/json"
	"errors"
	"maps"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestInstrumentIdentity(t *testing.T) {
	// 合成身份只验证主键语义，不表示对应证券实际挂牌。
	samples := []struct {
		market model.Market
		venue  model.Venue
		asset  model.AssetClass
		code   string
		text   string
	}{
		{model.MarketCN, model.VenueXSHG, model.AssetStock, "000001", "CN:XSHG:stock:000001"},
		{model.MarketCN, model.VenueXSHE, model.AssetStock, "000001", "CN:XSHE:stock:000001"},
		{model.MarketCN, model.VenueXSHG, model.AssetIndex, "000001", "CN:XSHG:index:000001"},
		{model.MarketCN, model.VenueBJSE, model.AssetStock, "920001", "CN:BJSE:stock:920001"},
		{"ZZ", "XDEMO", "stock", "000001", "ZZ:XDEMO:stock:000001"},
		{"YY", "XDEMO", "stock", "000001", "YY:XDEMO:stock:000001"},
		{"ZZ", "XDEMO", "fund_share", "Ab.C/2:Q", "ZZ:XDEMO:fund_share:Ab.C/2:Q"},
		{"ZZ", "XDEMO", "fund_share", "AB.C/2:Q", "ZZ:XDEMO:fund_share:AB.C/2:Q"},
	}
	keys := make(map[model.InstrumentID]string)
	for _, sample := range samples {
		t.Run(sample.text, func(t *testing.T) {
			id, err := guanchao.NewInstrumentID(sample.market, sample.venue, sample.asset, sample.code)
			if err != nil {
				t.Fatal(err)
			}
			if previous, ok := keys[id]; ok {
				t.Fatalf("key conflicts with %s", previous)
			}
			keys[id] = sample.text

			text, err := id.MarshalText()
			if err != nil || string(text) != sample.text {
				t.Fatalf("MarshalText() = %q, %v", text, err)
			}
			var parsed model.InstrumentID
			if err := parsed.UnmarshalText(text); err != nil || parsed != id {
				t.Fatalf("text round trip: %+v, %v", parsed, err)
			}
		})
	}

	data, err := json.Marshal(keys)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[model.InstrumentID]string
	if err := json.Unmarshal(data, &decoded); err != nil || !maps.Equal(decoded, keys) {
		t.Fatalf("JSON map round trip: %v, %v", decoded, err)
	}
}

func TestInvalidInstrumentID(t *testing.T) {
	for _, text := range []string{
		"", "CN:XSHE:stock", "CN::stock:1", "CN:XSHE:stock:", "CN:XSHG:stock:\xff",
		"cn:XSHE:stock:1", "CN:xshe:stock:1", "CN:XSHE:Stock:1", "CN:XSHE:stock:A\nB",
		"ZZ:XSHE:stock:1", "ZZ:XSHG:index:1", "ZZ:BJSE:stock:1",
	} {
		got, err := model.ParseInstrumentID(text)
		if !errors.Is(err, model.ErrInvalidInstrumentID) || got != (model.InstrumentID{}) {
			t.Errorf("ParseInstrumentID(%q) = %+v, %v", text, got, err)
		}
	}
	if _, err := model.ParseInstrumentID("000001"); !errors.Is(err, model.ErrUnqualifiedCode) {
		t.Errorf("bare code: %v", err)
	}
	bad := model.InstrumentID{Market: "ZZ", Venue: "XSHE", Asset: "stock", Code: "000001"}
	if _, err := json.Marshal(bad); !errors.Is(err, model.ErrInvalidInstrumentID) {
		t.Errorf("invalid market and venue: %v", err)
	}

	previous := model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000001"}
	for _, data := range []string{`null`, `"000001"`, `"ZZ:XSHE:stock:1"`, `123`, `"CN:XSHE:stock:\ud800"`, "\"CN:XSHE:stock:\xff\""} {
		got := previous
		if err := json.Unmarshal([]byte(data), &got); !errors.Is(err, model.ErrInvalidInstrumentID) || got != previous {
			t.Errorf("decode %s: %+v, %v", data, got, err)
		}
	}
}

func TestResolveCode(t *testing.T) {
	stock := model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000001"}
	index := model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: "index", Code: "000001"}
	other := model.InstrumentID{Market: "ZZ", Venue: "XDEMO", Asset: "stock", Code: "Ab"}
	if got, err := model.ResolveCode("000001", []model.InstrumentID{stock, other, stock}); err != nil || got != stock {
		t.Fatalf("unique code with duplicate entries: %+v, %v", got, err)
	}
	for _, candidates := range [][]model.InstrumentID{{stock, index}, {index, stock}} {
		got, err := model.ResolveCode("000001", candidates)
		if !errors.Is(err, model.ErrAmbiguousCode) || got != (model.InstrumentID{}) {
			t.Errorf("ambiguous code: %+v, %v", got, err)
		}
	}
	if _, err := model.ResolveCode("AB", []model.InstrumentID{other}); !errors.Is(err, model.ErrCodeNotFound) {
		t.Errorf("unexpected case-insensitive match: %v", err)
	}
	if _, err := model.ResolveCode("1", []model.InstrumentID{{Code: "1"}}); !errors.Is(err, model.ErrInvalidInstrumentID) {
		t.Errorf("invalid candidate: %v", err)
	}
}

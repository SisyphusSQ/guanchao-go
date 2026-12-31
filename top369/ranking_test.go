package top369_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/sector"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
	ts "github.com/SisyphusSQ/guanchao-go/v2/top369"
)

func rankDirectory(t *testing.T, q ts.FlowRankQuery, complete bool, codes ...string) *sector.Directory {
	t.Helper()
	a := sector.Archive{Header: sector.Header{Key: q.Key, Published: model.Publication{Day: "2025-06-10", Zone: "Asia/Shanghai"},
		Dates: model.DateRange{Start: q.Day, End: q.Day}, Edition: "A", Scope: "demo", Complete: complete, Snapshot: true}, Rows: []sector.Assignment{}}
	for _, code := range codes {
		a.Nodes = append(a.Nodes, sector.Node{Code: code, Level: 1})
	}
	raw, err := json.Marshal([]sector.Archive{a})
	if err != nil {
		t.Fatal(err)
	}
	refs, err := security.NewDirectory("symbols", nil)
	if err != nil {
		t.Fatal(err)
	}
	d, err := sector.Read("edition", bytes.NewReader(raw), refs)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestFlowRanksAndPositions(t *testing.T) {
	in := ts.FlowQuery{System: ts.THSConcept, Day: day}
	body := `{"code":200,"data":{"source":"ths_gn","date":"2025-06-12","total":3,"rows":[
	{"code":"885001.TI","date":"2025-06-12","close":35,"level":1,"pct_chg":-1.2,"inflow":13,"outflow":3,"net_inflow":10},
	{"code":"885002","date":"2025-06-12","close":10,"level":1,"pct_chg":1.30,"inflow":12,"outflow":2,"net_inflow":10.00},
	{"code":"885003","date":"2025-06-12","close":14,"level":1,"pct_chg":0,"inflow":4,"outflow":6,"net_inflow":-2}]}}`
	r, err := gc.Query(t.Context(), source(t, ts.ConceptFlows, in, 200, body), ts.ConceptFlowEndpoint(), sel, in)
	if !errors.Is(err, ts.ErrFlowCoverage) || len(r.Records) != 3 {
		t.Fatal(err)
	}
	rows := []ts.SectorFlow{r.Records[0].Value, r.Records[1].Value, r.Records[2].Value}
	q := ts.FlowRankQuery{Key: rows[0].Key, Level: 1, Day: day, AsOf: r.Meta.Collected.Time()}
	q.Key.Version = "v1"
	d := rankDirectory(t, q, true, "885003", "885002", "885001")
	v, err := ts.CompareSectorFlows(t.Context(), d, q, rows)
	if err != nil || len(v.Boards) != 3 || v.ArchiveSource != "edition" || v.Edition != "A" || v.Boards[0].NetRank != 3 || v.Boards[0].ChangeRank != 2 ||
		v.Boards[1].NetRank != 1 || v.Boards[1].ChangeRank != 1 || v.Boards[2].NetRank != 1 || v.Boards[2].ChangeRank != 3 ||
		v.Boards[2].Reported.Row != 1 || v.Boards[2].Reported.RawCode != "885001.TI" {
		t.Fatal(v, err)
	}
	part, err := ts.CompareSectorFlows(t.Context(), d, q, rows[:2])
	if !errors.Is(err, gc.ErrTruncated) || !errors.Is(err, model.ErrPartial) || !part.Truncated || part.Boards[0].Reported != nil || part.Boards[1].ChangeRank != 0 {
		t.Fatal(part, err)
	}
	incomplete := rankDirectory(t, q, false, "885001", "885002")
	part, err = ts.CompareSectorFlows(t.Context(), incomplete, q, rows)
	if !errors.Is(err, ts.ErrFlowCoverage) || len(part.Issues) == 0 || len(part.Unclassified) != 1 || part.Boards[1].NetRank != 0 {
		t.Fatal(part, err)
	}
	q.AsOf = q.AsOf.Add(-time.Second)
	if _, err = ts.CompareSectorFlows(t.Context(), d, q, rows); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal(err)
	}
	q.AsOf = r.Meta.Collected.Time()
	rows[0].NetInflow = rows[2].NetInflow
	v, err = ts.CompareSectorFlows(t.Context(), d, q, rows)
	if !errors.Is(err, ts.ErrFlowOrder) || v.Boards[2].Reported.Row != 1 || v.Boards[2].NetRank != 2 {
		t.Fatal(v, err)
	}
	rows[0].Key.System = "em_gn"
	if _, err = ts.CompareSectorFlows(t.Context(), d, q, rows); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
}

func TestSingleIndustryRankCoverage(t *testing.T) {
	at, _ := model.ParseInstant("2025-06-12T17:00:00+08:00")
	key := sector.Key{Market: model.MarketCN, System: "em", Kind: sector.Industry}
	q := ts.FlowRankQuery{Key: key, Level: 1, Day: day, AsOf: at.Time()}
	q.Key.Version = "v1"
	d := rankDirectory(t, q, true, "BK0101", "BK0102")
	var rows []ts.SectorFlow
	for i, c := range []string{"BK0101", "BK0102"} {
		v, err := model.ParseValue([]string{"9007199254740992", "9007199254740993"}[i], model.UnitCurrency, model.CurrencyCNY)
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, ts.SectorFlow{Code: c, Key: key, Day: day, Received: at, Row: 1, Total: 1, Main: ts.FlowBand{Net: &v}})
	}
	result, err := ts.CompareSectorFlows(t.Context(), d, q, rows)
	if !errors.Is(err, model.ErrNotCovered) || result.Boards[0].NetRank != 2 || result.Boards[1].NetRank != 1 ||
		result.Boards[1].Reported.CrossSection || result.Boards[0].ChangeRank != 0 {
		t.Fatal(result, err)
	}
	rows[0].Received, _ = model.ParseInstant("2025-06-11T23:59:59+08:00")
	if _, err = ts.CompareSectorFlows(t.Context(), d, q, rows); !errors.Is(err, model.ErrInvalidTime) {
		t.Fatal(err)
	}
	rows[0].Received = at
	rows[1].Main.Net.Unit = model.UnitTenThousand
	if _, err = ts.CompareSectorFlows(t.Context(), d, q, rows); !errors.Is(err, model.ErrUnitMismatch) {
		t.Fatal(err)
	}
	rows[1] = rows[0]
	if _, err = ts.CompareSectorFlows(t.Context(), d, q, rows); !errors.Is(err, gc.ErrKeyConflict) {
		t.Fatal(err)
	}
}

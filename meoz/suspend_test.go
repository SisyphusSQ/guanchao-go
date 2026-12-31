package meoz_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2/meoz"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestSuspensions(t *testing.T) {
	read := func(rows ...string) (model.Result[meoz.Suspension], error) {
		raw := `{"code":200,"data":{"fields":["tradedate","suspend_timing","suspend_type","symbol"],"items":[` + strings.Join(rows, ",") + `]}}`
		return meoz.ReadSuspensions(strings.NewReader(raw), page())
	}
	const start = `["20250401","09:51-10:01","S","000011"]`
	const other = `["20250401","11:02-11:12","S","000011"]`
	const resume = `["20250402",null,"R","600012"]`
	const unknown = `["20250403",null,null,"920111"]`
	r, err := read(start, other)
	if err != nil || r.Meta.Source != "meoz.suspend" || len(r.Records) != 2 || r.Meta.Collected == nil || r.Meta.Method != model.MethodFile {
		t.Fatal(r, err)
	}
	first := r.Records[0]
	if first.Value.Symbol != "000011" || first.Value.Zone != "Asia/Shanghai" || first.Value.Day != "2025-04-01" || *first.Value.Type != "S" || *first.Value.Timing != "09:51-10:01" || first.Meta.Coverage.Dates.Start != first.Value.Day {
		t.Fatal(first)
	}
	r, err = read(start, resume, unknown, strings.Replace(start, "000011", "000011.SZ", 1), strings.Replace(start, "20250401", "20250229", 1), strings.Replace(start, `"S"`, `"X"`, 1))
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrNotCovered) || !errors.Is(err, model.ErrInvalidInstrumentID) || !errors.Is(err, model.ErrData) || len(r.Records) != 3 || len(r.Failures) != 5 {
		t.Fatal(r, err)
	}
	if r.Failures[0].Coverage.Dates.Start != "2025-04-02" || r.Failures[0].Instrument != nil || r.Failures[1].Coverage.Dates.Start != "2025-04-03" {
		t.Fatal(r.Failures)
	}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var copy model.Result[meoz.Suspension]
	if err = json.Unmarshal(b, &copy); err != nil || len(copy.Records) != 3 || *copy.Records[1].Value.Type != "R" || copy.Records[1].Value.Timing != nil || copy.Records[2].Value.Type != nil {
		t.Fatal(err, copy)
	}
	if r, err = read(); !errors.Is(err, model.ErrNotCovered) || r.Empty() {
		t.Fatal(r, err)
	}
}

func TestSuspensionPage(t *testing.T) {
	p := page()
	p.Limit = 1
	if _, err := meoz.ReadSuspensions(strings.NewReader(""), p); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
	p = page()
	p.HTTPStatus = 403
	data := strings.NewReader("private")
	if _, err := meoz.ReadSuspensions(data, p); !errors.Is(err, model.ErrUnauthorized) || data.Len() == 0 {
		t.Fatal(err)
	}
}

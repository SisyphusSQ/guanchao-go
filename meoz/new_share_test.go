package meoz_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2/meoz"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestNewShares(t *testing.T) {
	const row = `["SH","688555.SH","发行示例","787555","20251015",12.30,"20251028",12000,1.25e-2,6000000,3400000,20.6,-11.9]`
	const next = `["BJ","920111.BJ",null,null,"20251219",null,null,0,0,12345678901234567,null,null,null]`
	read := func(p meoz.Page, rows ...string) (model.Result[meoz.NewShare], error) {
		raw := `{"code":200,"data":{"fields":["market","symbol","name","subscription_code","subscription_date","issue_price","listed_date","subscription_limit","ballot_rate","issue_quantity","online_issue_quantity","pe","industry_pe"],"items":[` + strings.Join(rows, ",") + `]}}`
		return meoz.ReadNewShares(strings.NewReader(raw), p)
	}
	r, err := read(page(), row)
	if err != nil || len(r.Records) != 1 || r.Meta.Source != "meoz.new_share" || r.Meta.Collected == nil {
		t.Fatal(r, err)
	}
	v := r.Records[0].Value
	if v.ID.Venue != model.VenueXSHG || v.ID.Code != "688555" || *v.SubscriptionCode != "787555" || v.SubscriptionDate != "2025-10-15" || v.ListedDate != "2025-10-28" {
		t.Fatal(v)
	}
	if v.IssuePrice.Number.String() != "12.30" || v.IssuePrice.Currency != model.CurrencyCNY || v.BallotRate.Number.String() != "0.0125" || v.BallotRate.Unit != model.UnitPercent || v.OnlineIssueQuantity.Unit != model.UnitShare || v.IndustryPE.Number.Sign() != -1 {
		t.Fatal(v)
	}
	r, err = read(page(), row, next, strings.Replace(row, "688555.SH", "688555.SZ", 1), strings.Replace(row, "20251028", "20250930", 1), strings.Replace(row, "1.25e-2", "101", 1))
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrNotCovered) || !errors.Is(err, model.ErrInvalidInstrumentID) || !errors.Is(err, model.ErrInvalidValue) || len(r.Records) != 2 || len(r.Failures) != 4 {
		t.Fatal(r, err)
	}
	if r.Failures[0].Instrument.Venue != model.VenueBJSE || r.Failures[0].Coverage.Dates.Start != "2025-12-19" {
		t.Fatal(r.Failures)
	}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var got model.Result[meoz.NewShare]
	if err = json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	x := got.Records[1].Value
	if x.ListedDate != "" || x.SubscriptionCode != nil || x.IssuePrice.Missing != model.MissingEmpty || x.BallotRate.Number.Sign() != 0 || x.IssueQuantity.Number.String() != "12345678901234567" {
		t.Fatal(x)
	}
	p := page()
	p.Limit = 1
	if r, err = read(p, row); !errors.Is(err, meoz.ErrPageBoundary) || len(r.Records) != 1 {
		t.Fatal(r, err)
	}
	p.Limit = 6000
	if r, err = read(p); !errors.Is(err, model.ErrNotCovered) || r.Empty() {
		t.Fatal(r, err)
	}
	p.Limit++
	if _, err = read(p, row); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
}

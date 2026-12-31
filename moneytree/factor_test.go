package moneytree_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/moneytree"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/adjust"
)

func TestFactorProduct(t *testing.T) {
	suite := providertest.Suite[adjust.SnapshotQuery, adjust.Factor]{
		Endpoint: adjust.SnapshotEndpoint(), Selection: selection,
		Setup: func(r *providertest.Recorder) (*guanchao.Client, error) {
			return moneytree.NewFactorClient(moneytree.Config{Transport: r, ConfirmedCNY: []model.InstrumentID{sz}}, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
		},
	}
	const path = "/adj_factor/stock/000008.SZ.csv"
	const columns = "symbol,trade_date,adj_factor\n"
	const first = "000008.SZ,20000131,1.0200\n"
	const second = "000008.SZ,20000201,1.03\n"
	q := adjust.SnapshotQuery{ID: sz, Expected: []model.Date{request.Dates.Start, request.Dates.End}}
	files := func(rows string) []providertest.Reply {
		return []providertest.Reply{issue(path), reply("text/csv", columns+rows)}
	}
	type test = providertest.Case[adjust.SnapshotQuery, adjust.Factor]
	if err := suite.Run(t.Context(),
		test{Name: "reported", Request: q, Replies: files(second + first), WantState: model.Complete, WantRows: 2,
			Inspect: func(r model.Result[adjust.Factor], err error) error {
				f := r.Records[0].Value
				if r.Meta.Collected == nil || f.Published != (model.Publication{}) || f.Version == "" || f.Version != r.Records[1].Value.Version || f.Date != q.Expected[0] || f.Convention != adjust.Multiply || f.Value.Number.String() != "1.0200" {
					return errors.New("累计因子出处或口径错误")
				}
				return nil
			}},
		test{Name: "missing", Request: q, Replies: files(first), WantState: model.Partial, WantRows: 1, WantError: adjust.ErrMissingFactor},
		test{Name: "empty", Request: q, Replies: files(""), WantState: model.Failed, WantError: adjust.ErrMissingFactor},
		test{Name: "conflict", Request: q, Replies: files(first + second + "000008.SZ,20000131,1.04\n" + first), WantState: model.Partial, WantRows: 1, WantError: adjust.ErrFactorConflict},
		test{Name: "invalid", Request: q, Replies: files(first + "000008.SZ,20000201,0\n"), WantState: model.Partial, WantRows: 1, WantError: model.ErrInvalidValue},
		test{Name: "identity", Request: q, Replies: files(first + "000009.SZ,20000201,1.01\n"), WantError: model.ErrProtocol},
		test{Name: "denied", Request: q, Replies: []providertest.Reply{{Status: 403}}, WantError: model.ErrUnauthorized},
		test{Name: "rate", Request: q, Replies: []providertest.Reply{issue(path), {Status: 429}}, WantError: model.ErrRateLimited},
	); err != nil {
		t.Fatal(err)
	}
}

func TestFactorIdentityWindow(t *testing.T) {
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueBJSE, Asset: model.AssetStock, Code: "920000"}
	cfg := moneytree.Config{ConfirmedCNY: []model.InstrumentID{id}, Transport: roundTrip(func(*http.Request) (*http.Response, error) { t.Fatal("未核身份不应签发"); return nil, nil })}
	c, err := moneytree.NewFactorClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		days []model.Date
		want error
	}{
		{[]model.Date{"2025-09-30", "2025-10-09"}, model.ErrNotCovered},
		{[]model.Date{"2025-10-09", "2025-10-09"}, model.ErrInvalidRequest},
		{nil, model.ErrInvalidRequest},
	} {
		_, err := guanchao.Query(t.Context(), c, adjust.SnapshotEndpoint(), selection, adjust.SnapshotQuery{ID: id, Expected: tc.days})
		if !errors.Is(err, tc.want) {
			t.Fatal(err)
		}
	}
}

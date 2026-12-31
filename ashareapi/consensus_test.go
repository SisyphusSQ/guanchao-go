package ashareapi_test

import (
	"errors"
	"strings"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	a "github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const consensusBody = `{"ok":true,"endpoint":"consensus","source":"multi","tier":"pro","data":{"data":[{"code":"sh600000","ok":true,"targetPrice":"12.34","data":[
    {"year":"2026","eps":"0","netProfit":"0","pe":null,"institutionCnt":null},
    {"year":"2027","eps":"-0.20","netProfit":"-1.25","institutionCnt":"0"},
    {"year":"2028Q1","eps":"1.3","netProfitYoy":"-5.6"}
]}]}}`

func getConsensus(t *testing.T, status int, body string) (model.Result[a.ConsensusSnapshot], error) {
	t.Helper()
	c := fixtureAccount(t, a.StockConsensus, accountReply{"consensus?codes=sh600000", status, body})
	return gc.Query(t.Context(), c, a.ConsensusEndpoint(), newsSelection, newsSH)
}

func TestConsensusSource(t *testing.T) {
	r, err := getConsensus(t, 200, consensusBody)
	if !errors.Is(err, a.ErrConsensusBasis) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 {
		t.Fatal(err, r)
	}
	v := r.Records[0].Value
	if v.ID != newsSH || !v.Echoed || v.TargetPrice.String() != "12.34" || len(v.Periods) != 3 || v.Received.Time().IsZero() {
		t.Fatal(v)
	}
	p := v.Periods
	if p[0].PE != nil || p[0].EPS.Sign() != 0 || p[0].RawInstitutionCount != nil || *p[1].RawInstitutionCount != "0" || p[1].EPS.Rat().RatString() != "-1/5" || p[2].Label != "2028Q1" || p[2].NetProfitYoY.String() != "-5.6" {
		t.Fatal(p)
	}
	r, err = getConsensus(t, 200, strings.Replace(consensusBody, `"eps":"-0.20"`, `"eps":"bad"`, 1))
	if !errors.Is(err, model.ErrProtocol) || len(r.Records) != 1 || len(r.Records[0].Value.Periods) != 2 {
		t.Fatal(err, r)
	}
}

func TestConsensusRestrictions(t *testing.T) {
	for _, tc := range []struct {
		from, to  string
		status, n int
		want      error
	}{
		{"", "", 403, 0, model.ErrUnauthorized},
		{"", "", 429, 0, model.ErrRateLimited},
		{`"tier":"pro"`, `"tier":"standard"`, 200, 0, model.ErrUnauthorized},
		{"sh600000", "sz000001", 200, 0, model.ErrProtocol},
		{`"code":"sh600000","ok":true`, `"code":"sh600000","ok":false`, 200, 0, model.ErrNotCovered},
		{`"targetPrice"`, `"reason":"rate_limited","targetPrice"`, 200, 1, model.ErrRateLimited},
		{`"source":`, `"reason":"upstream_rate_limited","source":`, 200, 1, model.ErrRateLimited},
		{`"data":[{"code"`, `"data":[{},{"code"`, 200, 0, model.ErrProtocol},
	} {
		r, err := getConsensus(t, tc.status, strings.Replace(consensusBody, tc.from, tc.to, 1))
		if !errors.Is(err, tc.want) || len(r.Records) != tc.n {
			t.Fatal(tc, err, r)
		}
	}
}

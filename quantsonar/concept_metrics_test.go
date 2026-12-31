package quantsonar_test

import (
	"errors"
	"net/url"
	"strings"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	qs "github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

const dailyFields = `,"pct_change":-1.23,"leading":"领涨股","leading_code":"600000.SH","leading_pct":5.31,"total_mv":6.7e3,"turnover_rate":0.12,"up_num":0,"down_num":13}`

func TestConceptMetrics(t *testing.T) {
	q := qs.ConceptQuery{Code: "A.DC", Day: requested.ExDate}
	raw := strings.TrimSuffix(boardA, "}") + dailyFields
	c, n := conceptClient(t, qs.Concepts, url.Values{"symbol": {q.Code}}, 200, raw)
	r, e := gc.Query(t.Context(), c, qs.ConceptMetricsEndpoint(), selection, q)
	if *n != 1 || !errors.Is(e, qs.ErrConceptBasis) || !errors.Is(e, model.ErrPartial) || len(r.Records) != 1 || len(r.Failures) != 1 {
		t.Fatal(r, e)
	}
	v := r.Records[0].Value
	if v.Code != q.Code || v.Day != q.Day || v.RawChange.String() != "-1.23" || v.RawLeaderChange.String() != "5.31" || v.RawTurnover.String() != "0.12" || v.LeaderCode != "600000.SH" || v.MarketValueTenThousands.String() != "6700" || *v.Up != 0 || *v.Down != 13 {
		t.Fatal(v)
	}
}

func TestConceptMetricsIsolation(t *testing.T) {
	raw := strings.TrimSuffix(boardB, "}") + `,"pct_change":1.5,"up_num":2.5,"down_num":null,"turnover_rate":-1}`
	c, _ := conceptClient(t, qs.Concepts, url.Values{}, 200, boardA, strings.TrimSuffix(boardA, "}")+dailyFields, raw)
	q := qs.ConceptQuery{Day: requested.ExDate}
	r, e := gc.Query(t.Context(), c, qs.ConceptMetricsEndpoint(), selection, q)
	if !errors.Is(e, gc.ErrKeyConflict) || !errors.Is(e, qs.ErrUnverifiedConcepts) || len(r.Records) != 1 {
		t.Fatal(r, e)
	}
	v := r.Records[0].Value
	if v.Code != "B.DC" || v.RawChange.String() != "1.5" || v.Up != nil || v.Down != nil || v.RawTurnover != nil {
		t.Fatal(v)
	}
}

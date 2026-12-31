package quantsonar_test

import (
	"errors"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	qs "github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

func TestHolderCount(t *testing.T) {
	body := `[{"symbol":"600000.SH","ann_date":"20250425","end_date":"20250331","holder_num":123.0},{"symbol":"600000.SH","ann_date":"20250505","end_date":"20250331","holder_num":121},{"symbol":"600000.SH","end_date":"20250331","holder_num":null},{"symbol":"600000.SH","end_date":"20250331","holder_num":-1},{"symbol":"000001.SZ","end_date":"20250331","holder_num":12},{"symbol":"600000.SH","end_date":"20250328","holder_num":17},{"symbol":"600000.SH","end_date":"20250331","ann_date":"20250330","holder_num":22}]`
	c := metricClient(t, qs.HolderCounts, "/v1/market/shareholders", "enddate", "20250331", body)
	q := qs.HolderQuery{ID: requested.ID, End: "2025-03-31"}
	r, err := gc.Query(t.Context(), c, qs.HolderCountEndpoint(), selection, q)
	if !errors.Is(err, model.ErrPartial) || len(r.Records) != 2 || len(r.Failures) != 5 || !errors.Is(err, model.ErrInvalidTime) {
		t.Fatal(err, r)
	}
	a, b := r.Records[0].Value, r.Records[1].Value
	if a.Announced != "2025-04-25" || b.Announced != "2025-05-05" || a.End != q.End || a.Count != 123 || b.Count != 121 {
		t.Fatal(a, b)
	}
}

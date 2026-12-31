package quantsonar_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/index"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	qs "github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

const dayBar = `{"symbol":"000300.SH","trade_date":"20240621","open":101.20,"high":102,"low":98,"close":99,"pre_close":101,"change":-2,"pct_chg":-1.98,"vol":0,"amount":1.25e3}`

func TestIndexDaily(t *testing.T) {
	c, sent := indexClient(t, qs.IndexDaily, "daily", 200, "["+dayBar+"]")
	bad := indexDay
	bad.ID.Code = ""
	if _, err := gc.Query(t.Context(), c, qs.IndexDailyEndpoint(), selection, bad); !errors.Is(err, model.ErrInvalidRequest) || *sent != 0 {
		t.Fatal(err, *sent)
	}
	r, err := gc.Query(t.Context(), c, qs.IndexDailyEndpoint(), selection, indexDay)
	if !errors.Is(err, index.ErrUnverifiedTurnover) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || len(r.Failures) != 1 || r.Meta.Collected == nil || *sent != 1 {
		t.Fatal(r, err)
	}
	b := r.Records[0].Value
	if b.IndexQuery != indexDay || b.Symbol != "000300.SH" || b.Zone != "Asia/Shanghai" || b.Open.String() != "101.20" ||
		b.Previous.String() != "101" || b.Change.String() != "-2" || b.ChangePercent.String() != "-1.98" ||
		b.VolumeLots.Sign() != 0 || b.AmountThousands.String() != "1250" {
		t.Fatal(b)
	}
}

func TestIndexDailyGaps(t *testing.T) {
	const closeOnly = `{"symbol":"000300.SH","trade_date":"20240621","close":99,"open":null,"vol":-1,"amount":"unknown"}`
	other := strings.Replace(dayBar, "000300.SH", "399300.SZ", 1)
	earlier := strings.Replace(dayBar, "20240621", "20240620", 1)
	c, _ := indexClient(t, qs.IndexDaily, "daily", 200, "["+other+","+closeOnly+","+earlier+"]")
	r, err := gc.Query(t.Context(), c, qs.IndexDailyEndpoint(), selection, indexDay)
	for _, want := range []error{model.ErrPartial, index.ErrMissingField, model.ErrData, model.ErrProtocol} {
		if !errors.Is(err, want) {
			t.Fatal(want, err)
		}
	}
	if len(r.Records) != 1 || errors.Is(err, index.ErrUnverifiedTurnover) {
		t.Fatal(r)
	}
	b := r.Records[0].Value
	if b.Close.String() != "99" || b.Open != nil || b.Change != nil || b.VolumeLots != nil || b.AmountThousands != nil {
		t.Fatal(b)
	}
	if _, err := json.Marshal(r); err != nil {
		t.Fatal(err)
	}
	c, _ = indexClient(t, qs.IndexDaily, "daily", 200, "["+strings.Replace(dayBar, "102", "100", 1)+"]")
	r, err = gc.Query(t.Context(), c, qs.IndexDailyEndpoint(), selection, indexDay)
	if !errors.Is(err, model.ErrData) || len(r.Records) != 1 || r.Records[0].Value.Close != nil || r.Records[0].Value.Previous == nil {
		t.Fatal(r, err)
	}
}

func TestIndexDailyFailure(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       error
	}{
		{"empty", "[]", model.ErrNotCovered},
		{"missing", `[{"symbol":"000300.SH","trade_date":"20240621"}]`, index.ErrMissingField},
		{"duplicate", "[" + dayBar + "," + strings.Replace(dayBar, "99", "null", 1) + "]", gc.ErrKeyConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, sent := indexClient(t, qs.IndexDaily, "daily", 200, tc.body)
			r, err := gc.Query(t.Context(), c, qs.IndexDailyEndpoint(), selection, indexDay)
			if !errors.Is(err, tc.want) || len(r.Records) != 0 || *sent != 1 {
				t.Fatal(r, err)
			}
		})
	}
}

package lixinger_test

import (
	"encoding/json"
	"errors"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	lx "github.com/SisyphusSQ/guanchao-go/v2/lixinger"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestFundManagerHistory(t *testing.T) {
	codes := lx.FundCodes{"001002", "000123"}
	c, n := fundClient(t, lx.FundManagers, codes, `{"code":1,"data":[
	{"stockCode":"000123","managers":[
	{"name":"同名","managerCode":"000012","appointmentDate":"2024-12-31T16:00:00Z","departureDate":"2025-01-15"},
	{"name":"同名","managerCode":"A12","appointmentDate":"2025-01-15"},
	{"name":"同名","managerCode":"000012","appointmentDate":"2025-02-20"}]},
	{"stockCode":"001002","managers":[{"name":"同名","managerCode":"A12","appointmentDate":"2025-01-15"}]}]}`)
	r, err := gc.Query(t.Context(), c, lx.FundManagerEndpoint(), sel, codes)
	if err != nil || *n != 1 || len(r.Records) != 2 || r.Meta.Collected == nil {
		t.Fatal(err, *n, r)
	}
	v := r.Records[0].Value
	if v.Code != "000123" || len(v.Managers) != 3 || v.Managers[0].Appointment != "2025-01-01" || v.Managers[0].Code != "000012" || v.Managers[1].Departure != "" || v.Managers[2].Row != 3 {
		t.Fatal(v)
	}
	if _, err = json.Marshal(r); err != nil {
		t.Fatal(err)
	}
}
func TestFundManagerGaps(t *testing.T) {
	codes := lx.FundCodes{"001002", "000123", "000124"}
	c, _ := fundClient(t, lx.FundManagers, codes, `{"code":1,"data":[{"stockCode":"001002","managers":[
	{"name":"缺标识","appointmentDate":"2025-01-01"},
	{"name":"倒置","managerCode":"123","appointmentDate":"2025-01-03","departureDate":"2025-01-01"},
	{"name":"正常","managerCode":"a","appointmentDate":"2025-01-04"},
	{"name":"冲突","managerCode":"a","appointmentDate":"2025-01-04"}]},{"stockCode":"000124","managers":[]}]}`)
	r, err := gc.Query(t.Context(), c, lx.FundManagerEndpoint(), sel, codes)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, gc.ErrKeyConflict) || !errors.Is(err, model.ErrNotCovered) || !errors.Is(err, model.ErrInvalidTime) || len(r.Records) != 2 || len(r.Records[0].Value.Managers) != 2 {
		t.Fatal(err, r)
	}
}

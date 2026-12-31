package strictjson_test

import (
	"errors"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
)

func TestDecode(t *testing.T) {
	type row struct{ Count int }
	for _, tc := range []struct {
		raw       string
		duplicate bool
	}{
		{`[{"Count":1,"Count":1}]`, true},
		{`[{"Count":1,"\u0063ount":2}]`, true},
		{`[{"Other":1}]`, false},
		{`[{"Count":1}] []`, false},
		{`[{"Count":1}] x`, false},
	} {
		var dst []row
		if err := strictjson.Decode([]byte(tc.raw), &dst); err == nil || errors.Is(err, strictjson.ErrDuplicateMember) != tc.duplicate {
			t.Fatalf("%s: %v", tc.raw, err)
		}
	}
	var dst []row
	if err := strictjson.Decode([]byte(`[{"Count":1},{"count":2}]`), &dst); err != nil || dst[1].Count != 2 {
		t.Fatal(err)
	}
}

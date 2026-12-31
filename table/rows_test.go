package table_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

func TestReadRowsKeepsFirstRowAndPhysicalWidth(t *testing.T) {
	for _, tc := range []struct {
		format table.Format
		input  []byte
		sheet  string
	}{
		{table.XLSX, pack(t, parts(xmlRows, false)), "样表"},
		{table.CSV, []byte("代码,日期,金额,备注,空值\n000001,61,1.2345E2,a\n"), ""},
	} {
		opts := table.Options{Format: tc.format, Sheet: tc.sheet, Limits: table.Limits{Rows: 2, Cells: 9}}
		got, err := table.ReadRows(bytes.NewReader(tc.input), opts)
		if err != nil || got.Header != nil || len(got.Rows) != 2 || got.Rows[0].Number != 1 || len(got.Rows[0].Cells) != 5 || len(got.Rows[1].Cells) != 4 {
			t.Fatalf("%s: %v %+v", tc.format, err, got)
		}
		amount := got.Rows[1].Cells[2]
		if n, err := amount.Decimal(); err != nil || amount.Raw != "1.2345E2" || n.String() != "123.45" {
			t.Fatalf("amount: %v %v", n, err)
		}
		opts.Limits.Cells--
		got, err = table.ReadRows(bytes.NewReader(tc.input), opts)
		var at *table.Error
		if !errors.Is(err, table.ErrLimit) || !errors.As(err, &at) || at.Row != 2 || len(got.Rows) != 1 || got.Completeness != model.Partial {
			t.Fatalf("budget bypass: %v %+v", err, got)
		}
	}
	if _, err := table.ReadRows(strings.NewReader(""), table.Options{Format: table.CSV, Columns: columns()}); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatalf("projection without headers: %v", err)
	}
}

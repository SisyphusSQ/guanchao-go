package sh1_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/sh1"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

func TestContainerAndVersion(t *testing.T) {
	xml := xmlRow(line)
	book := workbook(t, xml)
	withFormula := workbook(t, strings.Replace(xml, "<v>11</v>", "<f>1+10</f><v>11</v>", 1))
	xlsx := func(b []byte) sh1.Input { return sh1.Input{Reader: bytes.NewReader(b), Day: day, Format: table.XLSX} }
	small := xlsx(book)
	small.Limits.ExpandedBytes = 5
	for _, tc := range []struct {
		name  string
		in    sh1.Input
		cause error
	}{
		{"truncated", xlsx(book[:len(book)-20]), model.ErrParse},
		{"formula", xlsx(withFormula), model.ErrUnsupported},
		{"budget", small, table.ErrLimit},
		{"empty-workbook", xlsx(workbook(t, "")), sh1.ErrEmpty},
		{"empty", csv(""), sh1.ErrEmpty},
		{"no-body", csv(header), sh1.ErrEmpty},
		{"missing-version", csv(line), sh1.ErrLayout},
		{"unknown-version", csv(strings.Replace(header, "v1", "v2", 1) + line), sh1.ErrLayout},
		{"timestamp", csv(strings.Replace(header, "01/03", "01/32", 1) + line), model.ErrInvalidTime},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := register(t, tc.in)
			out, err := stock.QueryDaily(context.Background(), c, selection, request("600111"))
			var at *sh1.Location
			if !errors.Is(err, tc.cause) || !errors.As(err, &at) || out.Result.Completeness != model.Failed || len(out.Result.Records) != 0 {
				t.Fatalf("failure: %v %v %v", out.Result.Completeness, err, at)
			}
			if tc.name == "formula" {
				var pos *table.Error
				if !errors.As(err, &pos) || pos.Sheet != "Day" || pos.Row != 1 || pos.Column != 5 {
					t.Fatalf("location: %v", pos)
				}
			}
		})
	}
}

func cell(i int, value string) string {
	parts := strings.Split(strings.TrimSpace(line), ",")
	parts[i] = value
	return strings.Join(parts, ",") + "\n"
}

func TestRecordFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		bad    string
		column int
		cause  error
	}{
		{"identity", cell(0, "60011?"), 1, model.ErrInvalidInstrumentID},
		{"minute", cell(1, "20010102093000"), 2, model.ErrInvalidTime},
		{"day", cell(14, "20010103"), 15, model.ErrInvalidTime},
		{"short", strings.TrimSuffix(line, ",20010102\r\n") + "\n", 15, table.ErrWidth},
		{"long", strings.TrimSpace(line) + ",more\n", 16, table.ErrWidth},
		{"high", cell(4, "9.99"), 5, model.ErrInvalidValue},
		{"low", cell(5, "11"), 6, model.ErrInvalidValue},
		{"volume", cell(7, "1.1"), 8, model.ErrInexact},
		{"negative", cell(8, "-10"), 9, model.ErrInvalidValue},
		{"blank", cell(8, ""), 9, model.ErrInvalidDecimal},
		{"bad", cell(3, "private-value"), 4, model.ErrInvalidDecimal},
		{"post-volume", cell(10, "140"), 11, sh1.ErrPostMarket},
		{"post-amount", cell(11, "250.000"), 12, sh1.ErrPostMarket},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			q := request("600111")
			c, f := register(t, csv(header+tc.bad+line))
			out, err := stock.QueryDaily(ctx, c, selection, q)
			var at *sh1.Location
			if !errors.Is(err, model.ErrPartial) || !errors.Is(err, tc.cause) || !errors.As(err, &at) || at.Row != 2 || at.Column != tc.column || out.Result.Completeness != model.Partial || len(out.Result.Records) != 1 {
				t.Fatalf("failed to separate records: %v %v %v", out.Result.Completeness, err, at)
			}
			if strings.Contains(fmt.Sprintf("%v %#v", err, at), "private-value") {
				t.Fatal("leaked input")
			}
			if tc.cause == sh1.ErrPostMarket {
				rows, e := f.Rows(ctx, selection.Use, q.ID)
				if !errors.Is(err, model.ErrUnsupported) || e != nil || len(rows) != 2 || rows[0].PostVolume.Sign() == 0 && rows[0].PostAmount.Sign() == 0 {
					t.Fatal("lost post-market evidence")
				}
			}
		})
	}
}

func TestDuplicatesAndConflicts(t *testing.T) {
	ctx := context.Background()
	q := request("600111")
	c, f := register(t, csv(header+line+line+cell(6, "10.5")+cell(0, "688001")))
	got, err := stock.QueryDaily(ctx, c, selection, q)
	if !errors.Is(err, stock.ErrConflict) || len(got.Conflicts) != 1 || len(got.Conflicts[0].Records) != 2 || len(got.Duplicates) != 1 || len(got.Result.Records) != 0 {
		t.Fatal(err)
	}
	rows, err := f.Rows(ctx, selection.Use, q.ID)
	if err != nil || len(rows) != 3 || rows[0].Number != 2 || rows[1].Number != 3 || rows[2].Number != 4 {
		t.Fatal(rows, err)
	}
}

func TestBrokenStreamOnlyDeliversConfirmedPrefix(t *testing.T) {
	in := csv(header + line + "600111,2001")
	in.Reader = io.MultiReader(in.Reader, iotest.ErrReader(io.ErrUnexpectedEOF))
	c, _ := register(t, in)
	got, err := stock.QueryDaily(context.Background(), c, selection, request("600111"))
	var at *sh1.Location
	if !errors.Is(err, model.ErrTransport) || !errors.Is(err, io.ErrUnexpectedEOF) ||
		!errors.As(err, &at) || at.Row != 3 || got.Result.Completeness != model.Partial ||
		len(got.Result.Records) != 1 {
		t.Fatalf("truncation: %v %v %v", got.Result.Completeness, err, at)
	}
}

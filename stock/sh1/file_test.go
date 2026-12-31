package sh1_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/sh1"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// 日期、代码、量价均为手工合成，不能当作市场事实。
const day model.Date = "2001-01-02"
const header = "HEAD:v1,2001/01/03 01:02:03\r\n"
const line = "600111,20010102,10,10.01,11,9.99,10.020000000000001,12345,123456.780,0,0,0,10,241,20010102\r\n"

var selection = guanchao.Selection{Source: sh1.Source, Method: model.MethodFile, Use: admission.PersonalResearch}

func request(code string) stock.DailyRequest {
	return stock.DailyRequest{ID: model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: code},
		Dates: model.DateRange{Start: day, End: day}, Expected: []model.Date{day}}
}

func register(t *testing.T, in sh1.Input, opts ...guanchao.Option) (*guanchao.Client, *sh1.File) {
	t.Helper()
	c := guanchao.NewClient(opts...)
	f, err := sh1.Register(c, in)
	if err != nil {
		t.Fatal(err)
	}
	return c, f
}

func csv(body string) sh1.Input {
	return sh1.Input{Reader: strings.NewReader(body), Day: day, Format: table.CSV}
}

func pack(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, text := range files {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, text); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func workbook(t *testing.T, rows string) []byte {
	t.Helper()
	return pack(t, map[string]string{
		"xl/workbook.xml":            `<workbook><sheets><sheet name="Day" id="r1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="r1" Type="r/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="r2" Type="r/sharedStrings" Target="sharedStrings.xml"/></Relationships>`,
		"xl/sharedStrings.xml":       `<sst><si><t>600111</t></si></sst>`,
		"xl/worksheets/sheet1.xml":   `<worksheet><sheetData>` + rows + `</sheetData></worksheet>`,
	})
}

func xmlRow(line string) string {
	var b strings.Builder
	b.WriteString(`<row r="1"><c t="s"><v>0</v></c>`)
	for _, v := range strings.Split(strings.TrimSpace(line), ",")[1:] {
		fmt.Fprintf(&b, `<c><v>%s</v></c>`, v)
	}
	b.WriteString("</row>")
	return b.String()
}

func TestHeaderlessDayAndVersionedCSV(t *testing.T) {
	ctx := context.Background()
	q := request("600111")
	book := workbook(t, xmlRow(line))
	member := "SH1/20010102/Day.csv"
	wrapped := pack(t, map[string]string{member: header + line})
	for _, in := range []sh1.Input{
		{Reader: bytes.NewReader(book), Format: table.XLSX, Day: day},
		{Reader: bytes.NewReader(wrapped), Format: table.CSV, Member: member, Day: day},
	} {
		t.Run(string(in.Format), func(t *testing.T) {
			c, f := register(t, in)
			out, err := stock.QueryDaily(ctx, c, selection, q)
			if err != nil || len(out.Result.Records) != 1 || out.Result.Completeness != model.Complete {
				t.Fatalf("query: %v %v", out.Result.Completeness, err)
			}
			b := out.Result.Records[0].Value
			meta := out.Result.Meta
			if meta.Method != model.MethodFile || meta.Source != sh1.Source || meta.Origin != model.OriginRaw || *meta.Coverage.Dates != q.Dates || b.ID != q.ID || b.Date != day || b.Basis != stock.Unadjusted || b.Status != stock.Provisional || b.Version != sh1.Version(in.Format, day) || b.Version != f.Version() {
				t.Fatal("lost day, identity, units or provenance")
			}
			for i, v := range []model.Conversion{b.Open, b.High, b.Low, b.Close, b.Volume, b.Amount} {
				want := strings.Split(line, ",")[i+3]
				if v.Source.Number.String() != want || v.Normalized.Number.String() != want {
					t.Fatalf("field %d: %v", i, v)
				}
				if i == 4 {
					if v.Source.Unit != model.UnitShare {
						t.Fatal("quantity must be shares")
					}
				} else if v.Source.Unit != model.UnitCurrency || v.Source.Currency != "CNY" {
					t.Fatal("money must be yuan")
				}
			}
			rows, err := f.Rows(ctx, selection.Use, q.ID)
			if err != nil || len(rows) != 1 || strings.Join(rows[0].Raw[:], ",") != strings.TrimSpace(line) {
				t.Fatalf("raw row: %v %v", rows, err)
			}
			if in.Format == table.XLSX && (rows[0].Number != 1 || rows[0].CleanedAt != "") || in.Format == table.CSV && (rows[0].Number != 2 || rows[0].CleanedAt != "2001/01/03 01:02:03") {
				t.Fatal("file and physical row identity")
			}
			*b.Close.Source.Number = model.Decimal{}
			rows[0].Raw[6] = "other"
			rows, err = f.Rows(ctx, selection.Use, q.ID)
			again, e := stock.QueryDaily(ctx, c, selection, q)
			if err != nil || e != nil || rows[0].Raw[6] != "10.020000000000001" || again.Result.Records[0].Value.Close.Source.Number.String() != rows[0].Raw[6] {
				t.Fatal("query changed snapshot")
			}
		})
	}
}

func TestAdmissionAndNoImplicitCoverage(t *testing.T) {
	ctx := context.Background()
	q := request("600111")
	path := admission.Path{Source: sh1.Source, Market: q.ID.Market, Venue: q.ID.Venue, Asset: q.ID.Asset, Granularity: "day", Capability: "stock.daily", Mode: admission.File}
	catalog, err := admission.Builtin().Disable(path, "offline-test", "test")
	if err != nil {
		t.Fatal(err)
	}
	buf := strings.NewReader(header + line)
	in := sh1.Input{Reader: buf, Format: table.CSV, Day: day}
	c, f := register(t, in, guanchao.WithCatalog(catalog))
	if _, err := stock.QueryDaily(ctx, c, selection, q); !errors.Is(err, admission.ErrSuspended) {
		t.Fatal(err)
	}
	if _, err := f.Rows(ctx, selection.Use, q.ID); !errors.Is(err, admission.ErrSuspended) {
		t.Fatal(err)
	}
	c, f = register(t, in)
	denied := selection
	denied.Use = ""
	if _, err := stock.QueryDaily(ctx, c, denied, q); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	if _, err := f.Rows(ctx, denied.Use, q.ID); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	wrong := q
	wrong.ID.Venue = model.VenueXSHE
	if _, err := stock.QueryDaily(ctx, c, selection, wrong); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
	wrong = q
	wrong.Dates.Start = "2001-01-01"
	if _, err := stock.QueryDaily(ctx, c, selection, wrong); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal(err)
	}
	for _, code := range []string{"688001", "920001", "000001"} {
		if _, err := stock.QueryDaily(ctx, c, selection, request(code)); !errors.Is(err, model.ErrNotCovered) {
			t.Fatal(code, err)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := f.Rows(canceled, selection.Use, q.ID); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if buf.Len() != len(header+line) {
		t.Fatal("read before access and scope checks")
	}
	out, err := stock.QueryDaily(ctx, c, selection, request("603000"))
	if !errors.Is(err, model.ErrNotCovered) || out.Result.Completeness != model.NotCovered || len(out.Result.Records) != 0 {
		t.Fatalf("missing code: %v %v", out.Result.Completeness, err)
	}
}

func TestConcurrentSinglePass(t *testing.T) {
	codes := []string{"600111", "601111", "603111", "605111"}
	var input strings.Builder
	input.WriteString(header)
	for _, code := range codes {
		input.WriteString(strings.Replace(line, "600111", code, 1))
	}
	c, f := register(t, csv(input.String()))
	var wg sync.WaitGroup
	for i := range 24 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			q := request(codes[i%len(codes)])
			ctx := context.Background()
			rows, err := f.Rows(ctx, selection.Use, q.ID)
			if err != nil || len(rows) != 1 || rows[0].Raw[0] != q.ID.Code {
				t.Errorf("row: %v", err)
				return
			}
			rows[0].Raw[0] = "changed"
			out, err := stock.QueryDaily(ctx, c, selection, q)
			if err != nil || len(out.Result.Records) != 1 || out.Result.Records[0].Value.ID != q.ID || out.Result.Records[0].Value.Volume.Source.Number.String() != "12345" {
				t.Errorf("identity or volume: %v", err)
				return
			}
			*out.Result.Records[0].Value.Volume.Source.Number = model.Decimal{}
		}()
	}
	wg.Wait()
}

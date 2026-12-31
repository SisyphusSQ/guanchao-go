package table_test

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	"golang.org/x/text/encoding/simplifiedchinese"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

func columns() []table.Column {
	return []table.Column{
		{Name: "日期", Kind: table.Date},
		{Name: "代码", Kind: table.Text},
		{Name: "空值", Kind: table.Number},
		{Name: "金额", Kind: table.Number},
		{Name: "备注", Kind: table.Text},
	}
}

func TestFormats(t *testing.T) {
	for _, tc := range []struct {
		name   string
		format table.Format
		body   []byte
		sheet  string
	}{
		{"csv", table.CSV, []byte("\xef\xbb\xbf" + sampleCSV), ""},
		{"xls", table.XLS, compound(biffBook(false, nil), false), "样表"},
		{"mini", table.XLS, compound(biffBook(false, nil), true), "样表"},
		{"xlsx", table.XLSX, pack(t, parts(xmlRows, false)), "样表"},
	} {
		for _, member := range []string{"", "set/table." + string(tc.format)} {
			t.Run(tc.name+"/"+member, func(t *testing.T) {
				b := tc.body
				if member != "" {
					b = pack(t, map[string][]byte{member: b, "ignore": bytes.Repeat([]byte("x"), 1<<16)})
				}
				opts := table.Options{Format: tc.format, Sheet: tc.sheet, Member: member, Columns: columns(), Limits: table.Limits{ExpandedBytes: 1 << 15}}
				result, err := table.Read(iotest.OneByteReader(bytes.NewReader(b)), opts)
				if err != nil || result.Completeness != model.Complete || len(result.Rows) != 1 {
					t.Fatalf("read: %v %+v", err, result)
				}
				if !slices.Equal(result.Header, []string{"日期", "代码", "空值", "金额", "备注"}) || result.Rows[0].Number != 2 {
					t.Fatalf("header or row: %+v", result)
				}
				for i, want := range []string{"1900-03-01", "000001", "", "123.45", "甲,\"乙\"\n第二行"} {
					cell := result.Rows[0].Cells[i]
					if cell.Text != want || cell.Blank != (want == "") || cell.Column != []int{2, 1, 5, 3, 4}[i] {
						t.Errorf("cell %d: %+v", i, cell)
					}
				}
				if tc.format == table.XLSX && result.Rows[0].Cells[3].Raw != "1.2345E2" {
					t.Fatal("lost original amount")
				}
			})
		}
	}
}

func TestEncoding(t *testing.T) {
	for _, enc := range []table.Encoding{table.GBK, table.GB18030} {
		codec := simplifiedchinese.GBK
		if enc == table.GB18030 {
			codec = simplifiedchinese.GB18030
		}
		b, err := codec.NewEncoder().Bytes([]byte(sampleCSV))
		if err != nil {
			t.Fatal(err)
		}
		opts := table.Options{Format: table.CSV, Encoding: enc, Columns: columns()}
		r, err := table.Read(bytes.NewReader(b), opts)
		if err != nil || r.Rows[0].Cells[1].Text != "000001" {
			t.Fatalf("%s: %v", enc, err)
		}
	}
	r, err := table.Read(strings.NewReader("a\n\x84\x31\xa4\x37\x80\n"), table.Options{Format: table.CSV, Encoding: table.GB18030})
	if err != nil || r.Rows[0].Cells[0].Text != "\ufffd€" {
		t.Fatalf("legal replacement and euro: %v", err)
	}
	for _, bad := range []string{"\xff", "\xd6", "\x81\x20", "\x81:\x810"} {
		checkError(t, strings.NewReader("a\nok\n"+bad), table.Options{Format: table.CSV, Encoding: table.GB18030}, table.ErrEncoding, 1, 3, 1)
	}
	checkError(t, strings.NewReader("a\n\xff"), table.Options{Format: table.CSV}, table.ErrEncoding, 0, 2, 1)
	checkError(t, strings.NewReader("a\n\xd6"), table.Options{Format: table.CSV, Encoding: table.GBK}, table.ErrEncoding, 0, 2, 1)
	checkError(t, strings.NewReader(""), table.Options{Format: table.CSV, Encoding: "guess"}, table.ErrEncoding, 0, 0, 0)
}

func checkError(t *testing.T, r io.Reader, o table.Options, want error, count, row, col int) error {
	t.Helper()
	out, err := table.Read(r, o)
	var loc *table.Error
	if !errors.Is(err, want) || !errors.As(err, &loc) || loc.Row != row || loc.Column != col || loc.Sheet != o.Sheet || loc.Member != o.Member {
		t.Fatalf("want %v at %d/%d, got %v (%+v)", want, row, col, err, loc)
	}
	state := model.Failed
	if count > 0 {
		state = model.Partial
	}
	if len(out.Rows) != count || out.Completeness != state || errors.Is(err, model.ErrPartial) != (count > 0) {
		t.Fatalf("invalid partial result: %v %+v", err, out)
	}
	return err
}

func TestCSVErrors(t *testing.T) {
	opts := table.Options{Format: table.CSV, Columns: columns()}
	err := checkError(t, strings.NewReader("代码,金额\n"), opts, table.ErrHeader, 0, 1, 0)
	var pos *table.Error
	if !errors.As(err, &pos) || pos.Name != "日期" {
		t.Fatalf("missing header: %v", err)
	}
	checkError(t, strings.NewReader("代码,代码\n"), opts, table.ErrHeader, 0, 1, 2)
	err = checkError(t, strings.NewReader(sampleCSV+"x,y\n"), opts, table.ErrWidth, 1, 4, 3)
	var parse *csv.ParseError
	if !errors.As(err, &parse) || !errors.Is(err, csv.ErrFieldCount) || !errors.Is(err, model.ErrParse) {
		t.Fatal("lost csv cause")
	}
	checkError(t, strings.NewReader(sampleCSV+"x,\"cut"), opts, csv.ErrQuote, 1, 4, 2)
	checkError(t, strings.NewReader(sampleCSV+"x,1900-02-29,1,,\n"), opts, model.ErrInvalidTime, 1, 4, 2)
	checkError(t, strings.NewReader(sampleCSV+"x,1900-03-01,1e-99,,\n"), opts, model.ErrDecimalOverflow, 1, 4, 3)
	failure := errors.New("private reader detail")
	err = checkError(t, io.MultiReader(strings.NewReader(sampleCSV+"half"), iotest.ErrReader(failure)), opts, failure, 1, 4, 0)
	if !errors.Is(err, model.ErrTransport) || strings.Contains(fmt.Sprintf("%v %#v", err, err), "private") {
		t.Fatal("unsafe reader error")
	}
}

func TestBudgets(t *testing.T) {
	body := "a,b\n1,2\n3,4\n"
	for _, l := range []table.Limits{{Rows: 1}, {Cells: 2}, {InputBytes: 9}} {
		checkError(t, strings.NewReader(body), table.Options{Format: table.CSV, Limits: l}, table.ErrLimit, 1, 3, 0)
	}
	checkError(t, strings.NewReader(body+",,,,\n"), table.Options{Format: table.CSV, Limits: table.Limits{Columns: 2}}, table.ErrLimit, 2, 4, 3)
	o := table.Options{Format: table.CSV, Member: "data", Limits: table.Limits{ExpandedBytes: int64(len(body))}}
	b := pack(t, map[string][]byte{"data": []byte(body)})
	if _, err := table.Read(bytes.NewReader(b), o); err != nil {
		t.Fatal(err)
	}
	o.Limits.ExpandedBytes--
	checkError(t, bytes.NewReader(b), o, table.ErrLimit, 0, 0, 0)
	o.Limits.ExpandedBytes = 0
	checkError(t, bytes.NewReader(b[:len(b)-15]), o, zip.ErrFormat, 0, 0, 0)
	i := bytes.Index(b, []byte("PK\x01\x02"))
	b[i+16] ^= 1 // 中央目录中的 CRC。
	checkError(t, bytes.NewReader(b), o, zip.ErrChecksum, 0, 0, 0)
	o.Member = "absent"
	checkError(t, bytes.NewReader(b), o, table.ErrMember, 0, 0, 0)
	o.Member = "../data"
	checkError(t, bytes.NewReader(b), o, model.ErrInvalidRequest, 0, 0, 0)
	x := pack(t, parts(xmlRows, false))
	nested := pack(t, map[string][]byte{"data": x})
	o = table.Options{Format: table.XLSX, Sheet: "样表", Member: "data", Limits: table.Limits{ExpandedBytes: int64(len(x) + 1)}}
	checkError(t, bytes.NewReader(nested), o, table.ErrLimit, 0, 0, 0)
}

func TestXLSX(t *testing.T) {
	opts := table.Options{Format: table.XLSX, Sheet: "样表", Columns: columns()}
	read := func(rows string) io.Reader { return bytes.NewReader(pack(t, parts(rows, false))) }
	checkError(t, read(xmlRows), table.Options{Format: table.XLSX}, table.ErrSheet, 0, 0, 0)
	checkError(t, read(xmlRows+`<row r="4"><c r="C4"><f>1+2</f><v>3</v></c></row>`), opts, model.ErrUnsupported, 1, 4, 3)
	checkError(t, read(xmlRows+`<row r="4"><c r="A4"><v>1</v></c></row>`), opts, table.ErrCell, 1, 4, 1)
	checkError(t, read(xmlRows+`<row r="5"><c r="B5"><v>60</v></c></row>`), opts, model.ErrInvalidTime, 1, 5, 2)
	checkError(t, read(xmlRows+`<row r="5"><c r="B5"><v>61.001</v></c></row>`), opts, model.ErrInexact, 1, 5, 2)
	checkError(t, read(xmlRows+`<row r="6"><c r="D6"/><c r="C6"/></row>`), opts, table.ErrFormat, 1, 6, 3)
	checkError(t, read(xmlRows+`<row r="2"><c/></row>`), opts, table.ErrFormat, 1, 2, 0)
	err := checkError(t, read(xmlRows+`<row r="3"><c r="C3"><v>1`), opts, model.ErrParse, 1, 3, 3)
	var syntax *xml.SyntaxError
	if !errors.As(err, &syntax) {
		t.Fatalf("lost XML error: %v", err)
	}
	implicit := xmlRow1 + `<row><c t="inlineStr"><is><t>000010</t></is></c><c r="C7"><v>9007199254740993.12</v></c></row><row><c/><c t="d"><v>2000-02-29</v></c><c><v>0</v></c></row>`
	r, err := table.Read(read(implicit), opts)
	if err != nil || len(r.Rows) != 2 || r.Rows[0].Number != 7 || r.Rows[0].Cells[3].Text != "9007199254740993.12" || r.Rows[1].Number != 8 || r.Rows[1].Cells[0].Text != "2000-02-29" || r.Rows[1].Cells[3].Blank {
		t.Fatalf("sparse: %v %+v", err, r)
	}
	files := parts(xmlRows, false)
	part := "xl/worksheets/sheet2.xml"
	files[part] = bytes.Replace(files[part], []byte("</worksheet>"), []byte(`<mergeCells><mergeCell ref="A1:B1"/></mergeCells></worksheet>`), 1)
	checkError(t, bytes.NewReader(pack(t, files)), opts, model.ErrUnsupported, 0, 0, 0)
	files = parts(xmlRows, false)
	part = "xl/_rels/workbook.xml.rels"
	files[part] = bytes.Replace(files[part], []byte(`Target="/xl/worksheets/sheet2.xml"`), []byte(`TargetMode="External" Target="https://invalid.invalid/x"`), 1)
	checkError(t, bytes.NewReader(pack(t, files)), opts, model.ErrUnsupported, 0, 0, 0)
}

func TestXLS(t *testing.T) {
	o := table.Options{Format: table.XLS, Sheet: "样表", Columns: columns()}
	bad := compound(biffBook(false, nil), false)
	checkError(t, bytes.NewReader(bad[:len(bad)-1]), o, io.ErrUnexpectedEOF, 0, 0, 0)
	le.PutUint32(bad[1024+128+120:], 65536)
	checkError(t, bytes.NewReader(bad), o, table.ErrFormat, 0, 0, 0)
	legacy := biffBook(false, nil)
	le.PutUint16(legacy[4:], 0x0500)
	checkError(t, bytes.NewReader(compound(legacy, false)), o, model.ErrUnsupported, 0, 0, 0)
	book := biffBook(false, label(2, 0, "000008"))
	checkError(t, bytes.NewReader(compound(book[:len(book)-2], true)), o, io.ErrUnexpectedEOF, 1, 3, 1)
	bad = compound(biffBook(false, rec(6, words(2, 2, 0))), false)
	checkError(t, bytes.NewReader(bad), o, model.ErrUnsupported, 1, 3, 3)
	bad = compound(biffBook(false, append(label(2, 0, "000008"), rec(0xe5, words(1, 0, 1, 0, 1))...)), false)
	checkError(t, bytes.NewReader(bad), o, model.ErrUnsupported, 0, 0, 0)
	tail := append(label(2, 0, "000008"), rec(0xbd, words(2, 1, 0, 62<<2|2, 0, 0, 0, 0x3ff0, 2))...)
	r, err := table.Read(bytes.NewReader(compound(biffBook(false, tail), true)), o)
	if err != nil || len(r.Rows) != 2 || r.Rows[1].Cells[0].Text != "1900-03-02" || r.Rows[1].Cells[3].Text != "1" {
		t.Fatalf("MulRK: %v %+v", err, r)
	}
}

func TestEpoch1904(t *testing.T) {
	for format, b := range map[table.Format][]byte{
		table.XLS:  compound(biffBook(true, nil), true),
		table.XLSX: pack(t, parts(strings.Replace(xmlRows, "61.0", "0", 1), true)),
	} {
		out, err := table.Read(bytes.NewReader(b), table.Options{Format: format, Sheet: "样表", Columns: columns()})
		if err != nil || out.Rows[0].Cells[0].Text != "1904-01-01" {
			t.Fatalf("%v %v", format, err)
		}
	}
}

func ExampleRead() {
	r, err := table.Read(strings.NewReader("代码,金额\n000001,0\n"), table.Options{
		Format:  table.CSV,
		Columns: []table.Column{{Name: "代码", Kind: table.Text}, {Name: "金额", Kind: table.Number}},
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(r.Rows[0].Cells[0].Text, r.Rows[0].Cells[1].Text, r.Completeness)
	// Output: 000001 0 complete
}

type stalledReader struct{}

func (stalledReader) Read([]byte) (int, error) { return 0, nil }

func TestContainerBounds(t *testing.T) {
	o := table.Options{Format: table.XLS, Sheet: "样表", Columns: columns()}
	// 大于一个读取块的 v4 常规流，跨界处的值也应被解析。
	tail := bytes.Repeat(rec(0x0208, make([]byte, 16)), 3500)
	tail = append(tail, label(2, 0, "000009")...)
	book := compound(biffBook(false, tail), false)
	out, err := table.Read(bytes.NewReader(book), o)
	if err != nil || len(out.Rows) != 2 || out.Rows[1].Cells[1].Text != "000009" {
		t.Fatalf("multi-block: %v %+v", err, out)
	}
	b := compound(biffBook(false, nil), false)
	le.PutUint32(b[512+2*4:], 2)
	checkError(t, bytes.NewReader(b), o, table.ErrFormat, 0, 0, 0)
	o = table.Options{Format: table.XLSX, Sheet: "样表"}
	o.Limits.ValueBytes = 6
	repeated := parts(xmlRow1+`<row><c t="s"><v>0</v></c><c t="s"><v>0</v></c></row>`, false)
	checkError(t, bytes.NewReader(pack(t, repeated)), o, table.ErrLimit, 0, 2, 2)
	o.Limits.ValueBytes = 0
	files := parts(xmlRows, false)
	part := "xl/worksheets/sheet2.xml"
	files[part] = bytes.Replace(files[part], []byte("<sheetData>"), []byte(strings.Repeat("<extra>", 129)+strings.Repeat("</extra>", 129)+"<sheetData>"), 1)
	checkError(t, bytes.NewReader(pack(t, files)), o, table.ErrLimit, 0, 0, 0)
	files = parts(strings.Replace(xmlRows, "61.0", "<broken>61</broken>", 1), false)
	checkError(t, bytes.NewReader(pack(t, files)), o, table.ErrFormat, 0, 2, 2)
	checkError(t, stalledReader{}, table.Options{Format: table.CSV}, io.ErrNoProgress, 0, 1, 0)
}

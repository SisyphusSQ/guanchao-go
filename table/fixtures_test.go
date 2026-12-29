package table_test

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"testing"
	"unicode/utf16"
)

// 所有样本都在内存自建。表中的金额和编号只用于检验表示方式。
const sampleCSV = "代码,日期,金额,备注,空值\r\n000001,1900-03-01,123.45,\"甲,\"\"乙\"\"\n第二行\",\r\n"

const (
	xmlRow1 = `<row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c><c r="C1" t="s"><v>2</v></c><c r="D1" t="s"><v>3</v></c><c r="E1" t="s"><v>4</v></c></row>`
	xmlRow2 = `<row r="2"><c r="A2" t="inlineStr"><is><t>000001</t></is></c><c r="B2"><v>61.0</v></c><c r="C2"><v>1.2345E2</v></c><c r="D2" t="inlineStr"><is><r><t>甲,</t></r><r><t>"乙"&#10;第二行</t></r></is></c></row>`
	xmlRows = xmlRow1 + xmlRow2
	relsNS  = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	xmlNS   = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
)

func pack(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, data := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func parts(rows string, year1904 bool) map[string][]byte {
	return map[string][]byte{
		"[Content_Types].xml":        []byte(`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/><Override PartName="/xl/worksheets/sheet2.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/><Override PartName="/xl/sharedStrings.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sharedStrings+xml"/></Types>`),
		"_rels/.rels":                []byte(`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="` + relsNS + `/officeDocument" Target="xl/workbook.xml"/></Relationships>`),
		"xl/workbook.xml":            []byte(fmt.Sprintf(`<workbook xmlns="%s" xmlns:r="%s"><workbookPr date1904="%t"/><sheets><sheet name="另一页" sheetId="1" r:id="rId1"/><sheet name="样表" sheetId="2" r:id="rId2"/></sheets></workbook>`, xmlNS, relsNS, year1904)),
		"xl/_rels/workbook.xml.rels": []byte(`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="` + relsNS + `/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="` + relsNS + `/worksheet" Target="/xl/worksheets/sheet2.xml"/><Relationship Id="rId3" Type="` + relsNS + `/sharedStrings" Target="sharedStrings.xml"/></Relationships>`),
		"xl/sharedStrings.xml":       []byte(`<sst xmlns="` + xmlNS + `" count="5" uniqueCount="5"><si><t>代码</t></si><si><t>日期</t></si><si><t>金额</t></si><si><t>备注</t></si><si><t>空值</t></si></sst>`),
		"xl/worksheets/sheet1.xml":   []byte(`<worksheet xmlns="` + xmlNS + `"><sheetData/></worksheet>`),
		"xl/worksheets/sheet2.xml":   []byte(`<worksheet xmlns="` + xmlNS + `"><sheetData>` + rows + `</sheetData></worksheet>`),
	}
}

var le = binary.LittleEndian

func words(v ...uint16) []byte {
	var b []byte
	for _, n := range v {
		b = le.AppendUint16(b, n)
	}
	return b
}

func rec(id uint16, b []byte) []byte {
	return append(words(id, uint16(len(b))), b...)
}

func bof(kind uint16) []byte {
	return rec(0x0809, words(0x0600, kind, 0x0dbb, 0x07cc, 0x41, 0, 6, 0))
}

func text(s string) []byte {
	units := utf16.Encode([]rune(s))
	return bytes.Join([][]byte{words(uint16(len(units))), {1}, words(units...)}, nil)
}

func label(row, col uint16, s string) []byte {
	return rec(0x0204, append(words(row, col, 0), text(s)...))
}

// 代码跨 SST 和 CONTINUE，在续段切换为低字节压缩。金额用压缩 RK，日期用 NUMBER。
func biffBook(year1904 bool, tail []byte) []byte {
	var b bytes.Buffer
	b.Write(bof(5))
	date, serial := uint16(0), float64(61)
	if year1904 {
		date, serial = 1, 0
	}
	b.Write(rec(0x0022, words(date)))
	offset := b.Len() + 4
	b.Write(rec(0x0085, append([]byte{0, 0, 0, 0, 0, 0, 2, 1}, words('样', '表')...)))
	sst := words(6, 0, 6, 0)
	for _, name := range []string{"代码", "日期", "金额", "备注", "空值"} {
		sst = append(sst, text(name)...)
	}
	b.Write(rec(0x00fc, append(sst, text("000001")[:7]...)))
	b.Write(rec(0x003c, []byte{0, '0', '0', '0', '1'}))
	b.Write(rec(0x000a, nil))
	le.PutUint32(b.Bytes()[offset:], uint32(b.Len()))
	b.Write(bof(0x10))
	b.Write(rec(0x0081, words(0)))
	for i := range uint16(5) {
		b.Write(rec(0x00fd, words(0, i, 0, i, 0)))
	}
	b.Write(rec(0x00fd, words(1, 0, 0, 5, 0)))
	b.Write(rec(0x0203, le.AppendUint64(words(1, 1, 0), math.Float64bits(serial))))
	b.Write(rec(0x027e, le.AppendUint32(words(1, 2, 0), 12345<<2|3)))
	b.Write(label(1, 3, "甲,\"乙\"\n第二行"))
	b.Write(rec(0x0201, words(1, 4, 0)))
	b.Write(tail)
	b.Write(rec(0x000a, nil))
	return b.Bytes()
}

// compound 生成一个目录和一个可读 Workbook 流，覆盖迷你流与常规扇区两种布局。
func compound(data []byte, small bool) []byte {
	const (
		free = 0xffffffff
		end  = 0xfffffffe
		fat  = 0xfffffffd
	)
	sectorSize, sectors := 512, 10
	if small {
		sectors = 4
	} else if len(data) > 4096 {
		sectorSize = 4096
		sectors = 2 + (len(data)+sectorSize-1)/sectorSize
	}
	b := make([]byte, sectorSize*(sectors+1))
	copy(b, []byte{0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1})
	for offset, value := range map[int]uint16{24: 0x3e, 26: 3, 28: 0xfffe, 30: 9, 32: 6} {
		le.PutUint16(b[offset:], value)
	}
	for offset, value := range map[int]uint32{44: 1, 48: 1, 56: 4096, 60: end, 68: end} {
		le.PutUint32(b[offset:], value)
	}
	if sectorSize == 4096 {
		le.PutUint16(b[26:], 4)
		le.PutUint16(b[30:], 12)
		le.PutUint32(b[40:], 1)
	}
	for offset := 80; offset < 512; offset += 4 {
		le.PutUint32(b[offset:], free)
	}
	tab := b[sectorSize : sectorSize*2]
	for offset := 8; offset < len(tab); offset += 4 {
		le.PutUint32(tab[offset:], free)
	}
	le.PutUint32(tab, fat)
	le.PutUint32(tab[4:], end)
	dir := b[sectorSize*2 : sectorSize*3]
	entry := func(slot int, name string, kind byte, child, start, length uint32) {
		row := dir[128*slot:]
		raw := utf16.Encode([]rune(name))
		copy(row, words(raw...))
		le.PutUint16(row[64:], uint16(2*len(raw)+2))
		row[66], row[67] = kind, 1
		for offset, value := range map[int]uint32{68: free, 72: free, 76: child, 116: start, 120: length} {
			le.PutUint32(row[offset:], value)
		}
	}
	if small {
		le.PutUint32(b[60:], 2)
		le.PutUint32(b[64:], 1)
		le.PutUint32(tab[8:], end)
		le.PutUint32(tab[12:], end)
		mini := b[1536:2048]
		count := (len(data) + 63) / 64
		for i := range len(mini) / 4 {
			next := uint32(free)
			if i < count-1 {
				next = uint32(i + 1)
			}
			if i == count-1 {
				next = end
			}
			le.PutUint32(mini[4*i:], next)
		}
		entry(0, "Root Entry", 5, 1, 3, uint32(count*64))
		entry(1, "Workbook", 2, free, 0, uint32(len(data)))
		copy(b[2048:], data)
	} else {
		for i := 2; i < sectors-1; i++ {
			le.PutUint32(tab[i*4:], uint32(i+1))
		}
		le.PutUint32(tab[(sectors-1)*4:], end)
		entry(0, "Root Entry", 5, 1, end, 0)
		entry(1, "Workbook", 2, free, 2, uint32(max(4096, len(data))))
		copy(b[sectorSize*3:], data)
	}
	return b
}

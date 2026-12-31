package table

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"io/fs"
	"strconv"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

type sheet struct {
	name, id string
	offset   int
}

func (p *parser) choose(sheets []sheet) (sheet, error) {
	seen := make(map[string]bool)
	var match sheet
	for _, s := range sheets {
		if s.name == "" || seen[s.name] {
			return sheet{}, ErrSheet
		}
		seen[s.name] = true
		if s.name == p.opts.Sheet || p.opts.Sheet == "" && len(sheets) == 1 {
			match = s
		}
	}
	if match.name == "" {
		return sheet{}, ErrSheet
	}
	p.out.Sheet, p.pos.Sheet = match.name, match.name
	return match, nil
}

func (p *parser) xlsx(b []byte) error {
	z, err := openArchive(b)
	if err != nil {
		return err
	}
	var sheets []sheet
	err = p.xmlPart(z, "xl/workbook.xml", "workbook", func(d *xml.Decoder, e xml.StartElement) error {
		switch e.Name.Local {
		case "workbookPr":
			switch attr(e, "date1904") {
			case "1", "true":
				p.date1904 = true
			case "", "0", "false":
			default:
				return ErrFormat
			}
		case "sheets":
			return children(d, func(d *xml.Decoder, e xml.StartElement) error {
				if len(sheets) >= 4096 {
					return ErrLimit
				}
				if e.Name.Local != "sheet" || attr(e, "id") == "" {
					return ErrFormat
				}
				sheets = append(sheets, sheet{name: attr(e, "name"), id: attr(e, "id")})
				return skipElement(d)
			})
		}
		return skipElement(d)
	})
	if err != nil {
		return err
	}
	s, err := p.choose(sheets)
	if err != nil {
		return err
	}
	var target, shared string
	err = p.xmlPart(z, "xl/_rels/workbook.xml.rels", "Relationships", func(d *xml.Decoder, e xml.StartElement) error {
		if e.Name.Local != "Relationship" {
			return ErrFormat
		}
		kind := attr(e, "Type")
		var part *string
		switch {
		case attr(e, "Id") == s.id:
			if !strings.HasSuffix(kind, "/worksheet") {
				return model.ErrUnsupported
			}
			part = &target
		case strings.HasSuffix(kind, "/sharedStrings"):
			part = &shared
		default:
			return skipElement(d)
		}
		mode, path := attr(e, "TargetMode"), attr(e, "Target")
		if mode != "" && mode != "Internal" || strings.ContainsAny(path, ":\\?#") {
			return model.ErrUnsupported
		}
		if strings.HasPrefix(path, "/") {
			path = path[1:]
		} else {
			path = "xl/" + path
		}
		if *part != "" || !fs.ValidPath(path) || !strings.HasPrefix(path, "xl/") {
			return ErrFormat
		}
		*part = path
		return skipElement(d)
	})
	if err != nil {
		return err
	}
	if target == "" {
		return ErrSheet
	}
	var stringsTable []string
	if shared != "" {
		err = p.xmlPart(z, shared, "sst", func(d *xml.Decoder, e xml.StartElement) error {
			if e.Name.Local == "extLst" {
				return skipElement(d)
			}
			if e.Name.Local != "si" {
				return ErrFormat
			}
			if len(stringsTable) >= maxCells {
				return ErrLimit
			}
			value, err := richText(d)
			if err != nil {
				return err
			}
			stringsTable = append(stringsTable, value)
			return nil
		})
		if err != nil {
			return err
		}
	}
	found := false
	err = p.xmlPart(z, target, "worksheet", func(d *xml.Decoder, e xml.StartElement) error {
		switch e.Name.Local {
		case "sheetData":
			if found {
				return ErrFormat
			}
			found = true
			return children(d, func(d *xml.Decoder, e xml.StartElement) error {
				if e.Name.Local != "row" {
					return ErrFormat
				}
				return p.xlsxRow(d, e, stringsTable)
			})
		case "mergeCells":
			return p.mergedSheet()
		}
		return skipElement(d)
	})
	if err == nil && !found {
		return ErrFormat
	}
	return err
}

func (p *parser) xlsxRow(d *xml.Decoder, e xml.StartElement, shared []string) error {
	previous := p.pos.Row
	n := previous + 1
	fixed := false
	if ref, ok := reference(e); ok {
		var err error
		n, err = strconv.Atoi(ref)
		if err != nil {
			return ErrFormat
		}
		fixed = true
	}
	p.pos.Row, p.pos.Column = n, 0
	if n <= previous || n > 1_048_576 {
		return ErrFormat
	}
	var row []rawCell
	err := children(d, func(d *xml.Decoder, e xml.StartElement) error {
		if e.Name.Local != "c" {
			return ErrFormat
		}
		// 缺少 r 时相邻单元格连续。若行本身省略了 r，第一处显式
		// 单元格坐标仍能给出跳过空行后的实际行号。
		col := len(row) + 1
		if ref, ok := reference(e); ok {
			c, r, err := coordinate(ref)
			p.pos.Column = c
			if err != nil || r <= previous || fixed && r != p.pos.Row {
				return ErrFormat
			}
			col, p.pos.Row, fixed = c, r, true
		}
		p.pos.Column = col
		if col <= len(row) {
			return ErrFormat
		}
		if col > p.opts.Limits.Columns {
			return ErrLimit
		}
		value, err := xlsxCell(d, attr(e, "t"), shared)
		if err != nil {
			return err
		}
		row = append(row, make([]rawCell, col-len(row))...)
		row[col-1] = value
		return nil
	})
	if err != nil {
		return err
	}
	if len(row) == 0 {
		return nil
	}
	return p.emit(row)
}

func reference(e xml.StartElement) (string, bool) {
	for _, a := range e.Attr {
		if a.Name.Local == "r" {
			return a.Value, true
		}
	}
	return "", false
}

func coordinate(ref string) (int, int, error) {
	col := 0
	for len(ref) > 0 && ref[0] >= 'A' && ref[0] <= 'Z' {
		col = 26*col + int(ref[0]-'A') + 1
		if col > 16384 {
			return 0, 0, ErrFormat
		}
		ref = ref[1:]
	}
	row, err := strconv.Atoi(ref)
	if err != nil || col == 0 || row < 1 || row > 1_048_576 || ref != strconv.Itoa(row) {
		return 0, 0, ErrFormat
	}
	return col, row, nil
}

func xlsxCell(d *xml.Decoder, kind string, shared []string) (rawCell, error) {
	var v string
	seen := false
	err := children(d, func(d *xml.Decoder, e xml.StartElement) error {
		if e.Name.Local == "f" {
			return model.ErrUnsupported
		}
		if seen {
			return ErrFormat
		}
		seen = true
		if e.Name.Local == "is" && kind == "inlineStr" {
			var err error
			v, err = richText(d)
			return err
		}
		if e.Name.Local != "v" || kind == "inlineStr" {
			return ErrFormat
		}
		var err error
		v, err = plainText(d)
		return err
	})
	if err != nil {
		return rawCell{}, err
	}
	switch kind {
	case "inlineStr", "str":
	case "s":
		i, err := strconv.Atoi(v)
		if err != nil || i < 0 || i >= len(shared) {
			return rawCell{}, ErrCell
		}
		v = shared[i]
	case "d":
		if _, err := model.ParseDate(v); err != nil {
			return rawCell{}, errors.Join(ErrCell, err)
		}
	case "", "n":
		if v != "" {
			if _, err := decimal(v); err != nil {
				return rawCell{}, errors.Join(ErrCell, err)
			}
			return rawCell{value: v, numeric: true}, nil
		}
	default:
		return rawCell{}, model.ErrUnsupported
	}
	return rawCell{value: v}, nil
}

// richText 连接实际文字，跳过字体和拼音注音等显示信息。
func richText(d *xml.Decoder) (string, error) {
	var b strings.Builder
	readText := func(d *xml.Decoder, e xml.StartElement) error {
		if e.Name.Local == "rPr" {
			return skipElement(d)
		}
		if e.Name.Local != "t" {
			return ErrFormat
		}
		part, err := plainText(d)
		if err != nil {
			return err
		}
		b.WriteString(part)
		return nil
	}
	err := children(d, func(d *xml.Decoder, e xml.StartElement) error {
		switch e.Name.Local {
		case "r":
			return children(d, readText)
		case "rPh", "phoneticPr":
			return skipElement(d)
		default:
			return readText(d, e)
		}
	})
	return b.String(), err
}

type xmlVisitor func(*xml.Decoder, xml.StartElement) error

// 文本和值节点只能有直接字符内容。DecodeElement 到 string 会跳过
// 嵌套标签，可能把损坏的数值误判为空。
func plainText(d *xml.Decoder) (string, error) {
	var b strings.Builder
	for {
		token, err := d.Token()
		if err != nil {
			return "", err
		}
		switch t := token.(type) {
		case xml.CharData:
			b.Write(t)
		case xml.Comment:
		case xml.EndElement:
			return b.String(), nil
		default:
			return "", ErrFormat
		}
	}
}

// 无关的样式、扩展等不构造对象树，也不能无限嵌套。
func skipElement(d *xml.Decoder) error {
	for depth := 1; depth > 0; {
		tok, err := d.Token()
		if err != nil {
			return err
		}
		switch tok.(type) {
		case xml.StartElement:
			depth++
			if depth > 128 {
				return ErrLimit
			}
		case xml.EndElement:
			depth--
		case xml.Directive:
			return model.ErrUnsupported
		}
	}
	return nil
}

// xmlPart 要求唯一根元素且读取到物理 EOF。这里只按明确关系取部件，不解引用网址。
func (p *parser) xmlPart(z archive, path, root string, visit xmlVisitor) error {
	p.pos.Part = path
	b, err := p.expand(z, path)
	if err != nil {
		return err
	}
	d := xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))))
	seen := false
	for {
		t, err := d.Token()
		if errors.Is(err, io.EOF) {
			if seen {
				return nil
			}
			return io.ErrUnexpectedEOF
		}
		if err != nil {
			return err
		}
		switch e := t.(type) {
		case xml.StartElement:
			if e.Name.Local != root || seen {
				return ErrFormat
			}
			seen = true
			if err := children(d, visit); err != nil {
				return err
			}
		case xml.CharData:
			if len(bytes.TrimSpace(e)) != 0 {
				return ErrFormat
			}
		case xml.Directive:
			return model.ErrUnsupported
		}
	}
}

// 每个访问者须完整消费它的子元素。逐行处理，避免先构造整张 XML 对象树。
func children(d *xml.Decoder, visit xmlVisitor) error {
	for {
		t, err := d.Token()
		if err != nil {
			return err
		}
		switch e := t.(type) {
		case xml.EndElement:
			return nil
		case xml.StartElement:
			if err := visit(d, e); err != nil {
				return err
			}
		case xml.CharData:
			if len(bytes.TrimSpace(e)) != 0 {
				return ErrFormat
			}
		case xml.Directive:
			return model.ErrUnsupported
		}
	}
}

func attr(e xml.StartElement, key string) string {
	for _, a := range e.Attr {
		if a.Name.Local == key {
			return a.Value
		}
	}
	return ""
}

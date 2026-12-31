package table

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"strconv"

	"github.com/richardlehane/mscfb"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

var le = binary.LittleEndian

// CFB 可能反复查询分配表。物理文件上限之外，分别限制目录构造和流读取。
// mscfb 会将底层错误改写为自己的错误类型，保留原始原因便于判别限额。
type compoundReader struct {
	body          *bytes.Reader
	budget, calls int
	err           error
	chain         map[int64]bool
}

func (r *compoundReader) ReadAt(dst []byte, off int64) (int, error) {
	if len(dst) > r.budget || r.calls <= 0 {
		r.err = ErrLimit
		return 0, r.err
	}
	r.budget -= len(dst)
	r.calls--
	// 读取单个流时，每个 FAT 或 MiniFAT 表项只能访问一次。
	if r.chain != nil && len(dst) == 4 {
		if r.chain[off] {
			r.err = ErrFormat
			return 0, r.err
		}
		r.chain[off] = true
	}
	n, err := r.body.ReadAt(dst, off)
	if err != nil {
		r.err = err
	}
	return n, err
}

func workbook(b []byte) ([]byte, error) {
	if len(b) < 512 {
		return nil, io.ErrUnexpectedEOF
	}
	v, shift := le.Uint16(b[26:]), le.Uint16(b[30:])
	if (v != 3 || shift != 9) && (v != 4 || shift != 12) {
		return nil, model.ErrUnsupported
	}
	if le.Uint16(b[28:]) != 0xfffe || le.Uint16(b[32:]) != 6 || le.Uint32(b[56:]) != 4096 {
		return nil, ErrFormat
	}
	if len(b)%(1<<shift) != 0 {
		return nil, io.ErrUnexpectedEOF
	}
	sectors := uint32(len(b)>>shift) - 1
	for _, offset := range []int{40, 44, 64, 72} {
		if le.Uint32(b[offset:]) > sectors {
			return nil, ErrFormat
		}
	}
	r := &compoundReader{body: bytes.NewReader(b), budget: 2 << 20, calls: 100_000}
	doc, err := mscfb.New(r)
	if err != nil {
		return nil, errors.Join(err, r.err)
	}
	var book *mscfb.File
	for _, f := range doc.File {
		if len(f.Path) > 0 || f.FileInfo().IsDir() {
			continue
		}
		switch f.Name {
		case "Workbook":
			if book != nil {
				return nil, ErrMember
			}
			book = f
		case "Book", "EncryptedPackage":
			return nil, model.ErrUnsupported
		}
	}
	if book == nil {
		return nil, ErrMember
	}
	if book.Size <= 0 || book.Size > int64(len(b)) {
		return nil, ErrFormat
	}
	r.budget, r.calls = 2*len(b), 2*len(b)/64+16
	r.chain = make(map[int64]bool)
	stream := make([]byte, int(book.Size))
	// mscfb 每次 Read 都会合并连续扇区并移动剩余索引。分块限制
	// 单次索引长度，避免大工作簿按整个流的扇区数承担平方级开销。
	const block = 64 << 10
	for start := 0; start < len(stream); start += block {
		part := stream[start:min(start+block, len(stream))]
		n, err := book.Read(part)
		if err != nil || n != len(part) {
			return nil, errors.Join(err, r.err, io.ErrUnexpectedEOF)
		}
	}
	return stream, nil
}

// biff 是一个尚未消费的 BIFF8 子流。单条记录只读其声明的有效载荷。
type biff []byte

func (r *biff) next() (uint16, []byte, error) {
	b := *r
	if len(b) < 4 {
		return 0, nil, io.ErrUnexpectedEOF
	}
	id, n := le.Uint16(b), int(le.Uint16(b[2:]))
	if n > 8224 || id == 0 {
		return 0, nil, ErrFormat
	}
	if n > len(b)-4 {
		return 0, nil, io.ErrUnexpectedEOF
	}
	*r = b[4+n:]
	return id, b[4 : 4+n], nil
}

func (r *biff) begin(kind uint16) error {
	id, b, err := r.next()
	if err != nil {
		return err
	}
	if id != 0x0809 || len(b) < 4 || le.Uint16(b) != 0x0600 || le.Uint16(b[2:]) != kind {
		return model.ErrUnsupported
	}
	return nil
}

func (p *parser) xls(b []byte) error {
	p.pos.Part = "Workbook"
	stream, err := workbook(b)
	if err != nil {
		return err
	}
	r := biff(stream)
	if err := r.begin(5); err != nil {
		return err
	}
	var sheets []sheet
	var shared []string
	offsets := make(map[int]bool)
	for {
		id, data, err := r.next()
		if err != nil {
			return err
		}
		switch id {
		case 0x000a: // EOF
			if len(data) != 0 {
				return ErrFormat
			}
			s, err := p.choose(sheets)
			if err != nil {
				return err
			}
			end := len(stream)
			for off := range offsets {
				if off < len(stream)-len(r) {
					return ErrFormat
				}
				if off > s.offset {
					end = min(end, off)
				}
			}
			return p.xlsSheet(stream[s.offset:end], shared)
		case 0x002f: // FilePass
			return model.ErrUnsupported
		case 0x0022: // Date1904
			if len(data) != 2 || le.Uint16(data) > 1 {
				return ErrFormat
			}
			p.date1904 = le.Uint16(data) == 1
		case 0x0085: // BoundSheet8
			if len(sheets) >= 4096 {
				return ErrLimit
			}
			if len(data) < 8 {
				return ErrFormat
			}
			if data[5] != 0 {
				return model.ErrUnsupported
			}
			off := int(le.Uint32(data))
			if off < 0 || off >= len(stream) || offsets[off] {
				return ErrFormat
			}
			offsets[off] = true
			name, err := stringValue(data[7:], int(data[6]))
			if err != nil {
				return err
			}
			sheets = append(sheets, sheet{name: name, offset: off})
		case 0x00fc: // SST
			if shared != nil {
				return ErrFormat
			}
			shared, err = r.strings(data)
			if err != nil {
				return err
			}
		case 0x0809:
			return ErrFormat
		}
	}
}

func (p *parser) xlsSheet(r biff, shared []string) error {
	if err := r.begin(0x10); err != nil {
		return err
	}
	var row []rawCell
	for {
		id, data, err := r.next()
		if err != nil {
			return err
		}
		switch id {
		case 0x000a:
			if len(data) != 0 {
				return ErrFormat
			}
			if len(row) == 0 {
				return nil
			}
			return p.emit(row)
		case 0x00e5:
			return p.mergedSheet()
		case 0x0809: // 不接受嵌套子流。
			return model.ErrUnsupported
		case 0x00fd, 0x0204, 0x0203, 0x027e, 0x00bd, 0x0201, 0x00be, 0x0006, 0x0205, 0x00d6:
			// 单元格记录以行列号开头。遇到下一行或正常 EOF 才能提交上一行。
		default:
			continue // 行属性、样式、索引、打印等不携带表格值的记录。
		}
		if len(data) < 4 {
			return ErrFormat
		}
		n, col := int(le.Uint16(data))+1, int(le.Uint16(data[2:]))+1
		if n != p.pos.Row {
			if n < p.pos.Row {
				p.pos.Row, p.pos.Column = n, col
				return ErrFormat
			}
			if len(row) > 0 {
				if err := p.emit(row); err != nil {
					return err
				}
				row = nil
			}
			p.pos.Row = n
		}
		p.pos.Column = col
		if col <= len(row) || col > 256 {
			return ErrFormat
		}
		if col > p.opts.Limits.Columns {
			return ErrLimit
		}
		values, err := xlsCells(id, data, shared)
		if err != nil {
			return err
		}
		if col+len(values)-1 > p.opts.Limits.Columns {
			return ErrLimit
		}
		row = append(row, make([]rawCell, col-len(row)-1)...)
		row = append(row, values...)
	}
}

func xlsCells(id uint16, b []byte, shared []string) ([]rawCell, error) {
	var v rawCell
	var err error
	switch id {
	case 0x00fd: // LabelSst
		if len(b) != 10 || le.Uint32(b[6:]) >= uint32(len(shared)) {
			return nil, ErrCell
		}
		v.value = shared[le.Uint32(b[6:])]
	case 0x0204: // Label
		if len(b) < 9 {
			return nil, ErrFormat
		}
		v.value, err = stringValue(b[8:], int(le.Uint16(b[6:])))
	case 0x0203: // Number
		if len(b) != 14 {
			return nil, ErrFormat
		}
		v, err = number(math.Float64frombits(le.Uint64(b[6:])))
	case 0x027e: // RK
		if len(b) != 10 {
			return nil, ErrFormat
		}
		v, err = rk(le.Uint32(b[6:]))
	case 0x0201: // Blank
		if len(b) != 6 {
			return nil, ErrFormat
		}
	case 0x00bd, 0x00be: // MulRk、MulBlank
		if len(b) < 6 {
			return nil, ErrFormat
		}
		step := 2
		if id == 0x00bd {
			step = 6
		}
		last := int(le.Uint16(b[len(b)-2:]))
		n := last - int(le.Uint16(b[2:])) + 1
		if last > 255 || n < 2 || len(b) != 6+n*step {
			return nil, ErrFormat
		}
		cells := make([]rawCell, n)
		if id == 0x00bd {
			for i := range cells {
				cells[i], err = rk(le.Uint32(b[6+i*6:]))
				if err != nil {
					return nil, err
				}
			}
		}
		return cells, nil
	default: // Formula、BoolErr、RString
		return nil, model.ErrUnsupported
	}
	return []rawCell{v}, err
}

func number(n float64) (rawCell, error) {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return rawCell{}, ErrCell
	}
	return rawCell{value: strconv.FormatFloat(n, 'f', -1, 64), numeric: true}, nil
}

func rk(bits uint32) (rawCell, error) {
	var n float64
	if bits&2 != 0 {
		n = float64(int32(bits) >> 2)
	} else {
		n = math.Float64frombits(uint64(bits&^3) << 32)
	}
	if bits&1 != 0 {
		n /= 100
	}
	return number(n)
}

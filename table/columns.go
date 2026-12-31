package table

import (
	"errors"
	"strconv"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

type rawCell struct {
	value   string
	numeric bool
}

// 工作表末尾的合并声明可能改变表头和此前所有行的含义。
func (p *parser) mergedSheet() error {
	p.out.Rows, p.out.Header = nil, nil
	p.pos.Row, p.pos.Column = 0, 0
	return model.ErrUnsupported
}

// bind 仅按精确表头建立一次映射。缺列时没有真实列号，保留请求列名。
func (p *parser) bind(src []rawCell) error {
	if len(src) == 0 {
		return ErrHeader
	}
	keys := make(map[string]int, len(src))
	for i, v := range src {
		p.pos.Column = i + 1
		if _, found := keys[v.value]; found || v.value == "" || v.numeric {
			return ErrHeader
		}
		keys[v.value] = i
	}
	p.pos.Column = 0
	if len(p.opts.Columns) == 0 {
		for i, v := range src {
			p.out.Header = append(p.out.Header, v.value)
			p.index = append(p.index, i)
		}
	} else {
		for _, c := range p.opts.Columns {
			index, ok := keys[c.Name]
			if !ok {
				p.pos.Name = c.Name
				return ErrHeader
			}
			p.out.Header = append(p.out.Header, c.Name)
			p.index = append(p.index, index)
		}
	}
	p.width = len(src)
	return nil
}

func (p *parser) emit(src []rawCell) error {
	p.pos.Column = 0
	if p.headerless {
		p.width = len(src)
		p.index = p.index[:0]
		for i := range src {
			p.index = append(p.index, i)
		}
	} else if p.width == 0 {
		return p.bind(src)
	} else if len(src) > p.width || p.opts.Format == CSV && len(src) != p.width {
		p.pos.Column = min(len(src), p.width) + 1
		return ErrWidth
	}
	if len(p.out.Rows) >= p.opts.Limits.Rows || p.width > p.opts.Limits.Cells-p.cells {
		return ErrLimit
	}
	// 共享字符串可被许多格反复引用。按展开后的逻辑字节计数，限制
	// 重复校验同一长字符串的开销，不依赖底层是否复用内存。
	for i, raw := range src {
		p.valueBytes += int64(len(raw.value))
		if p.valueBytes > p.opts.Limits.ValueBytes {
			p.pos.Column = i + 1
			return ErrLimit
		}
	}
	row := Row{Number: p.pos.Row, Cells: make([]Cell, len(p.index))}
	for i, col := range p.index {
		var raw rawCell
		if col < len(src) {
			raw = src[col]
		}
		c := Cell{Column: col + 1, Raw: raw.value, Text: raw.value, Blank: raw.value == ""}
		if !c.Blank && len(p.opts.Columns) > 0 {
			value, err := p.convert(raw, p.opts.Columns[i].Kind)
			if err != nil {
				p.pos.Column = col + 1
				return errors.Join(ErrCell, err)
			}
			c.Text = value
		}
		row.Cells[i] = c
	}
	p.cells += p.width
	p.out.Rows = append(p.out.Rows, row)
	return nil
}

func (p *parser) convert(raw rawCell, kind Kind) (string, error) {
	s := raw.value
	switch kind {
	case Text:
		if raw.numeric {
			return "", ErrCell
		}
	case Date:
		if raw.numeric {
			return serialDate(s, p.date1904)
		}
		d, err := model.ParseDate(s)
		return string(d), err
	case Number:
		n, err := decimal(s)
		if err != nil {
			return "", err
		}
		return n.String(), nil
	}
	return s, nil
}

// Decimal 按 Number 的规则解析 Raw，支持科学计数法。空格位不视为零。
func (c Cell) Decimal() (model.Decimal, error) {
	return decimal(c.Raw)
}

// 有些工作簿把小数写成科学计数法。移动小数点时不能经 float64。
func decimal(s string) (model.Decimal, error) {
	idx := strings.IndexAny(s, "Ee")
	if idx < 0 {
		return model.ParseDecimal(s)
	}
	n, err := strconv.ParseInt(s[idx+1:], 10, 16)
	if err != nil {
		return model.Decimal{}, model.ErrInvalidDecimal
	}
	mantissa := s[:idx]
	sign := ""
	if strings.HasPrefix(mantissa, "-") || strings.HasPrefix(mantissa, "+") {
		sign, mantissa = mantissa[:1], mantissa[1:]
	}
	a, b, point := strings.Cut(mantissa, ".")
	if a == "" || point && b == "" || strings.Trim(a+b, "0123456789") != "" {
		return model.Decimal{}, model.ErrInvalidDecimal
	}
	digits := a + b
	pos := len(a) + int(n)
	if len(digits)-pos > model.MaxDecimalScale || pos-len(digits) > model.MaxDecimalDigits {
		return model.Decimal{}, model.ErrDecimalOverflow
	}
	switch {
	case pos <= 0:
		s = "0." + strings.Repeat("0", -pos) + digits
	case pos >= len(digits):
		s = digits + strings.Repeat("0", pos-len(digits))
	default:
		s = digits[:pos] + "." + digits[pos:]
	}
	return model.ParseDecimal(sign + s)
}

func serialDate(s string, use1904 bool) (string, error) {
	n, err := decimal(s)
	if err != nil {
		return "", err
	}
	days, err := n.Round(0, model.RoundExact)
	if err != nil {
		return "", err
	}
	day, err := strconv.Atoi(days.String())
	if err != nil || day < 0 {
		return "", model.ErrInvalidTime
	}
	epoch := model.Date("1904-01-01")
	if !use1904 {
		epoch = "1899-12-31"
		// Excel 的 1900 日期系统保留了虚构的 2 月 29 日。
		if day == 0 || day == 60 {
			return "", model.ErrInvalidTime
		}
		if day > 60 {
			day--
		}
	}
	d, err := epoch.AddDays(day)
	return string(d), err
}

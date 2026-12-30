package table

import (
	"bytes"
	"encoding/csv"
	"errors"
	"io"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// CSV 的逗号、引号和换行不可能出现在所支持多字节编码的后续字节中。
// 先分字段再按声明解码，既能定位坏字节，也能保住此前完整的行。
func (p *parser) csv(b []byte) error {
	if bytes.HasPrefix(b, []byte("\xef\xbb\xbf")) {
		if p.opts.Encoding != UTF8 {
			return ErrEncoding
		}
		b = b[3:]
	}
	prefix, overflow := csvPrefix(b, p.opts.Limits.Columns)
	r := csv.NewReader(bytes.NewReader(prefix))
	r.ReuseRecord = true
	if p.headerless {
		r.FieldsPerRecord = -1
	}
	for {
		values, err := r.Read()
		if errors.Is(err, io.EOF) {
			if overflow != 0 {
				p.pos.Row, p.pos.Column = overflow, p.opts.Limits.Columns+1
				return ErrLimit
			}
			return nil
		}
		if err != nil {
			var bad *csv.ParseError
			if errors.As(err, &bad) {
				p.pos.Row, p.pos.Column = bad.Line, len(values)+1
				if errors.Is(err, csv.ErrFieldCount) {
					p.pos.Column = min(p.width, len(values)) + 1
					return errors.Join(ErrWidth, err)
				}
			}
			return err
		}
		p.pos.Row, _ = r.FieldPos(0)
		row := make([]rawCell, len(values))
		for i, v := range values {
			row[i].value, err = decode(v, p.opts.Encoding)
			if err != nil {
				p.pos.Column = i + 1
				return err
			}
		}
		if err := p.emit(row); err != nil {
			return err
		}
	}
}

// encoding/csv 在 Read 返回前已为整行分配索引。先以相同的双引号规则
// 截断超宽记录，避免大量连续分隔符绕过列预算。语法错误仍交由标准库判断。
func csvPrefix(b []byte, limit int) ([]byte, int) {
	start, line, record, fields := 0, 1, 1, 1
	quoted := false
	for i, c := range b {
		switch c {
		case '"':
			quoted = !quoted
		case '\n':
			line++
			if !quoted {
				start, record, fields = i+1, line, 1
			}
		case ',':
			if !quoted {
				fields++
				if fields > limit {
					return b[:start], record
				}
			}
		}
	}
	return b, 0
}

func decode(s string, enc Encoding) (string, error) {
	if enc == UTF8 {
		if !utf8.ValidString(s) {
			return "", ErrEncoding
		}
		return s, nil
	}
	codec := simplifiedchinese.GBK
	if enc == GB18030 {
		codec = simplifiedchinese.GB18030
	}
	// x/text 在非法序列上也可能无错输出 U+FFFD。只承认源编码本来
	// 就表示这个字符的次数，并单独约束四字节序列的两个十进制位。
	replacements := 0
	for i := 0; i < len(s); {
		switch {
		case s[i] <= 0x80:
			i++
		case s[i] == 0xff || i+1 >= len(s):
			return "", ErrEncoding
		case s[i+1] >= 0x40 && s[i+1] != 0x7f && s[i+1] < 0xff:
			i += 2
		case enc == GB18030 && i+3 < len(s) && '0' <= s[i+1] && s[i+1] <= '9' &&
			0x81 <= s[i+2] && s[i+2] < 0xff && '0' <= s[i+3] && s[i+3] <= '9':
			if s[i:i+4] == "\x84\x31\xa4\x37" {
				replacements++
			}
			i += 4
		default:
			return "", ErrEncoding
		}
	}
	v, err := codec.NewDecoder().String(s)
	if err != nil || strings.Count(v, "\ufffd") != replacements {
		return "", errors.Join(ErrEncoding, err)
	}
	return v, nil
}

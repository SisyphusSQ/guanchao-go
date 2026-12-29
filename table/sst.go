package table

import (
	"io"
	"unicode/utf16"
)

// unicodeText 解码 BIFF8 的低字节压缩或 UTF-16。低字节压缩不使用系统代码页。
func unicodeText(units []uint16) (string, error) {
	for i := 0; i < len(units); i++ {
		if !utf16.IsSurrogate(rune(units[i])) {
			continue
		}
		if units[i] > 0xdbff || i+1 == len(units) || units[i+1] < 0xdc00 || units[i+1] > 0xdfff {
			return "", ErrEncoding
		}
		i++
	}
	return string(utf16.Decode(units)), nil
}

func stringValue(b []byte, n int) (string, error) {
	if len(b) < 1 || b[0] > 1 || len(b) != 1+n*(1+int(b[0])) {
		return "", ErrFormat
	}
	units := make([]uint16, n)
	for i := range units {
		if b[0] == 1 {
			units[i] = le.Uint16(b[1+2*i:])
		} else {
			units[i] = uint16(b[1+i])
		}
	}
	return unicodeText(units)
}

// SST 跨记录时，只有字符区续段带新的字符宽度标志。字符串头、富文本
// 格式段及注音段的边界不能按普通字节串拼接。
type sstReader struct {
	stream *biff
	buf    []byte
}

func (s *sstReader) refill() error {
	id, b, err := s.stream.next()
	if err != nil {
		return err
	}
	if id != 0x003c || len(b) == 0 {
		return ErrFormat
	}
	s.buf = b
	return nil
}

func (r *biff) strings(b []byte) ([]string, error) {
	if len(b) < 8 {
		return nil, io.ErrUnexpectedEOF
	}
	count := le.Uint32(b[4:])
	if count > le.Uint32(b) {
		return nil, ErrFormat
	}
	if count > maxCells {
		return nil, ErrLimit
	}
	s := sstReader{stream: r, buf: b[8:]}
	values := make([]string, 0)
	for range count {
		if len(s.buf) == 0 {
			if err := s.refill(); err != nil {
				return nil, err
			}
		}
		v, err := s.readString()
		if err != nil {
			return nil, err
		}
		values = append(values, v)
	}
	if len(s.buf) != 0 {
		return nil, ErrFormat
	}
	return values, nil
}

func (s *sstReader) readString() (string, error) {
	if len(s.buf) < 3 {
		return "", io.ErrUnexpectedEOF
	}
	n, flags := int(le.Uint16(s.buf)), s.buf[2]
	if flags&^0x0d != 0 || n > 32767 {
		return "", ErrFormat
	}
	s.buf = s.buf[3:]
	var extra int64
	if flags&8 != 0 {
		if len(s.buf) < 2 {
			return "", io.ErrUnexpectedEOF
		}
		extra += 4 * int64(le.Uint16(s.buf))
		s.buf = s.buf[2:]
	}
	if flags&4 != 0 {
		if len(s.buf) < 4 {
			return "", io.ErrUnexpectedEOF
		}
		extra += int64(le.Uint32(s.buf))
		s.buf = s.buf[4:]
	}
	units := make([]uint16, n)
	wide := flags&1 == 1
	for i := range units {
		if len(s.buf) == 0 {
			if err := s.refill(); err != nil {
				return "", err
			}
			if s.buf[0] > 1 || len(s.buf) == 1 {
				return "", ErrFormat
			}
			wide = s.buf[0] == 1
			s.buf = s.buf[1:]
		}
		if wide {
			if len(s.buf) < 2 {
				return "", ErrEncoding
			}
			units[i] = le.Uint16(s.buf)
			s.buf = s.buf[2:]
		} else {
			units[i] = uint16(s.buf[0])
			s.buf = s.buf[1:]
		}
	}
	for extra > 0 {
		if len(s.buf) == 0 {
			if err := s.refill(); err != nil {
				return "", err
			}
		}
		k := min(extra, int64(len(s.buf)))
		s.buf = s.buf[k:]
		extra -= k
	}
	return unicodeText(units)
}

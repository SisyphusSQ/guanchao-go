package nsdp

import (
	"bytes"
	"context"
	"io"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"

	"github.com/SisyphusSQ/guanchao-go/model"
)

type column struct {
	text          string
	columns, rows int
}

func key(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, s)
}

// 每行仅属于当前最内层表。表格外的布局和子资源不提供统计值。
type sheet struct {
	id            int
	open, writing bool
	cells         []column
	text          strings.Builder
}

func (s *sheet) flushCell() {
	if s.writing {
		s.cells[len(s.cells)-1].text = strings.TrimSpace(s.text.String())
		s.text.Reset()
		s.writing = false
	}
}

func (s *sheet) flushRow(visit func(int, []column)) {
	s.flushCell()
	if len(s.cells) > 0 {
		visit(s.id, s.cells)
	}
	s.open = false
	s.cells = nil
}

// 分词器只解码文本与实体，标签属性只看行列合并。开始下一格或下一行时，
// 上一格或行可能省略了结束标签。文档末尾残缺的表不作完整快照使用。
func rows(ctx context.Context, b []byte, visit func(int, []column)) error {
	if len(b) == 0 || len(b) > maxBody || !utf8.Valid(b) {
		return model.ErrProtocol
	}
	z := html.NewTokenizer(bytes.NewReader(b))
	z.SetMaxBuf(128 << 10)
	var stack []*sheet
	count := 0
	var hidden []string
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		kind := z.Next()
		if kind == html.ErrorToken {
			if z.Err() != io.EOF || len(hidden) != 0 || len(stack) != 0 {
				return model.ErrProtocol
			}
			return nil
		}
		var s *sheet
		if len(stack) > 0 {
			s = stack[len(stack)-1]
		}
		if kind == html.TextToken {
			if len(hidden) == 0 && s != nil && s.writing {
				s.text.Write(z.Text())
			}
			continue
		}
		if kind != html.StartTagToken && kind != html.EndTagToken && kind != html.SelfClosingTagToken {
			continue
		}
		name, more := z.TagName()
		tag := string(name)
		end := kind == html.EndTagToken
		switch tag {
		case "script", "style", "template", "noscript", "iframe":
			if end {
				if len(hidden) == 0 || hidden[len(hidden)-1] != tag {
					return model.ErrProtocol
				}
				hidden = hidden[:len(hidden)-1]
			} else if kind == html.StartTagToken {
				if len(hidden) == 0 && s != nil && s.writing {
					s.text.WriteByte(' ')
				}
				hidden = append(hidden, tag)
			}
			continue
		}
		if len(hidden) != 0 {
			continue
		}
		if tag == "table" {
			if end {
				if s == nil {
					return model.ErrProtocol
				}
				s.flushRow(visit)
				stack = stack[:len(stack)-1]
			} else if kind == html.StartTagToken {
				if s != nil && s.writing {
					s.text.WriteByte(' ')
				}
				count++
				stack = append(stack, &sheet{id: count})
			}
			continue
		}
		if s == nil {
			continue
		}
		switch tag {
		case "br", "p", "div", "sup", "sub":
			// 保留段落和上下标的边界，不能把两段数字或数字脚注拼成新值。
			if s.writing {
				s.text.WriteByte(' ')
			}
		case "tr":
			s.flushRow(visit)
			s.open = !end
		case "td", "th":
			s.flushCell()
			if end || !s.open {
				continue
			}
			c := column{columns: 1, rows: 1}
			for more {
				var k, v []byte
				k, v, more = z.TagAttr()
				switch string(k) {
				case "colspan":
					c.columns, _ = strconv.Atoi(string(v))
				case "rowspan":
					c.rows, _ = strconv.Atoi(string(v))
				}
			}
			s.cells = append(s.cells, c)
			s.writing = kind == html.StartTagToken
		}
	}
}

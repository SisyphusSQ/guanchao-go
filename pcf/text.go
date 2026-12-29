package pcf

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/SisyphusSQ/guanchao-go/table"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// 2.1 版成分行没有列名，按公告字段顺序赋名。末尾的预留列也必须存在。
var columns = [...]string{
	"InstrumentID", "InstrumentName", "Quantity", "SubstitutionFlag",
	"CreationPremiumRate", "RedemptionDiscountRate", "SubstitutionCashAmount",
	"UnderlyingSecurityID", "BuyorSelltoOpen", "Reserved",
}

func (d *document) text(ctx context.Context, raw []byte, enc table.Encoding) error {
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	var line int
	var inList, ended bool
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		line++
		s := scanner.Text()
		if enc == table.GBK || enc == table.GB18030 {
			codec := simplifiedchinese.GBK
			if enc == table.GB18030 {
				codec = simplifiedchinese.GB18030
			}
			decoded, err := codec.NewDecoder().String(s)
			if err != nil || strings.ContainsRune(decoded, utf8.RuneError) {
				return syntax(line, 0, "encoding", "无法按指定编码解码")
			}
			s = decoded
		} else if !utf8.ValidString(s) {
			return syntax(line, 0, "encoding", "不是 UTF-8")
		} else if line == 1 {
			s = strings.TrimPrefix(s, "\uFEFF")
		}
		switch {
		case ended:
			if strings.TrimSpace(s) != "" {
				return syntax(line, 0, "ENDENDEND", "结束标记后有多余内容")
			}
		case !inList && s == "TAGTAG":
			inList = true
		case !inList:
			k, v, ok := strings.Cut(s, "=")
			if !ok || strings.TrimSpace(k) == "" {
				return syntax(line, 0, "header", "应为键值对或 TAGTAG")
			}
			if err := d.header.put(strings.TrimSpace(k), v, line); err != nil {
				return err
			}
		case s == "ENDENDEND":
			ended = true
		default:
			if len(d.rows) >= 999 {
				return syntax(line, len(d.rows)+1, "Recordnum", "成分行数超出版本上限")
			}
			cells := strings.Split(s, "|")
			r := newRow(line, len(d.rows)+1)
			if len(cells) < len(columns) {
				return syntax(line, r.index, columns[len(cells)], "成分行缺少尾列")
			}
			for i, val := range cells {
				if i < len(columns) {
					r.fields[columns[i]] = val
				} else {
					r.fields[fmt.Sprintf("Extra%d", i+1)] = val
				}
			}
			d.rows = append(d.rows, r)
		}
	}
	if scanner.Err() != nil {
		return syntax(line+1, 0, "line", "单行超出读取上限")
	}
	if !inList {
		return syntax(line+1, 0, "TAGTAG", "缺少成分列表")
	}
	if !ended {
		return syntax(line+1, 0, "ENDENDEND", "缺少结束标记")
	}
	return nil
}

package szse

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// script 与 style 是 HTML 原始文本元素，内部的小于号不能交给 XML 分词。
// 只在读到真实的开始标签后跳过内容，既不执行脚本，也不从脚本生成公告。
var rawEnd = map[string]*regexp.Regexp{
	"script": regexp.MustCompile(`(?i)</script[\t\r\n\f ]*>`),
	"style":  regexp.MustCompile(`(?i)</style[\t\r\n\f ]*>`),
}

func noticeDecoder(b []byte) *xml.Decoder {
	d := xml.NewDecoder(bytes.NewReader(b))
	d.Strict = false
	d.Entity = xml.HTMLEntity
	return d
}

func bodyText(b []byte) (string, error) {
	d := noticeDecoder(b)
	inBody := false
	hidden := 0
	var buf strings.Builder
	for {
		tok, err := d.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", ErrFormat
		}
		switch v := tok.(type) {
		case xml.StartElement:
			name := strings.ToLower(v.Name.Local)
			if closeTag := rawEnd[name]; closeTag != nil {
				tail := b[d.InputOffset():]
				end := closeTag.FindIndex(tail)
				if end == nil {
					return "", ErrFormat
				}
				b = tail[end[1]:]
				d = noticeDecoder(b)
				continue
			}
			switch name {
			case "body":
				inBody = true
			case "template", "noscript":
				hidden++
			}
		case xml.EndElement:
			switch strings.ToLower(v.Name.Local) {
			case "body":
				inBody = false
			case "template", "noscript":
				if hidden == 0 {
					return "", ErrFormat
				}
				hidden--
			}
		case xml.CharData:
			if inBody && hidden == 0 {
				buf.Write(v)
			}
		}
	}
	if hidden != 0 {
		return "", ErrFormat
	}
	return strings.Join(strings.FieldsFunc(buf.String(), unicode.IsSpace), ""), nil
}

var (
	heading = regexp.MustCompile(`关于([0-9]{4})年(部分节假日|中秋节、国庆节)休市安排的通知时间：([0-9]{4}-[0-9]{2}-[0-9]{2})`)
	holiday = regexp.MustCompile(`^（[一二三四五六七]）(元旦|春节|清明节|劳动节|端午节|中秋节|国庆节)：`)
	civil   = regexp.MustCompile(`(?:([0-9]{4})年)?([0-9]{1,2})月([0-9]{1,2})日（(?:星期|周)([日一二三四五六])）`)
)

func (r *Result) notice(index int, b []byte, dates model.DateRange, published model.Date) error {
	body, err := bodyText(b)
	if err != nil {
		return err
	}
	before, after, ok := strings.Cut(body, "一、休市安排")
	if !ok || !strings.Contains(before, "各市场参与人：") {
		return ErrFormat
	}
	titles := heading.FindAllStringSubmatch(before, -1)
	if len(titles) != 1 {
		return ErrFormat
	}
	year := titles[0][1]
	if year != string(dates.Start[:4]) {
		return ErrMonth
	}
	if titles[0][3] != string(published) {
		return model.ErrInvalidTime
	}
	section, tail, ok := strings.Cut(after, "二、清算交收")
	if !ok || !strings.HasSuffix(section, "。") {
		return ErrFormat
	}
	publication, _ := time.Parse(time.DateOnly, string(published))
	signature := fmt.Sprintf("深圳证券交易所%d年%d月%d日", publication.Year(), publication.Month(), publication.Day())
	if !strings.Contains(tail, signature) {
		return ErrFormat
	}
	for i, text := range strings.Split(strings.TrimSuffix(section, "。"), "。") {
		if i >= 32 {
			return ErrLimit
		}
		base := Row{File: index, Number: i + 1, Raw: text + "。"}
		if err := r.clause(base, dates, year, text); err != nil {
			r.Rows = append(r.Rows, base)
			return &Location{File: index, Number: i + 1, Field: "clause", cause: err}
		}
	}
	return nil
}

// “起照常开市”只证明明示的复市日，不能自动填补其后的日期。
func (r *Result) clause(base Row, dates model.DateRange, year, text string) error {
	if strings.Contains(text, "@") {
		return ErrFormat
	}
	if label := holiday.FindStringSubmatch(text); label != nil {
		base.Reason = label[1]
		text = strings.TrimPrefix(text, label[0])
	}
	matches := civil.FindAllStringSubmatch(text, 4)
	var ds []model.Date
	for i, parts := range matches {
		y := parts[1]
		if y == "" {
			y = year
		}
		month, _ := strconv.Atoi(parts[2])
		day, _ := strconv.Atoi(parts[3])
		if y != year {
			// 元旦休市可从上年十二月开始。两端都须明示年份，不能靠月份倒序推年。
			target, _ := strconv.Atoi(year)
			start, _ := strconv.Atoi(y)
			if base.Reason != "元旦" || i != 0 || start < 1 || start != target-1 || month != 12 ||
				len(matches) != 3 || matches[1][1] != year || (matches[1][2] != "1" && matches[1][2] != "01") {
				return model.ErrInvalidTime
			}
		}
		d := fmt.Sprintf("%s-%02d-%02d", y, month, day)
		when, err := time.Parse(time.DateOnly, d)
		if err != nil || string([]rune("日一二三四五六")[when.Weekday()]) != parts[4] {
			return model.ErrInvalidTime
		}
		ds = append(ds, model.Date(d))
	}
	emit := func(date model.Date, flag string, status calendar.Status) {
		if dates.Contains(date) {
			v := base
			v.Date, v.Flag, v.Status = date, flag, status
			r.Rows = append(r.Rows, v)
		}
	}
	switch civil.ReplaceAllString(text, "@") {
	case "@至@休市，@起照常开市", "@休市，@起照常开市":
		if len(ds) != 2 && len(ds) != 3 {
			return ErrFormat
		}
		start, end, resume := ds[0], ds[len(ds)-2], ds[len(ds)-1]
		if start > end || resume <= end {
			return model.ErrInvalidTime
		}
		for day := start; ; day, _ = day.AddDays(1) {
			emit(day, "休市", calendar.Holiday)
			if day == end {
				break
			}
		}
		base.Reason = ""
		emit(resume, "起照常开市", calendar.Open)
	case "另外，@为周末休市", "另外，@、@为周末休市":
		if len(ds) != 1 && len(ds) != 2 {
			return ErrFormat
		}
		for _, d := range ds {
			emit(d, "周末休市", calendar.Weekend)
		}
	default:
		return ErrFormat
	}
	return nil
}

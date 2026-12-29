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

	"github.com/SisyphusSQ/guanchao-go/calendar"
	"github.com/SisyphusSQ/guanchao-go/model"
)

// 只解释 HTML 中的正式通知正文。没有页面执行、外部实体或网络加载。
// 允许常见 HTML 省略闭合标签，无法分离正文或结构异常时拒绝文件。
func bodyText(b []byte) (string, error) {
	d := xml.NewDecoder(bytes.NewReader(b))
	d.Strict = false
	d.AutoClose = xml.HTMLAutoClose
	d.Entity = xml.HTMLEntity
	inBody := false
	var buf strings.Builder
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", ErrFormat
		}
		switch v := tok.(type) {
		case xml.StartElement:
			switch strings.ToLower(v.Name.Local) {
			case "body":
				inBody = true
			case "script", "style", "template", "noscript":
				if err := d.Skip(); err != nil {
					return "", ErrFormat
				}
			}
		case xml.EndElement:
			if strings.EqualFold(v.Name.Local, "body") {
				inBody = false
			}
		case xml.CharData:
			if inBody {
				buf.Write(v)
			}
		}
	}
	return strings.Join(strings.FieldsFunc(buf.String(), unicode.IsSpace), ""), nil
}

var (
	heading = regexp.MustCompile(`关于([0-9]{4})年(部分节假日|中秋节、国庆节)休市安排的通知时间：([0-9]{4}-[0-9]{2}-[0-9]{2})`)
	holiday = regexp.MustCompile(`^（[一二三四五六七]）(元旦|春节|清明节|劳动节|端午节|中秋节|国庆节)：`)
	civil   = regexp.MustCompile(`([0-9]{1,2})月([0-9]{1,2})日（(?:星期|周)([日一二三四五六])）`)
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
	var ds []model.Date
	for _, parts := range civil.FindAllStringSubmatch(text, 4) {
		month, _ := strconv.Atoi(parts[1])
		day, _ := strconv.Atoi(parts[2])
		d := fmt.Sprintf("%s-%02d-%02d", year, month, day)
		when, err := time.Parse(time.DateOnly, d)
		if err != nil || string([]rune("日一二三四五六")[when.Weekday()]) != parts[3] {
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

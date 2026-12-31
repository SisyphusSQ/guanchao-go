package macro

import (
	"context"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Plan 是 iCalendar 单次事件的一版通知。Notice.Reference 是 UID；Sequence 是原始
// SEQUENCE（省略时为零），不能代替通知可见时间或实际统计数据的版本。
type Plan struct {
	Notice
	Sequence int32
}

// ReadICalendar 读取一份有权使用的发布计划，按原始 UID 返回。zone 为发布地 IANA 时区；
// known 是调用方能证明此快照已公开的时间，不能用文件生成时间或预定发布时间代替。
// 仅支持 UTF-8 的单个 VCALENDAR 及非重复 VEVENT。遇到无法还原的计划整份拒绝，
// 不能把快照中消失的 UID 当成取消。输入上限 8 MiB，调用方负责关闭。
func ReadICalendar(ctx context.Context, r io.Reader, zone string, known model.Publication) (map[string]Plan, error) {
	return readICalendar(ctx, r, zone, known, nil)
}

// NamedPlan 保留原始 UID 和计划，Summary 是展开折行并按 iCalendar TEXT 解码的标题。
// 未列标题时为空。只提供名称，不读附件、链接或说明正文。
type NamedPlan struct {
	Plan
	Summary string
}

// ReadNamedICalendar 沿用 ReadICalendar 的限制，另读取无参数的 SUMMARY。
// 日历头若列明 TZID 或 X-WR-TIMEZONE，必须与调用者指定的发布地时区相符。
func ReadNamedICalendar(ctx context.Context, r io.Reader, zone string, known model.Publication) (map[string]NamedPlan, error) {
	titles := make(map[string]string)
	plans, err := readICalendar(ctx, r, zone, known, titles)
	if err != nil {
		return nil, err
	}
	out := make(map[string]NamedPlan, len(plans))
	for uid, p := range plans {
		out[uid] = NamedPlan{Plan: p, Summary: titles[uid]}
	}
	return out, nil
}

func readICalendar(ctx context.Context, r io.Reader, zone string, known model.Publication, titles map[string]string) (map[string]Plan, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r == nil {
		return nil, model.ErrInvalidRequest
	}
	if err := checkPublication(known, ""); err != nil {
		return nil, err
	}
	if _, err := model.DateAt(time.Now(), zone); err != nil {
		return nil, err
	}
	const maxBytes = 8 << 20
	raw, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxBytes {
		return nil, model.ErrNotCovered
	}
	// RFC 5545 按字节展开折行后再校验 UTF-8。
	text := strings.NewReplacer("\r\n ", "", "\r\n\t", "", "\r\n", "\n", "\n ", "", "\n\t", "").Replace(string(raw))
	if !utf8.ValidString(text) || strings.ContainsAny(text, "\r\x00") {
		return nil, model.ErrParse
	}
	body, ok := strings.CutPrefix(strings.TrimSuffix(text, "\n"), "BEGIN:VCALENDAR\n")
	if !ok {
		return nil, model.ErrParse
	}
	body, ok = strings.CutSuffix(body, "\nEND:VCALENDAR")
	if !ok {
		return nil, model.ErrParse
	}
	plans := map[string]Plan{}
	var event map[string]property
	version := false
	for line := range strings.SplitSeq(body, "\n") {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		header, value, ok := strings.Cut(line, ":")
		if !ok {
			return nil, model.ErrParse
		}
		name, params, _ := strings.Cut(header, ";")
		name = strings.ToUpper(name)
		if event == nil {
			switch name {
			case "BEGIN":
				if !strings.EqualFold(value, "VEVENT") {
					return nil, model.ErrUnsupported
				}
				event = map[string]property{}
			case "END":
				return nil, model.ErrParse
			case "VERSION":
				if version || value != "2.0" {
					return nil, model.ErrProtocol
				}
				version = true
			case "TZID", "X-WR-TIMEZONE":
				if titles != nil && (params != "" || value != zone) {
					return nil, model.ErrProtocol
				}
			case "METHOD":
				if !strings.EqualFold(value, "PUBLISH") {
					return nil, model.ErrUnsupported
				}
			}
			continue
		}
		switch name {
		case "BEGIN", "RRULE", "RDATE", "EXDATE", "RECURRENCE-ID":
			return nil, model.ErrUnsupported
		case "END":
			if !strings.EqualFold(value, "VEVENT") {
				return nil, model.ErrParse
			}
			plan, err := readPlan(event, zone, known)
			if err != nil {
				return nil, err
			}
			if _, duplicate := plans[plan.Reference]; duplicate {
				return nil, model.ErrVersionConflict
			}
			plans[plan.Reference] = plan
			if titles != nil {
				titles[plan.Reference] = unescapeText.Replace(event["SUMMARY"].value)
			}
			event = nil
		case "SUMMARY":
			if titles == nil {
				continue
			}
			if params != "" {
				return nil, model.ErrUnsupported
			}
			if _, dup := event[name]; dup {
				return nil, model.ErrParse
			}
			event[name] = property{value: value}
		case "UID", "DTSTART", "STATUS", "SEQUENCE":
			if _, dup := event[name]; dup || value == "" {
				return nil, model.ErrParse
			}
			if name != "DTSTART" && params != "" {
				return nil, model.ErrUnsupported
			}
			event[name] = property{params, value}
		}
	}
	if !version || event != nil {
		return nil, model.ErrParse
	}
	if len(plans) == 0 {
		return nil, model.ErrNotCovered
	}
	return plans, nil
}

var unescapeText = strings.NewReplacer("\\\\", "\\", "\\n", "\n", "\\N", "\n", "\\,", ",", "\\;", ";")

type property struct{ params, value string }

func readPlan(fields map[string]property, zone string, known model.Publication) (Plan, error) {
	var p Plan
	p.Reference = fields["UID"].value
	if strings.TrimSpace(p.Reference) == "" {
		return Plan{}, ErrEvent
	}
	p.Known = copyPublication(known)
	if raw := fields["SEQUENCE"].value; raw != "" {
		seq, err := strconv.ParseInt(raw, 10, 32)
		if err != nil || seq < 0 {
			return Plan{}, model.ErrParse
		}
		p.Sequence = int32(seq)
	}
	switch strings.ToUpper(fields["STATUS"].value) {
	case "", "CONFIRMED":
		p.Status = Scheduled
	case "CANCELLED":
		p.Status = Canceled
	default:
		return Plan{}, model.ErrUnsupported
	}
	if start, ok := fields["DTSTART"]; ok {
		planned, err := start.planned(zone)
		if err != nil {
			return Plan{}, err
		}
		p.Planned = planned
	} else if p.Status != Canceled {
		return Plan{}, ErrEvent
	}
	return p, nil
}

func (v property) planned(zone string) (model.Publication, error) {
	if strings.EqualFold(v.params, "VALUE=DATE") {
		d, err := time.Parse("20060102", v.value)
		if err != nil || d.Year() == 0 {
			return model.Publication{}, model.ErrInvalidTime
		}
		return model.Publication{Day: model.Date(d.Format(time.DateOnly)), Zone: zone}, nil
	}
	const stamp = "20060102T150405"
	var t time.Time
	var err error
	switch {
	case v.params == "" || strings.EqualFold(v.params, "VALUE=DATE-TIME"):
		if !strings.HasSuffix(v.value, "Z") {
			return model.Publication{}, model.ErrUnsupported
		}
		t, err = time.Parse(stamp+"Z", v.value)
	case v.params == "TZID="+zone:
		loc, e := time.LoadLocation(zone)
		if e != nil {
			return model.Publication{}, model.ErrInvalidTime
		}
		t, err = time.ParseInLocation(stamp, v.value, loc)
		if err == nil && t.Format(stamp) != v.value {
			return model.Publication{}, model.ErrInvalidTime
		}
		// 夏令时回拨时，要求改用无歧义的 UTC 表示。
		start, end := t.ZoneBounds()
		_, offset := t.Zone()
		for _, edge := range []time.Time{start.Add(-time.Second), end} {
			_, other := edge.Zone()
			if other != offset && t.Add(time.Duration(offset-other)*time.Second).Format(stamp) == v.value {
				return model.Publication{}, model.ErrTimeUncertain
			}
		}
	default:
		return model.Publication{}, model.ErrUnsupported
	}
	if err != nil || t.Nanosecond() != 0 {
		return model.Publication{}, model.ErrInvalidTime
	}
	at, err := model.ParseInstant(t.Format(time.RFC3339))
	if err != nil {
		return model.Publication{}, err
	}
	return model.Publication{At: &at}, nil
}

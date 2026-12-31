package fed

import (
	"bytes"
	"context"
	"encoding/xml"
	"io"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// 只映射索引字段，不读取 description、正文或扩展字段。
type item struct {
	XMLName  xml.Name
	GUID     []field `xml:"guid"`
	Title    []field `xml:"title"`
	Link     []field `xml:"link"`
	Category []field `xml:"category"`
	PubDate  []field `xml:"pubDate"`
}

type field struct {
	XMLName  xml.Name
	Text     string     `xml:",chardata"`
	Children []struct{} `xml:",any"`
}

func scalar(fields []field) string {
	if len(fields) != 1 || fields[0].XMLName.Space != "" || len(fields[0].Children) != 0 {
		return ""
	}
	return strings.TrimSpace(fields[0].Text)
}

func parse(body []byte) ([]item, error) {
	var rss struct {
		XMLName  xml.Name `xml:"rss"`
		Channels []struct {
			XMLName xml.Name
			Items   []item `xml:"item"`
		} `xml:"channel"`
	}
	d := xml.NewDecoder(bytes.NewReader(body))
	if err := d.Decode(&rss); err != nil {
		return nil, model.ErrParse
	}
	if rss.XMLName.Space != "" || len(rss.Channels) != 1 || rss.Channels[0].XMLName.Space != "" {
		return nil, model.ErrProtocol
	}
	// Decode 在第一个根元素闭合时停止，不能把拼接的另一份订阅静默丢掉。
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return rss.Channels[0].Items, nil
		}
		if err != nil {
			return nil, model.ErrParse
		}
		switch t := tok.(type) {
		case xml.Comment, xml.ProcInst:
		case xml.CharData:
			if len(bytes.TrimSpace(t)) != 0 {
				return nil, model.ErrParse
			}
		default:
			return nil, model.ErrProtocol
		}
	}
}

func publicLink(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host == "www.federalreserve.gov" &&
		u.User == nil && u.Path != "" && u.RawQuery == "" && u.Fragment == ""
}

func (row item) release(received time.Time) (Release, error) {
	v := Release{GUID: scalar(row.GUID), Title: scalar(row.Title), Link: scalar(row.Link), Category: scalar(row.Category), PubDate: scalar(row.PubDate)}
	if row.XMLName.Space != "" || v.GUID == "" || v.Title == "" || v.Category == "" || !publicLink(v.Link) ||
		strings.Contains(v.GUID, "?") || strings.Contains(v.GUID, "://") && strings.ContainsAny(v.GUID, "@#") {
		return Release{}, model.ErrData
	}
	// 固定 GMT，不能把未识别的时区缩写按零偏移解释。
	t, err := time.Parse("Mon, _2 Jan 2006 15:04:05 GMT", v.PubDate)
	if err != nil || t.After(received) || t.Nanosecond() != 0 {
		return Release{}, model.ErrInvalidTime
	}
	v.Published, err = model.ParseInstant(t.Format(time.RFC3339))
	return v, err
}

func decode(ctx context.Context, body []byte, r *model.Result[Release]) error {
	rows, err := parse(body)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		r.Completeness = model.NotCovered
		return nil
	}
	counts := make(map[string]int, len(rows))
	for _, row := range rows {
		counts[scalar(row.GUID)]++
	}
	for i, row := range rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		v, err := row.release(r.Meta.Collected.Time())
		if err == nil && counts[v.GUID] != 1 {
			err = gc.ErrKeyConflict
		}
		if err != nil {
			r.Failures = append(r.Failures, model.Failure{Object: "item." + strconv.Itoa(i+1), Coverage: r.Meta.Coverage, Err: model.NewError(model.ErrData, err)})
			continue
		}
		r.Records = append(r.Records, model.Record[Release]{Value: v})
	}
	slices.SortFunc(r.Records, func(a, b model.Record[Release]) int {
		if d := a.Value.Published.Time().Compare(b.Value.Published.Time()); d != 0 {
			return d
		}
		return strings.Compare(a.Value.GUID, b.Value.GUID)
	})
	switch {
	case len(r.Failures) == 0:
		r.Completeness = model.Complete
	case len(r.Records) > 0:
		r.Completeness = model.Partial
	default:
		r.Completeness = model.Failed
	}
	return nil
}

package sfc

import (
	"bytes"
	"context"
	"encoding/xml"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// 关键字段不能由同名扩展、重复标签或嵌套元素拼成。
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

type item struct {
	XMLName xml.Name
	GUID    []field `xml:"guid"`
	Link    []field `xml:"link"`
	Title   []field `xml:"title"`
	PubDate []field `xml:"pubDate"`
}

type channel struct {
	XMLName  xml.Name
	Language []field `xml:"language"`
	Links    []field `xml:"link"`
	Items    []item  `xml:"item"`
}

func parse(body []byte) ([]item, error) {
	d := xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(body, []byte("\xef\xbb\xbf"))))
	var rss struct {
		Channels []channel `xml:"channel"`
	}
	found := false
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, model.ErrParse
		}
		switch v := tok.(type) {
		case xml.StartElement:
			if found || v.Name != (xml.Name{Local: "rss"}) {
				return nil, model.ErrProtocol
			}
			if d.DecodeElement(&rss, &v) != nil {
				return nil, model.ErrParse
			}
			found = true
		case xml.CharData:
			if len(bytes.TrimSpace(v)) != 0 {
				return nil, model.ErrParse
			}
		case xml.Directive:
			return nil, model.ErrProtocol
		}
	}
	if len(rss.Channels) != 1 {
		return nil, model.ErrProtocol
	}
	c := rss.Channels[0]
	// RSS 栏目地址与 atom:link 同名，后者不能替代栏目身份。
	links := slices.DeleteFunc(c.Links, func(f field) bool { return f.XMLName.Space != "" })
	if c.XMLName.Space != "" || scalar(c.Language) != "TC" || scalar(links) != feed {
		return nil, model.ErrProtocol
	}
	return c.Items, nil
}

// 通函 URL 只作为原始编号的独立回显，不跟随，不接受临时参数。
var circularLink = regexp.MustCompile(`^https://apps\.sfc\.hk/edistributionWeb/gateway/TC/circular/(?:[A-Za-z0-9_-]+/)*doc\?refNo=([A-Za-z0-9_-]+)$`)

func reported(raw string) (model.Instant, error) {
	for _, layout := range []string{time.RFC1123Z, "Mon, 2 Jan 2006 15:04:05 -0700"} {
		at, err := time.Parse(layout, raw)
		if err == nil && at.Format(layout) == raw && !strings.HasSuffix(raw, "-0000") {
			return model.ParseInstant(at.Format(time.RFC3339))
		}
	}
	return model.Instant{}, model.ErrInvalidTime
}

const authority = "證券及期貨事務監察委員會"

func (row item) circular(count int, received time.Time) (Circular, error) {
	if row.XMLName.Space != "" {
		return Circular{}, model.ErrData
	}
	v := Circular{Authority: authority, Category: "通函", Copyright: Copyright,
		Reference: scalar(row.GUID), Title: scalar(row.Title), Link: scalar(row.Link), PubDate: scalar(row.PubDate), Count: count}
	var err error
	v.Published, err = v.publication(received)
	return v, err
}

func (v Circular) publication(received time.Time) (model.Instant, error) {
	link := circularLink.FindStringSubmatch(v.Link)
	if v.Authority != authority || v.Category != "通函" || v.Copyright != Copyright || v.Title == "" || v.Reference == "" || link == nil {
		return model.Instant{}, model.ErrData
	}
	if link[1] != v.Reference {
		return model.Instant{}, gc.ErrKeyConflict
	}
	at, err := reported(v.PubDate)
	if err != nil || at.Time().After(received) {
		return model.Instant{}, model.ErrInvalidTime
	}
	return at, nil
}

func compare(a, b Circular) int {
	if d := a.Published.Time().Compare(b.Published.Time()); d != 0 {
		return d
	}
	return strings.Compare(a.Reference, b.Reference)
}

func decode(ctx context.Context, rows []item, out *model.Result[Circular]) error {
	if len(rows) == 0 {
		out.Completeness = model.NotCovered
		return nil
	}
	counts := map[string]int{}
	for _, row := range rows {
		counts[scalar(row.GUID)]++
	}
	for i, row := range rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		v, err := row.circular(len(rows), out.Meta.Collected.Time())
		if err == nil && counts[v.Reference] != 1 {
			err = gc.ErrKeyConflict
		}
		if err != nil {
			out.Failures = append(out.Failures, model.Failure{Object: "item." + strconv.Itoa(i+1), Coverage: out.Meta.Coverage, Err: model.NewError(model.ErrData, err)})
			continue
		}
		out.Records = append(out.Records, model.Record[Circular]{Value: v})
	}
	slices.SortFunc(out.Records, func(a, b model.Record[Circular]) int { return compare(a.Value, b.Value) })
	switch {
	case len(out.Failures) == 0:
		out.Completeness = model.Complete
	case len(out.Records) > 0:
		out.Completeness = model.Partial
	default:
		out.Completeness = model.Failed
	}
	return nil
}

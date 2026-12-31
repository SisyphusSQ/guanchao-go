package treasury

import (
	"context"
	"encoding/xml"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/rate"
)

const dataNS = "http://schemas.microsoft.com/ado/2007/08/dataservices"

type field struct {
	XMLName xml.Name
	Type    string    `xml:"http://schemas.microsoft.com/ado/2007/08/dataservices/metadata type,attr"`
	Null    bool      `xml:"http://schemas.microsoft.com/ado/2007/08/dataservices/metadata null,attr"`
	Value   string    `xml:",chardata"`
	Child   *struct{} `xml:",any"`
}

func (f field) scalar(t string) bool {
	return f.Child == nil && (f.Type == "" || f.Type == t)
}

type entry struct {
	Updated *model.Instant `xml:"http://www.w3.org/2005/Atom updated"`
	Content struct {
		Properties []struct {
			Fields []field `xml:",any"`
		} `xml:"http://schemas.microsoft.com/ado/2007/08/dataservices/metadata properties"`
	} `xml:"http://www.w3.org/2005/Atom content"`
}
type feed struct {
	XMLName xml.Name       `xml:"http://www.w3.org/2005/Atom feed"`
	Title   string         `xml:"http://www.w3.org/2005/Atom title"`
	Updated *model.Instant `xml:"http://www.w3.org/2005/Atom updated"`
	Links   []struct {
		Rel string `xml:"rel,attr"`
	} `xml:"http://www.w3.org/2005/Atom link"`
	Entries []entry `xml:"http://www.w3.org/2005/Atom entry"`
}

type curveDay struct {
	conflict bool
	updated  *model.Instant
	fields   map[string]field
}

func (e entry) decode() (model.Date, curveDay, error) {
	if len(e.Content.Properties) != 1 {
		return "", curveDay{}, model.ErrProtocol
	}
	row := curveDay{updated: e.Updated, fields: make(map[string]field)}
	for _, v := range e.Content.Properties[0].Fields {
		if v.XMLName.Space != dataNS {
			return "", curveDay{}, model.ErrProtocol
		}
		if _, dup := row.fields[v.XMLName.Local]; dup {
			return "", curveDay{}, model.NewError(model.ErrData, guanchao.ErrKeyConflict)
		}
		row.fields[v.XMLName.Local] = v
	}
	// NEW_DATE 的零点是 OData 日期载体，不能作为定盘或公开时间。
	raw := row.fields["NEW_DATE"]
	date, ok := strings.CutSuffix(raw.Value, "T00:00:00")
	if !raw.scalar("Edm.DateTime") || raw.Null || !ok {
		return "", curveDay{}, model.ErrProtocol
	}
	day, err := model.ParseDate(date)
	if err != nil {
		return "", curveDay{}, model.ErrData
	}
	return day, row, nil
}

func (p product) decode(ctx context.Context, body []byte, q Query, page *guanchao.Page[Observation]) error {
	var data feed
	if err := xml.Unmarshal(body, &data); err != nil {
		return model.ErrParse
	}
	if data.Title != p.title {
		return model.ErrProtocol
	}
	for _, l := range data.Links {
		if l.Rel == "next" {
			page.Info.Truncated = true
		}
	}
	days := map[model.Date]curveDay{}
	for _, e := range data.Entries {
		date, row, err := e.decode()
		if err != nil {
			return err
		}
		if date[:7] != q.Dates[0][:7] {
			return model.ErrProtocol
		}
		if _, dup := days[date]; dup {
			row.conflict = true
		}
		days[date] = row
	}
	out := &page.Result
	for _, d := range q.Dates {
		if err := ctx.Err(); err != nil {
			return err
		}
		row := days[d]
		for _, t := range q.Tenors {
			meta := out.Meta
			meta.Coverage.Dates = &model.DateRange{Start: d, End: d}
			name := p.fields[t]
			v, failure := row.read(name)
			if failure != nil {
				out.Failures = append(out.Failures, model.Failure{Object: name, Coverage: meta.Coverage, Err: failure})
				continue
			}
			point := Observation{Curve: p.curve, Date: d, Zone: "America/New_York", Currency: model.CurrencyUSD, Tenor: t, Field: name,
				Raw: row.fields[name].Value, Yield: v, FeedUpdated: data.Updated, EntryUpdated: row.updated}
			out.Records = append(out.Records, model.Record[Observation]{Value: point, Meta: &meta})
		}
	}
	out.Completeness = model.Complete
	if len(out.Failures) > 0 {
		out.Completeness = model.Partial
		if len(out.Records) == 0 {
			out.Completeness = model.Failed
			if page.Info.Truncated {
				out.Failures = append(out.Failures, model.Failure{Coverage: out.Meta.Coverage, Err: model.NewError(model.ErrNotCovered, guanchao.ErrTruncated)})
			}
		}
	}
	return nil
}

func (row curveDay) read(name string) (model.Value, *model.QueryError) {
	if row.conflict {
		return model.Value{}, model.NewError(model.ErrData, guanchao.ErrKeyConflict)
	}
	if row.fields == nil {
		return model.Value{}, model.NewError(model.ErrNotCovered, rate.ErrGap)
	}
	v, ok := row.fields[name]
	if !ok {
		return model.Value{}, model.NewError(model.ErrNotCovered, rate.ErrTenor)
	}
	if !v.scalar("Edm.Double") {
		return model.Value{}, model.NewError(model.ErrProtocol, nil)
	}
	if v.Null && strings.TrimSpace(v.Value) != "" {
		return model.Value{}, model.NewError(model.ErrData, nil)
	}
	value, err := model.ParseValue(v.Value, model.UnitPercent, "", "N/A")
	if err != nil {
		return model.Value{}, model.NewError(model.ErrParse, err)
	}
	if value.Number == nil {
		return model.Value{}, model.NewError(model.ErrNotCovered, rate.ErrGap)
	}
	return value, nil
}

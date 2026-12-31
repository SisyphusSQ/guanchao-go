package ecb

import (
	"context"
	"encoding/xml"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/fx"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

type envelope struct {
	XMLName xml.Name `xml:"http://www.gesmes.org/xml/2002-08-01 Envelope"`
	Subject string   `xml:"http://www.gesmes.org/xml/2002-08-01 subject"`
	Sender  struct {
		Name string `xml:"http://www.gesmes.org/xml/2002-08-01 name"`
	} `xml:"http://www.gesmes.org/xml/2002-08-01 Sender"`
	Tables []struct {
		Days []struct {
			Date  string `xml:"time,attr"`
			Rates []struct {
				Currency model.Currency `xml:"currency,attr"`
				Rate     string         `xml:"rate,attr"`
			} `xml:"http://www.ecb.int/vocabulary/2002-08-01/eurofxref Cube"`
		} `xml:"http://www.ecb.int/vocabulary/2002-08-01/eurofxref Cube"`
	} `xml:"http://www.ecb.int/vocabulary/2002-08-01/eurofxref Cube"`
}

type cell struct {
	value model.Decimal
	err   *model.QueryError
}

func decode(ctx context.Context, q Query, raw []byte, out *model.Result[Observation]) error {
	var doc envelope
	if err := xml.Unmarshal(raw, &doc); err != nil {
		return model.ErrParse
	}
	if doc.Subject != "Reference rates" || doc.Sender.Name != "European Central Bank" || len(doc.Tables) != 1 {
		return model.ErrProtocol
	}
	var latest model.Date
	table := map[model.Date]map[model.Currency]cell{}
	for _, row := range doc.Tables[0].Days {
		if err := ctx.Err(); err != nil {
			return err
		}
		d, err := model.ParseDate(row.Date)
		if err != nil {
			return model.ErrData
		}
		latest = max(latest, d)
		rates := table[d]
		if rates == nil {
			rates = map[model.Currency]cell{}
			table[d] = rates
		}
		for _, v := range row.Rates {
			if v.Currency.Validate() != nil || v.Currency == Base {
				return model.ErrProtocol
			}
			val, err := model.ParseDecimal(v.Rate)
			entry := cell{value: val}
			if err != nil {
				entry.err = model.NewError(model.ErrParse, err)
			} else if val.Sign() <= 0 {
				entry.err = model.NewError(model.ErrData, fx.ErrPrice)
			}
			if old, dup := rates[v.Currency]; dup && (old.err != nil || entry.err != nil || old.value != val) {
				entry.err = model.NewError(model.ErrData, guanchao.ErrKeyConflict)
			}
			rates[v.Currency] = entry
		}
	}
	if len(table) == 0 {
		out.Completeness = model.NotCovered
		return nil
	}
	dates := q.Dates
	if q.Latest {
		dates = []model.Date{latest}
	}
	for _, d := range dates {
		if err := ctx.Err(); err != nil {
			return err
		}
		rates := table[d]
		for _, currency := range q.Counters {
			meta := out.Meta
			meta.Coverage.Dates = &model.DateRange{Start: d, End: d}
			entry, ok := rates[currency]
			if !ok {
				entry.err = model.NewError(model.ErrNotCovered, nil)
				if rates == nil {
					entry.err = model.NewError(model.ErrNotCovered, fx.ErrDate)
				}
			}
			if entry.err != nil {
				out.Failures = append(out.Failures, model.Failure{Object: "EUR." + string(currency), Coverage: meta.Coverage, Err: entry.err})
				continue
			}
			value := Observation{Date: d, Zone: zone, Publisher: doc.Sender.Name, Subject: doc.Subject, Reference: fx.Reference{
				Pair: fx.Pair{Base: Base, Counter: currency}, Quantity: model.DecimalFromInt(1), Rate: entry.value,
			}}
			out.Records = append(out.Records, model.Record[Observation]{Value: value, Meta: &meta})
		}
	}
	out.Completeness = model.Complete
	if len(out.Failures) > 0 {
		out.Completeness = model.Partial
		if len(out.Records) == 0 {
			out.Completeness = model.Failed
		}
	}
	return nil
}

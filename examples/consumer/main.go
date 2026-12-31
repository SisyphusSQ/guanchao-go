// 本地构造两只证券的合成查询结果，演示跨模块 JSON 往返和局部失败处理。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

type observation struct {
	Instrument model.InstrumentID `json:"instrument"`
	Day        model.Date         `json:"day"`
	Amount     model.Conversion   `json:"amount"`
	Turnover   model.Value        `json:"turnover"`
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	id, err := guanchao.NewInstrumentID(model.MarketCN, model.VenueXSHE, model.AssetStock, "000001")
	if err != nil {
		return err
	}
	denied, err := guanchao.NewInstrumentID(model.MarketCN, model.VenueXSHG, model.AssetStock, "600000")
	if err != nil {
		return err
	}
	at, err := model.ParseInstant("2024-04-01T16:30:00.120+08:00")
	if err != nil {
		return err
	}
	amount, err := model.ParseValue("0.00", model.UnitTenThousand, model.CurrencyCNY)
	if err != nil {
		return err
	}
	money, err := amount.Convert(model.UnitCurrency, nil)
	if err != nil {
		return err
	}
	missing, err := model.ParseValue("--", model.UnitPercent, "", "--")
	if err != nil {
		return err
	}

	day := model.Date("2024-04-01")
	scope := model.Coverage{Market: id.Market, Dates: &model.DateRange{Start: day, End: day}}
	meta := model.Provenance{
		Source: "example-local", Method: model.MethodCustom, Coverage: scope,
		Precision: model.PrecisionDate, Collected: &at, Origin: model.OriginRaw,
	}
	original := errors.New("access denied by example source")
	batch := model.Result[observation]{
		Meta: meta, Completeness: model.Partial,
		Records: []model.Record[observation]{
			{Value: observation{Instrument: id, Day: day, Amount: money, Turnover: missing}},
		},
		Failures: []model.Failure{
			{Instrument: &denied, Coverage: scope, Err: model.NewError(model.ErrUnauthorized, original)},
		},
	}
	wrapped := fmt.Errorf("batch: %w", batch.Err())
	var queryErr *model.QueryError
	if !errors.Is(wrapped, original) || !errors.As(wrapped, &queryErr) || queryErr.Kind != model.ErrUnauthorized {
		return errors.New("lost original failure")
	}

	data, err := json.Marshal(batch)
	if err != nil {
		return err
	}
	var decoded model.Result[observation]
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	err = decoded.Err()
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrUnauthorized) ||
		len(decoded.Records) != 1 || len(decoded.Failures) != 1 {
		return errors.New("lost partial result")
	}
	row, failure := decoded.Records[0].Value, decoded.Failures[0]
	if err := row.Amount.Validate(); err != nil {
		return err
	}
	if row.Instrument != id || row.Day != day || decoded.Meta.Collected == nil ||
		decoded.Meta.Collected.String() != at.String() || failure.Instrument == nil ||
		*failure.Instrument != denied || failure.Coverage.Dates == nil || *failure.Coverage.Dates != *scope.Dates {
		return errors.New("lost identity, time or coverage")
	}
	if row.Amount.Source.Number == nil || row.Amount.Source.Number.String() != "0.00" ||
		row.Amount.Normalized.Unit != model.UnitCurrency || row.Amount.Normalized.Number == nil ||
		row.Amount.Normalized.Number.Sign() != 0 || row.Turnover.Number != nil ||
		row.Turnover.Missing != model.MissingPlaceholder {
		return errors.New("lost original units, numeric zero or missing state")
	}
	fmt.Println(row.Instrument.Market, row.Instrument.Venue, row.Instrument.Asset, row.Instrument.Code)
	fmt.Println(decoded.Completeness, failure.Instrument.Code, failure.Err)

	empty := model.Result[observation]{Meta: meta, Completeness: model.Complete}
	uncovered := model.Result[observation]{Meta: meta, Completeness: model.NotCovered}
	if !empty.Empty() || empty.Err() != nil || uncovered.Empty() || !errors.Is(uncovered.Err(), model.ErrNotCovered) {
		return errors.New("empty and uncovered results confused")
	}
	fmt.Println("empty", empty.Empty(), uncovered.Err())

	for _, cause := range []error{context.Canceled, context.DeadlineExceeded} {
		kind := model.ErrCanceled
		if cause == context.DeadlineExceeded {
			kind = model.ErrTimeout
		}
		err := model.NewError(model.ErrTransport, fmt.Errorf("read: %w", cause))
		if !errors.Is(err, cause) || !errors.Is(err, kind) {
			return errors.New("lost context cause")
		}
		fmt.Println(kind)
	}
	return nil
}

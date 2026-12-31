package model_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func batchMeta() model.Provenance {
	return model.Provenance{
		Source: "local-fixture", Method: model.MethodFile, Precision: model.PrecisionDate, Origin: model.OriginRaw,
		Coverage: model.Coverage{Market: "CN", Dates: &model.DateRange{Start: "2024-04-01", End: "2024-04-03"}},
	}
}

func TestResultStates(t *testing.T) {
	meta := batchMeta()
	denial := model.Failure{Coverage: meta.Coverage, Err: model.NewError(model.ErrUnauthorized, nil)}
	for _, tc := range []struct {
		name   string
		result model.Result[int]
		empty  bool
		want   error
	}{
		{"uninitialized", model.Result[int]{}, false, model.ErrInvalidResult},
		{"unknown status", model.Result[int]{Meta: meta}, false, model.ErrInvalidResult},
		{"empty", model.Result[int]{Meta: meta, Completeness: model.Complete}, true, nil},
		{"uncovered", model.Result[int]{Meta: meta, Completeness: model.NotCovered}, false, model.ErrNotCovered},
		{"denied", model.Result[int]{Meta: meta, Completeness: model.Failed, Failures: []model.Failure{denial}}, false, model.ErrUnauthorized},
		{"empty plus failed", model.Result[int]{Meta: meta, Completeness: model.Partial, Failures: []model.Failure{denial}}, false, model.ErrPartial},
		{"hidden failure", model.Result[int]{Meta: meta, Completeness: model.Complete, Failures: []model.Failure{denial}}, false, model.ErrInvalidResult},
		{"unexplained partial", model.Result[int]{Meta: meta, Completeness: model.Partial}, false, model.ErrInvalidResult},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.result.Err(); !errors.Is(err, tc.want) || tc.result.Empty() != tc.empty {
				t.Errorf("empty=%v error=%v", tc.result.Empty(), err)
			}
		})
	}
}

func TestResultRequiresExplicitEmptyArray(t *testing.T) {
	batch := model.Result[int]{Meta: batchMeta(), Completeness: model.Complete}
	data, err := json.Marshal(batch)
	if err != nil {
		t.Fatal(err)
	}
	var restored model.Result[int]
	if err := json.Unmarshal(data, &restored); err != nil || !restored.Empty() {
		t.Fatalf("valid empty array: %s, %v", data, err)
	}
	meta, err := json.Marshal(batch.Meta)
	if err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"", `,"records":null`} {
		input := fmt.Sprintf(`{"meta":%s,"completeness":"complete"%s}`, meta, suffix)
		if err := json.Unmarshal([]byte(input), &restored); !errors.Is(err, model.ErrInvalidResult) {
			t.Errorf("missing array %q: %v", suffix, err)
		}
	}
}

func TestResultRejectsSensitiveMetadata(t *testing.T) {
	const link = "https://example.invalid/resource?signature=private-example"
	meta := batchMeta()
	meta.Source = link
	for _, v := range []any{
		meta,
		model.Provenance{Source: "Bearer private-example", Method: model.MethodOnline, Coverage: meta.Coverage,
			Precision: model.PrecisionSecond, Origin: model.OriginRaw},
		model.Failure{
			Instrument: &model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: link},
			Coverage:   meta.Coverage, Err: model.NewError(model.ErrData, nil),
		},
		model.Failure{Object: link, Coverage: meta.Coverage, Err: model.NewError(model.ErrParse, nil)},
	} {
		data, err := json.Marshal(v)
		if !errors.Is(err, model.ErrInvalidResult) {
			t.Errorf("untrusted metadata accepted for %T", v)
		}
		output := fmt.Sprintf("%s %v %+v %#v %v", data, v, v, v, err)
		if strings.Contains(output, "private-example") {
			t.Errorf("sensitive field leaked for %T", v)
		}
	}
	valid := model.Failure{
		Instrument: &model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "Ab.C/2:Q"},
		Coverage:   meta.Coverage, Err: model.NewError(model.ErrData, nil),
	}
	if _, err := json.Marshal(valid); err != nil {
		t.Fatalf("legitimate code rejected: %v", err)
	}
}

func TestPartialResultWithNestedCauses(t *testing.T) {
	const private = "private-sample-body"
	cause := fmt.Errorf("https://example.invalid?token=%s: %w", private, context.DeadlineExceeded)
	first := &model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000001"}
	second := &model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: "index", Code: "000001"}
	meta := batchMeta()
	result := model.Result[int]{
		Meta: meta, Completeness: model.Partial, Records: []model.Record[int]{{Value: 42}},
		Failures: []model.Failure{
			{Instrument: first, Coverage: meta.Coverage, Err: model.NewError(model.ErrTransport, cause)},
			{Instrument: second, Coverage: meta.Coverage, Err: model.NewError(model.ErrQuota, model.ErrRateLimited)},
		},
	}
	if !errors.Is(result.Err(), cause) {
		t.Fatal("original cause unavailable")
	}
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var decoded model.Result[int]
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, batch := range []model.Result[int]{result, decoded} {
		if len(batch.Records) != 1 || batch.Records[0].Value != 42 || len(batch.Failures) != 2 ||
			*batch.Failures[0].Instrument != *first || *batch.Failures[1].Instrument != *second {
			t.Fatal("lost partial batch evidence")
		}
		wrapped := fmt.Errorf("query: %w", batch.Err())
		for _, target := range []error{model.ErrPartial, model.ErrTransport, model.ErrQuota, model.ErrRateLimited, model.ErrTimeout, context.DeadlineExceeded} {
			if !errors.Is(wrapped, target) {
				t.Errorf("missing category %v", target)
			}
		}
		var detail *model.QueryError
		if !errors.As(wrapped, &detail) || detail.Kind != model.ErrTransport {
			t.Fatal("typed failure unavailable")
		}
		output := fmt.Sprintf("%s %v %#v %#v %+v %#v", data, wrapped, batch.Err(), batch, detail, *detail)
		for e := error(detail); e != nil; e = errors.Unwrap(e) {
			output += e.Error()
		}
		if strings.Contains(output, private) || strings.Contains(output, "https://") {
			t.Fatal("error output exposed a sensitive cause")
		}
	}
}

func TestRecordProvenance(t *testing.T) {
	zero := time.Duration(0)
	start := time.Date(2024, 4, 1, 1, 30, 0, 0, time.UTC)
	override := model.Provenance{
		Source: "local-compute", Method: model.MethodCompute, Origin: model.OriginDerived,
		Coverage: model.Coverage{Market: "CN", Times: &model.TimeRange{Start: start, End: start.Add(time.Hour)}},
		Delay:    &zero, Precision: model.PrecisionMillisecond,
	}
	batch := model.Result[int]{
		Meta: batchMeta(), Completeness: model.Complete,
		Records: []model.Record[int]{{Value: 1}, {Value: 2, Meta: &override}},
	}
	data, err := json.Marshal(batch)
	if err != nil {
		t.Fatal(err)
	}
	var restored model.Result[int]
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	if restored.Empty() || restored.Meta.Delay != nil || restored.Records[0].Meta != nil {
		t.Fatal("unknown delay or inherited provenance changed")
	}
	got := restored.Records[1].Meta
	if got == nil || got.Delay == nil || *got.Delay != 0 || got.Origin != model.OriginDerived ||
		got.Precision != model.PrecisionMillisecond || !got.Coverage.Times.Start.Equal(start) {
		t.Fatal("lost explicit override or known zero delay")
	}
	override.Coverage.Dates = batch.Meta.Coverage.Dates
	if !errors.Is(batch.Err(), model.ErrInvalidResult) {
		t.Fatal("conflicting date and instant ranges accepted")
	}
}

func TestQueryErrorCategories(t *testing.T) {
	original := &json.SyntaxError{Offset: 5}
	var typed *json.SyntaxError
	if !errors.As(model.NewError(model.ErrParse, fmt.Errorf("provider: %w", original)), &typed) || typed != original {
		t.Fatal("original typed cause unavailable")
	}
	for _, kind := range []model.ErrorKind{
		model.ErrInvalidRequest, model.ErrUnsupported, model.ErrNotCovered, model.ErrUnauthorized,
		model.ErrQuota, model.ErrRateLimited, model.ErrCanceled, model.ErrTimeout, model.ErrTransport,
		model.ErrProtocol, model.ErrParse, model.ErrData,
	} {
		cause := fmt.Errorf("upstream: %w", context.Canceled)
		err := model.NewError(kind, cause)
		if !errors.Is(err, kind) || !errors.Is(err, context.Canceled) || !errors.Is(err, model.ErrCanceled) {
			t.Errorf("missing error category %v", kind)
		}
	}
	if errors.Is(model.NewError(model.ErrTimeout, nil), context.DeadlineExceeded) {
		t.Fatal("source timeout was mistaken for caller deadline")
	}
}

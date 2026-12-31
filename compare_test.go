package guanchao_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func observations(source string, rows ...guanchao.Observation) guanchao.ComparisonInput {
	q := sampleRequest()
	in := guanchao.ComparisonInput{Contract: closeContract()}
	in.Contract.Fields["volume"] = guanchao.FieldUnit{Unit: model.UnitShare}
	in.Result.Meta = samplePage(q, source, model.MethodCustom, model.Decimal{}).Result.Meta
	in.Result.Completeness = model.Complete
	for _, row := range rows {
		in.Result.Records = append(in.Result.Records, model.Record[guanchao.Observation]{Value: row})
	}
	return in
}

func observation(t *testing.T, date model.Date, number string, unit model.Unit, currency model.Currency) guanchao.Observation {
	t.Helper()
	value, err := model.ParseValue(number, unit, currency, "--")
	if err != nil {
		t.Fatal(err)
	}
	field := "close"
	if currency == "" {
		field = "volume"
	}
	return guanchao.Observation{ID: sampleRequest().ID, Date: date, Field: field, Value: value}
}

func TestCompareValuesAndGaps(t *testing.T) {
	const a, b, c = "2024-04-01", "2024-04-02", "2024-04-03"
	price := func(date model.Date, number string) guanchao.Observation {
		return observation(t, date, number, model.UnitCurrency, model.CurrencyCNY)
	}
	lots := observation(t, a, "2", model.UnitLot, "")
	lots.Spec = &model.QuantitySpec{Per: model.UnitLot, Unit: model.UnitShare, Multiplier: model.DecimalFromInt(200)}
	second := price(c, "0.0")
	second.ID.Code = "000002"
	left := observations("a", second, price(c, "12.5"), price(a, "12.30"), price(b, "--"), lots)
	right := observations("b", observation(t, a, "1230", model.UnitCent, model.CurrencyCNY),
		observation(t, a, "400", model.UnitShare, ""), price(b, "0"), observation(t, b, "1", model.UnitLot, ""))
	same := second
	same.Value, _ = model.ParseValue("0", model.UnitCurrency, model.CurrencyCNY)
	right.Result.Records = append(right.Result.Records, model.Record[guanchao.Observation]{Value: same})
	left.Attempts = []guanchao.SourceAttempt{
		{Source: "original", Method: model.MethodCustom, Err: model.NewError(model.ErrTimeout, nil)},
		{Source: "a", Method: model.MethodCustom, Trigger: model.ErrTimeout},
	}
	report, err := guanchao.Compare(left, right)
	if err != nil || report.Matched != 1 || len(report.Differences) != 5 ||
		report.Left.Meta.Source != "a" || report.Right.Meta.Source != "b" ||
		len(report.Left.Attempts) != 2 || !errors.Is(report.Left.Attempts[0].Err, model.ErrTimeout) {
		t.Fatalf("差异或切换轨迹 %v %v", report, err)
	}
	diff := report.Differences
	if !diff[0].UnitMismatch || diff[0].ValueMismatch || diff[0].Right.Raw.Value.Number.String() != "1230" ||
		diff[0].Right.Normalized.Number.String() != "12.30" || diff[0].Left.Raw.Date != a {
		t.Fatalf("同值不同单位 %v", diff[0])
	}
	if !diff[1].UnitMismatch || diff[1].ValueMismatch || diff[1].Left.Raw.Spec.Multiplier.String() != "200" ||
		diff[1].Left.Normalized.Number.String() != "400" {
		t.Fatalf("证券规格 %v", diff[1])
	}
	if !diff[2].MissingValue || diff[2].Left.Raw.Value.Missing != model.MissingPlaceholder ||
		diff[2].Right.Normalized.Number.Sign() != 0 || diff[2].ValueMismatch {
		t.Fatalf("缺数字段与真零 %v", diff[2])
	}
	if diff[3].Left != nil || diff[3].Right.Normalized != nil || diff[3].OutsideCoverage ||
		diff[4].Right != nil || diff[4].Left.Raw.Date != c || diff[4].OutsideCoverage {
		t.Fatalf("缺行与缺规格 %v", diff)
	}
	*diff[0].Right.Normalized.Number = model.DecimalFromInt(0)
	if diff[0].Right.Raw.Value.Number.String() != "1230" {
		t.Fatal("归一值覆盖了原始值")
	}
}

func TestCompareAbsoluteTimeAndIdentity(t *testing.T) {
	cn, _ := model.ParseInstant("2024-04-01T15:00:00.000+08:00")
	utc, _ := model.ParseInstant("2024-04-01T07:00:00Z")
	at := func(source string, stamp model.Instant, number string) guanchao.ComparisonInput {
		row := observation(t, "", number, model.UnitCurrency, model.CurrencyCNY)
		row.At = &stamp
		in := observations(source, row)
		in.Result.Meta.Precision = model.PrecisionMillisecond
		in.Result.Meta.Coverage = model.Coverage{Market: "CN", Times: &model.TimeRange{Start: utc.Time(), End: utc.Time().Add(time.Minute)}}
		return in
	}
	left, right := at("a", cn, "99999999999999999.09"), at("b", utc, "99999999999999999.08")
	report, err := guanchao.Compare(left, right)
	if err != nil || len(report.Differences) != 1 || !report.Differences[0].ValueMismatch ||
		report.Differences[0].Left.Raw.At.String() != cn.String() || report.Differences[0].Right.Raw.At.String() != utc.String() {
		t.Fatalf("绝对时刻或精确比较 %v %v", report, err)
	}
	if _, err := json.Marshal(report); err != nil {
		t.Fatal(err)
	}
	left.Result.Records = append(left.Result.Records, right.Result.Records[0])
	if _, err := guanchao.Compare(left, right); !errors.Is(err, model.ErrData) {
		t.Fatalf("同一绝对时刻重复键 %v", err)
	}
}

func TestCompareCoverageAndBoundaries(t *testing.T) {
	const a, b = "2024-04-01", "2024-04-02"
	left := observations("a", observation(t, a, "1", model.UnitCurrency, model.CurrencyCNY), observation(t, b, "1", model.UnitCurrency, model.CurrencyCNY))
	right := observations("b", observation(t, b, "1", model.UnitCurrency, model.CurrencyUSD))
	right.Result.Meta.Coverage.Dates.Start = b
	report, err := guanchao.Compare(left, right)
	if err != nil || len(report.Differences) != 2 || !report.Differences[0].OutsideCoverage ||
		report.Differences[1].Right.Normalized != nil || !report.Differences[1].UnitMismatch || report.Differences[1].ValueMismatch {
		t.Fatalf("覆盖外或异币种 %v %v", report, err)
	}

	right.Contract.Basis = "adjusted"
	if _, err := guanchao.Compare(left, right); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatalf("混用复权口径 %v", err)
	}
	right.Contract = left.Contract
	right.Result.Records[0].Meta = &left.Result.Meta
	if _, err := guanchao.Compare(left, right); !errors.Is(err, model.ErrInvalidResult) {
		t.Fatalf("混入别的来源 %v", err)
	}
	right.Result.Records[0].Meta = nil
	right.Result.Completeness = model.Partial
	right.Result.Failures = []model.Failure{{Coverage: right.Result.Meta.Coverage, Err: model.NewError(model.ErrData, nil)}}
	if _, err := guanchao.Compare(left, right); !errors.Is(err, model.ErrPartial) {
		t.Fatalf("不完整结果被当作缺行 %v", err)
	}
}

package flow_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func connectClient(t *testing.T, rows ...flow.ConnectInput) *guanchao.Client {
	t.Helper()
	source, err := flow.NewConnectSource(flowSelection.Source, 1, rows...)
	if err != nil {
		t.Fatal(err)
	}
	c := guanchao.NewClient()
	if err = source.Register(c); err != nil {
		t.Fatal(err)
	}
	return c
}

func connectQuery(v flow.ConnectInput) flow.ConnectQuery {
	d := v.Point.Date
	return flow.ConnectQuery{ConnectRequest: flow.ConnectRequest{ConnectSeries: v.ConnectSeries, Dates: model.DateRange{Start: d, End: d}}, AsOf: time.Date(2025, 1, 20, 0, 0, 0, 0, time.UTC)}
}

func TestConnectChannelAndFrequency(t *testing.T) {
	ctx := context.Background()
	for _, channel := range []flow.Channel{flow.ShanghaiNorth, flow.ShenzhenNorth, flow.ShanghaiSouth, flow.ShenzhenSouth} {
		north := channel == flow.ShanghaiNorth || channel == flow.ShenzhenNorth
		currency := model.CurrencyHKD
		if north {
			currency = model.CurrencyCNY
		}
		series := flow.ConnectSeries{Channel: channel, Frequency: flow.Daily, Field: flow.ConnectBuy, Kind: flow.Official}
		before := flow.ConnectInput{ConnectSeries: series, Point: flow.FlowPoint{Date: "2024-08-16"}, Evidence: publicDay("2024-08-16"), Value: value(t, "0", model.UnitCurrency, currency)}
		after := before
		after.Point.Date, after.Evidence = "2024-08-19", publicDay("2024-08-19")
		after.Value = value(t, "0.3", model.UnitTenThousand, currency)
		estimate := after
		estimate.Kind, estimate.Method = flow.Estimate, "own-model"
		c := connectClient(t, before, after, estimate)
		q := connectQuery(before)
		q.Dates.End = after.Point.Date
		q.Expected = []flow.FlowPoint{before.Point, after.Point}
		r, err := flow.QueryConnect(ctx, c, flowSelection, q)
		if _, e := json.Marshal(r); e != nil {
			t.Fatal(e)
		}
		if north {
			if !errors.Is(err, flow.ErrConnectField) || !errors.Is(err, model.ErrPartial) || len(r.Result.Records) != 1 ||
				r.Result.Records[0].Value.Converted.Normalized.Number.Sign() != 0 || r.Gaps[0].Point != after.Point {
				t.Fatalf("北向公开边界 %v %+v", err, r)
			}
		} else if err != nil || len(r.Result.Records) != 2 || r.Result.Records[1].Value.Converted.Normalized.Currency != model.CurrencyHKD {
			t.Fatal("南向方向或币种", err)
		}
		q = connectQuery(estimate)
		r, err = flow.QueryConnect(ctx, c, flowSelection, q)
		if err != nil || len(r.Result.Records) != 1 || r.Result.Records[0].Value.Raw.Kind != flow.Estimate {
			t.Fatal("估算混入正式路径", err)
		}
		q.Channel = flow.ShanghaiSouth
		if channel == flow.ShanghaiSouth {
			q.Channel = flow.ShenzhenSouth
		}
		if r, err = flow.QueryConnect(ctx, c, flowSelection, q); !errors.Is(err, model.ErrNotCovered) || r.Result.Completeness != model.NotCovered || len(r.Result.Records) != 0 {
			t.Fatal("缺通道被其他路径填充", err)
		}
	}
}

func TestConnectIntradayAndMissing(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2024, 5, 10, 2, 30, 0, 0, time.UTC)
	series := flow.ConnectSeries{Channel: flow.ShanghaiNorth, Frequency: flow.Snapshot, Field: flow.ConnectTurnover, Kind: flow.Official}
	before := flow.ConnectInput{ConnectSeries: series, Point: flow.FlowPoint{Date: "2024-05-10", At: at}, Evidence: publicDay("2024-05-10"), Value: value(t, "1", model.UnitHundredMillion, model.CurrencyCNY)}
	after := before
	after.Point, after.Evidence = flow.FlowPoint{Date: "2024-05-13", At: at.AddDate(0, 0, 3)}, publicDay("2024-05-13")
	quota := after
	quota.Field, quota.Value, quota.QuotaSufficient = flow.ConnectQuota, nil, true
	own := after
	own.Kind, own.Method = flow.Observation, "private-venue-sample"
	c := connectClient(t, before, after, quota, own)
	r, err := flow.QueryConnect(ctx, c, flowSelection, connectQuery(before))
	if err != nil || len(r.Result.Records) != 1 || r.Result.Records[0].Value.Converted.Normalized.Number.String() != "100000000" {
		t.Fatal("变更前真实快照", err)
	}
	r, err = flow.QueryConnect(ctx, c, flowSelection, connectQuery(after))
	if !errors.Is(err, flow.ErrConnectField) || r.Result.Completeness != model.NotCovered || len(r.Result.Records) != 0 {
		t.Fatal("停发后仍公开北向实时成交")
	}
	r, err = flow.QueryConnect(ctx, c, flowSelection, connectQuery(own))
	if err != nil || r.Result.Records[0].Value.Raw.Kind != flow.Observation {
		t.Fatal("独立获权记录", err)
	}
	r, err = flow.QueryConnect(ctx, c, flowSelection, connectQuery(quota))
	if err != nil || r.Result.Records[0].Value.Converted != nil || !r.Result.Records[0].Value.Raw.QuotaSufficient {
		t.Fatal("额度充足转成金额", err)
	}
	q := connectQuery(before)
	q.Dates.End = "2024-05-13"
	q.Expected = []flow.FlowPoint{before.Point, {Date: "2024-05-10", At: at.Add(time.Minute)}, after.Point}
	r, err = flow.QueryConnect(ctx, c, flowSelection, q)
	if !errors.Is(err, model.ErrPartial) || len(r.Gaps) != 2 || errors.Is(r.Gaps[0].Err, flow.ErrConnectField) || !errors.Is(r.Gaps[1].Err, flow.ErrConnectField) {
		t.Fatalf("缺报和停发混淆 %v %+v", err, r.Gaps)
	}
}

func TestConnectQuarterAndHoldingChange(t *testing.T) {
	ctx := context.Background()
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetETF, Code: "FUND"}
	series := flow.ConnectSeries{ID: &id, Channel: flow.ShenzhenNorth, Field: flow.ConnectHolding, Frequency: flow.Quarterly, Kind: flow.Official}
	base := flow.ConnectInput{ConnectSeries: series, Point: flow.FlowPoint{Date: "2024-09-30"}, Evidence: publicDay("2024-10-14"), Value: value(t, "1.2", model.UnitTenThousandFundShares, "")}
	var days []calendar.Day
	for i := 1; i <= 14; i++ {
		d, err := base.Point.Date.AddDays(i)
		if err != nil {
			t.Fatal(err)
		}
		status := calendar.Closed
		if i > 9 {
			status = calendar.Open
		}
		days = append(days, calendar.Day{Date: d, Status: status})
	}
	q := connectQuery(base)
	q.NorthCalendar = flowCalendar(t, model.VenueXSHE, days)
	early := base
	early.Evidence = publicDay("2024-10-11")
	if _, err := flow.QueryConnect(ctx, connectClient(t, early), flowSelection, q); !errors.Is(err, model.ErrInvalidTime) {
		t.Fatal("不足五个通道交易日")
	}
	change := base
	change.Field, change.Kind, change.Method, change.Previous = flow.ConnectHoldingChange, flow.Estimate, "vendor-change", "2024-06-30"
	change.Value = value(t, "-200", model.UnitFundShare, "")
	c := connectClient(t, base, change)
	r, err := flow.QueryConnect(ctx, c, flowSelection, q)
	if err != nil || r.Result.Records[0].Value.Converted.Normalized.Number.String() != "12000" {
		t.Fatal("季末基金份额", err)
	}
	q.AsOf = time.Date(2024, 10, 13, 0, 0, 0, 0, time.UTC)
	if r, err = flow.QueryConnect(ctx, c, flowSelection, q); !errors.Is(err, flow.ErrFlowPending) || len(r.Result.Records) != 0 {
		t.Fatal("提前披露")
	}
	q.AsOf = q.AsOf.AddDate(0, 0, 1)
	if _, err = flow.QueryConnect(ctx, c, flowSelection, q); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal("日内披露不明确")
	}
	q = connectQuery(base)
	q.Frequency = flow.Daily
	if r, err = flow.QueryConnect(ctx, c, flowSelection, q); !errors.Is(err, flow.ErrConnectField) || len(r.Result.Records) != 0 {
		t.Fatal("低频展开为日频")
	}
	r, err = flow.QueryConnect(ctx, c, flowSelection, connectQuery(change))
	if err != nil || r.Result.Records[0].Value.Converted.Normalized.Number.String() != "-200" || r.Result.Records[0].Value.Raw.Previous != "2024-06-30" {
		t.Fatal("持仓变化依据遗失")
	}
	q.Channel = flow.ShanghaiNorth
	if _, err = flow.QueryConnect(ctx, c, flowSelection, q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal("错误通道证券")
	}
}

func TestConnectMissingValue(t *testing.T) {
	d := model.Date("2024-08-19")
	for _, tc := range []struct {
		name, raw  string
		missing    model.MissingKind
		sufficient bool
	}{
		{name: "空值", missing: model.MissingEmpty},
		{name: "占位符", raw: "--", missing: model.MissingPlaceholder},
		{name: "真实零", raw: "0"},
		{name: "额度充足", sufficient: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := flow.ConnectInput{
				ConnectSeries: flow.ConnectSeries{Channel: flow.ShenzhenNorth, Frequency: flow.Snapshot, Field: flow.ConnectQuota, Kind: flow.Official},
				Point:         flow.FlowPoint{Date: d, At: time.Date(2024, 8, 19, 2, 0, 0, 0, time.UTC)}, Evidence: publicDay(d), QuotaSufficient: tc.sufficient,
			}
			if !tc.sufficient {
				row.Value = value(t, tc.raw, model.UnitTenThousand, model.CurrencyCNY)
			}
			q := connectQuery(row)
			q.Expected = []flow.FlowPoint{row.Point}
			r, err := flow.QueryConnect(context.Background(), connectClient(t, row), flowSelection, q)
			if len(r.Result.Records) != 1 {
				t.Fatal("缺失的原始记录不能被丢弃")
			}
			got := r.Result.Records[0].Value
			if tc.missing != "" {
				if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrNotCovered) || len(r.Gaps) != 1 || r.Gaps[0].Point != row.Point {
					t.Fatalf("缺值未定位到观察点，状态 %s，缺口 %v，错误 %v", r.Result.Completeness, r.Gaps, err)
				}
				if got.Raw.Value.Missing != tc.missing || got.Converted.Normalized.Missing != tc.missing || got.Converted.Normalized.Number != nil {
					t.Fatal("误填零或丢失缺失原因")
				}
				return
			}
			if err != nil || len(r.Gaps) != 0 || r.Result.Completeness != model.Complete {
				t.Fatal("真实零或额度状态标为缺报", err)
			}
			if tc.sufficient {
				if !got.Raw.QuotaSufficient || got.Converted != nil {
					t.Fatal("充足状态不能补金额")
				}
			} else if n := got.Converted.Normalized.Number; n == nil || n.Sign() != 0 {
				t.Fatal("真实零被丢弃")
			}
		})
	}
}

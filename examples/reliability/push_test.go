package reliability_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	sub "github.com/SisyphusSQ/guanchao-go/v2/subscription"
)

var instrument = model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000001"}
var request = sub.Request{Source: source, Topic: "quote", Environment: gc.Server, IDs: []model.InstrumentID{instrument}}

func push(t testing.TB, connect sub.Connect[int]) *sub.Provider[int] {
	t.Helper()
	p, err := sub.NewProvider([]sub.Path{{Source: source, Topic: request.Topic, Market: instrument.Market, Venue: instrument.Venue, Asset: instrument.Asset, Environments: gc.Server}}, connect)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func event(n int) sub.Event[int] {
	at, _ := model.ParseInstant(time.Now().UTC().Format(time.RFC3339Nano))
	return sub.Event[int]{
		Topic: request.Topic, ID: instrument, OriginalCode: instrument.Code, Phase: sub.Snapshot, Zone: "Asia/Shanghai", Value: n,
		Meta: model.Provenance{Source: source, Origin: model.OriginRaw, Method: model.MethodCustom, Precision: model.PrecisionUnknown, Collected: &at, Coverage: model.Coverage{Market: instrument.Market}},
	}
}

func TestPushReconnect(t *testing.T) {
	for _, tc := range []struct {
		name       string
		connectErr error
		attempts   int
	}{
		{"restored", nil, 2},
		{"revoked", model.ErrUnauthorized, 2},
		{"rate", model.ErrRateLimited, 2},
		{"protocol", model.ErrProtocol, 2},
		{"budget", model.ErrTimeout, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opens, closed, receipts := 0, 0, 0
			p := push(t, func(ctx context.Context, q sub.Request) (sub.Connection[int], error) {
				opens++
				if opens > 1 && tc.connectErr != nil {
					return sub.Connection[int]{}, tc.connectErr
				}
				read := false
				return sub.Connection[int]{Confirmed: q.IDs, Read: func() (sub.Event[int], error) {
					if read {
						return sub.Event[int]{}, model.ErrTransport
					}
					read = true
					return event(opens), nil
				}, Close: func() error { closed++; return nil }}, nil
			})
			policy := sub.Recovery{Reconnects: 2, Backoff: time.Millisecond, MaxBackoff: 2 * time.Millisecond}
			r, err := p.Consume(t.Context(), request, policy, func(ctx context.Context, d sub.Delivery[int]) error {
				if d.Receipt != nil {
					receipts++
					if !slices.Equal(d.Receipt.Confirmed, request.IDs) {
						t.Fatal("回执不是实际订阅范围")
					}
					if d.Session == 2 && (d.Gap == nil || d.Gap.Last.Count != 1 || d.Gap.Until.Before(d.Gap.After) || !slices.Contains(d.Gap.Kinds, model.ErrTransport)) {
						t.Fatal("重订缺少断流窗口")
					}
					return nil
				}
				if d.Event == nil || receipts != d.Session || d.Event.Value != d.Session {
					t.Fatal("未收到对应的重新确认")
				}
				if d.Session == 2 {
					return sub.Stop
				}
				return nil
			})
			want := 1
			if tc.connectErr == nil {
				want = 2
			}
			if !errors.Is(err, tc.connectErr) || r.Sessions != want || opens != tc.attempts || r.Attempts != opens || r.Sessions != closed || receipts != closed || r.Gap == nil || r.Gap.Last.Count != 1 || r.Gap.Until.IsZero() != (err != nil) || r.Last.Count != uint64(receipts) {
				t.Fatal(err, r, opens, closed, receipts)
			}
			t.Logf("建连=%d 回执=%d 关闭=%d 最后确认=%d 缺口未闭=%t", opens, receipts, closed, r.Last.Count, r.Gap.Until.IsZero())
		})
	}
}

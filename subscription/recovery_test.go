package subscription

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow/realtime"
)

var recoverOnce = Recovery{Reconnects: 1, Backoff: time.Millisecond, MaxBackoff: time.Millisecond}

func TestRecoveryRequiresNewAcknowledgment(t *testing.T) {
	var calls atomic.Int32
	p := localWS(t, testConfig(), serve(t, func(ws *websocket.Conn, q command) {
		n := calls.Add(1)
		if q.Channel != Quotes || !slices.Equal(q.Symbols, []string{"600000.SH", "000001.SZ"}) {
			t.Error("重订范围改变")
			return
		}
		ack(ws, q.Channel, q.Symbols)
		ws.WriteMessage(websocket.TextMessage, []byte(`{"op":"quotes","data":[`+syntheticQuote+`]}`))
		if n == 1 {
			return
		} // 在第一条事件后直接断开，不发送关闭帧。
		expectStop(t, ws, q.Channel, q.Symbols)
	}))
	q := requestFor(Quotes, sh, sz)
	var steps []int
	report, err := p.Consume(t.Context(), q, recoverOnce, func(_ context.Context, v Delivery[realtime.Message]) error {
		if v.Receipt != nil {
			steps = append(steps, -v.Session)
			if !slices.Equal(v.Receipt.Confirmed, []model.InstrumentID{sh, sz}) {
				t.Fatal(v.Receipt)
			}
			if v.Session == 2 {
				if v.Gap == nil || v.Gap.Last.Session != 1 || v.Gap.Last.Count != 1 || v.Gap.Last.ID != sh ||
					v.Gap.Until.Before(v.Gap.After) || !slices.Contains(v.Gap.Kinds, model.ErrTransport) {
					t.Fatal(v.Gap)
				}
				v.Gap.Kinds[0] = model.ErrQuota
			}
			q.IDs[0] = sz
			v.Receipt.Confirmed[0] = sz
		} else {
			steps = append(steps, v.Session)
			if v.Event.ID != sh || v.Event.Phase != Snapshot {
				t.Fatal(v)
			}
			if v.Session == 2 {
				return Stop
			}
		}
		return nil
	})
	if err != nil || !slices.Equal(steps, []int{-1, 1, -2, 2}) || report.Attempts != 2 || report.Sessions != 2 ||
		report.Last.Count != 2 || report.Receipt.Confirmed[0] != sh || report.Gap.Kinds[0] != model.ErrTransport {
		t.Fatal(err, steps, report)
	}
}

func TestHeartbeatTimeoutAndRenewal(t *testing.T) {
	var connections atomic.Int32
	cfg := testConfig()
	var tokens atomic.Int32
	cfg.HeartbeatTimeout = 160 * time.Millisecond
	cfg.Token = guanchao.NewTokenSource(guanchao.AccessToken{}, func(context.Context) (guanchao.AccessToken, error) {
		tokens.Add(1)
		return guanchao.AccessToken{Value: secretMarker, ExpiresAt: time.Now().Add(75 * time.Millisecond)}, nil
	})
	p := localWS(t, cfg, serve(t, func(ws *websocket.Conn, q command) {
		n := connections.Add(1)
		ack(ws, q.Channel, q.Symbols)
		if n == 1 {
			ws.ReadMessage()
			return
		}
		// 第二条连接的心跳持续超过一个首次等待窗口。
		ws.SetPongHandler(func(data string) error {
			if data != "alive" {
				t.Error("Pong 未原样回显")
			}
			return nil
		})
		for range 4 {
			time.Sleep(50 * time.Millisecond)
			if err := ws.WriteControl(websocket.PingMessage, []byte("alive"), time.Now().Add(time.Second)); err != nil {
				return
			}
		}
		ws.WriteMessage(websocket.TextMessage, []byte(`{"op":"quotes","data":[`+syntheticQuote+`]}`))
		expectStop(t, ws, q.Channel, q.Symbols)
	}))
	r, err := p.Consume(t.Context(), requestFor(Quotes, sh), recoverOnce, func(_ context.Context, v Delivery[realtime.Message]) error {
		if v.Event != nil {
			return Stop
		}
		return nil
	})
	if err != nil || r.Sessions != 2 || r.Last.Count != 1 || r.Gap == nil || !slices.Contains(r.Gap.Kinds, model.ErrTimeout) || tokens.Load() != 2 {
		t.Fatal(err, r, tokens.Load())
	}
}

func TestRecoveryStops(t *testing.T) {
	for _, tc := range []struct {
		name    string
		network error
		calls   int
	}{
		{"denied", errors.Join(model.ErrUnauthorized, model.ErrTransport), 1},
		{"quota", errors.Join(model.ErrQuota, model.ErrTimeout), 1},
		{"canceled", context.Canceled, 1},
		{"exhausted", model.ErrTimeout, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls int
			p, err := NewProvider([]Path{{Source: "test", Topic: Quotes, Market: "CN", Venue: "XSHG", Asset: "stock", Environments: guanchao.Server}},
				func(context.Context, Request) (Connection[int], error) {
					calls++
					return Connection[int]{}, tc.network
				})
			if err != nil {
				t.Fatal(err)
			}
			q := requestFor(Quotes, sh)
			q.Source = "test"
			r, err := p.Consume(t.Context(), q, recoverOnce, func(context.Context, Delivery[int]) error { t.Fatal("无回执"); return nil })
			if tc.calls == 1 && r.Gap != nil {
				t.Error("建连前终止出现虚构的会话间隙")
			}
			if calls != tc.calls || r.Attempts != tc.calls || !errors.Is(err, tc.network) {
				t.Fatal(calls, r, err)
			}
		})
	}
}

func TestRecoveryCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var calls atomic.Int32
	p := localWS(t, testConfig(), func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
		time.AfterFunc(50*time.Millisecond, cancel)
	})
	r, err := p.Consume(ctx, requestFor(Quotes, sh), Recovery{Reconnects: 4, Backoff: time.Hour, MaxBackoff: time.Hour}, func(context.Context, Delivery[realtime.Message]) error { return nil })
	if !errors.Is(err, context.Canceled) || r.Attempts != 1 || calls.Load() != 1 {
		t.Fatal(r, err)
	}
}

func TestHandlerFailureIsNotConnectionLoss(t *testing.T) {
	p := localWS(t, testConfig(), serve(t, func(ws *websocket.Conn, q command) {
		ack(ws, q.Channel, q.Symbols)
		ws.WriteMessage(websocket.TextMessage, []byte(`{"op":"quotes","data":[`+syntheticQuote+`]}`))
		expectStop(t, ws, q.Channel, q.Symbols)
	}))
	r, err := p.Consume(t.Context(), requestFor(Quotes, sh), recoverOnce, func(_ context.Context, v Delivery[realtime.Message]) error {
		if v.Event != nil {
			return model.ErrTransport
		}
		return nil
	})
	if !errors.Is(err, model.ErrTransport) || r.Attempts != 1 || r.Last.Count != 0 {
		t.Fatal(err, r)
	}
}

func TestRecoveryCancelAtReceipt(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p, err := NewProvider([]Path{{Source: "test", Topic: Quotes, Market: "CN", Venue: "XSHG", Asset: "stock", Environments: guanchao.Server}}, func(_ context.Context, q Request) (Connection[int], error) {
		return Connection[int]{Confirmed: q.IDs, Read: func() (Event[int], error) { t.Fatal("取消后仍读取"); return Event[int]{}, nil }, Close: func() error { return model.ErrUnauthorized }}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	q := requestFor(Quotes, sh)
	q.Source = "test"
	r, err := p.Consume(ctx, q, recoverOnce, func(context.Context, Delivery[int]) error { cancel(); return nil })
	if !errors.Is(err, model.ErrUnauthorized) || !errors.Is(err, context.Canceled) || r.Attempts != 1 {
		t.Errorf("未保留取消与退订结果 %v %+v", err, r)
	}
	if _, e := json.Marshal(r); e != nil {
		t.Errorf("首条事件前无法存档 %v", e)
	}
}

package subscription

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow/realtime"
)

var (
	sh = model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: "stock", Code: "600000"}
	sz = model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000001"}
)

const secretMarker = "only+loopback&private"
const syntheticQuote = `{"symbol":"600000.SH","region":"CN","last_price":10.00,"open":9.90,"high":10.10,"low":9.70,"prev_close":9.80,"volume":0,"amount":1.023e4,"timestamp":1767580200123,"ext":{"type":"cn_equity","change_pct":0.010,"turnover_rate":null}}`
const syntheticDepth = `{"symbol":"000001.SZ","region":"CN","ask_prices":[8.30,8.31],"ask_volumes":[15,0],"bid_prices":[8.29],"bid_volumes":[123],"timestamp":1767580200123}`

func testConfig() TickFlowConfig {
	return TickFlowConfig{
		Token:        guanchao.NewTokenSource(guanchao.AccessToken{Value: secretMarker}, nil),
		ConfirmedCNY: map[model.InstrumentID]realtime.Units{sh: {Amount: model.UnitCurrency}, sz: {Depth: model.UnitLot}},
		OpenTimeout:  2 * time.Second, CloseTimeout: time.Second,
	}
}

func requestFor(topic string, ids ...model.InstrumentID) Request {
	return Request{Source: "tickflow", Topic: topic, Environment: guanchao.Server, Use: admission.PersonalResearch, IDs: ids}
}

func localWS(t *testing.T, c TickFlowConfig, h http.HandlerFunc) *Provider[realtime.Message] {
	t.Helper()
	s := httptest.NewTLSServer(h)
	t.Cleanup(s.Close)
	p, err := tickFlowProvider(c, "wss"+strings.TrimPrefix(s.URL, "https")+"/v1/ws/stream", websocket.Dialer{
		TLSClientConfig: &tls.Config{RootCAs: s.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs},
	})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

type command struct {
	Op      string
	Channel string
	Symbols []string
}

func serve(t *testing.T, fn func(*websocket.Conn, command)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/ws/stream" || r.URL.Query().Get("api_key") != secretMarker || len(r.URL.Query()) != 1 {
			t.Error("握手缺少规定的认证字段")
			w.WriteHeader(401)
			return
		}
		up := websocket.Upgrader{}
		ws, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		ws.SetReadDeadline(time.Now().Add(4 * time.Second))
		var first command
		if ws.ReadJSON(&first) != nil || first.Op != "subscribe" {
			t.Error("请求未订阅")
			return
		}
		fn(ws, first)
	}
}

func ack(ws *websocket.Conn, topic string, symbols []string) {
	ws.WriteJSON(map[string]any{"op": "subscribed", "channel": topic, "symbols": symbols, "total": len(symbols)})
}

func expectStop(t *testing.T, ws *websocket.Conn, topic string, symbols []string) {
	var stop command
	if err := ws.ReadJSON(&stop); err != nil || stop.Channel != topic || stop.Op != "unsubscribe" || !slices.Equal(stop.Symbols, symbols) {
		t.Error("退订范围不符")
		return
	}
	ack(ws, topic, []string{})
}

func TestTickFlowChannelAndStop(t *testing.T) {
	for _, topic := range []string{Quotes, OrderBook} {
		t.Run(topic, func(t *testing.T) {
			want := []string{"600000.SH", "000001.SZ"}
			p := localWS(t, testConfig(), serve(t, func(ws *websocket.Conn, q command) {
				if q.Channel != topic || !slices.Equal(q.Symbols, want) {
					t.Error("频道或证券不符")
					return
				}
				ack(ws, topic, want)
				msg := syntheticQuote
				if topic == OrderBook {
					msg = syntheticDepth
				}
				frame := `{"op":"` + topic + `","data":[` + msg + "," + msg + `]}`
				ws.WriteMessage(websocket.TextMessage, []byte(frame))
				expectStop(t, ws, topic, want)
			}))
			s, r, err := p.Subscribe(t.Context(), requestFor(topic, sh, sz))
			if err != nil || len(r.Confirmed) != 2 || len(r.Missing) != 0 {
				t.Fatal(r, err)
			}
			defer s.Close()
			first, err := s.Next()
			if err != nil || first.Phase != Snapshot || first.Meta.Delay != nil || first.Meta.Collected == nil || first.At.FractionDigits() != 3 || first.At.Time().UnixMilli() != 1767580200123 {
				t.Fatal(first, err)
			}
			again, err := s.Next()
			if err != nil || again.Phase != Update || *first.Meta.Collected != *again.Meta.Collected {
				t.Fatal(again, err)
			}
			if topic == Quotes {
				v := first.Value.Quote
				if first.ID != sh || v == nil || v.Last.Number.String() != "10.00" || v.Amount.Number.String() != "10230" || v.Volume.Number.Sign() != 0 || v.Volume.Unit != "" || v.ChangeRate.Number.String() != "0.010" || v.Turnover.Missing != model.MissingEmpty {
					t.Fatal(first)
				}
			} else {
				d := first.Value.Depth
				if first.ID != sz || d == nil || len(d.Bids) != 1 || len(d.Asks) != 2 || d.Bids[0].Size.Unit != model.UnitLot || d.Asks[0].Price.Number.String() != "8.30" {
					t.Fatal(first)
				}
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestAccessBeforeDial(t *testing.T) {
	var attempts atomic.Int32
	cfg := testConfig()
	cfg.Token = guanchao.NewTokenSource(guanchao.AccessToken{}, func(context.Context) (guanchao.AccessToken, error) {
		attempts.Add(1)
		return guanchao.AccessToken{}, errors.New(secretMarker)
	})
	path := admission.Path{Source: "tickflow", Market: "CN", Venue: "XSHG", Asset: "stock", Capability: "subscription.depth", Granularity: "event", Mode: admission.Online}
	cat, err := admission.Builtin().Disable(path, "v2", "测试暂停")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Catalog = &cat
	p, err := NewTickFlow(cfg)
	if err != nil {
		t.Fatal(err)
	}
	q := requestFor(Quotes, sh)
	q.Use = ""
	if _, _, err = p.Subscribe(t.Context(), q); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	if _, _, err = p.Subscribe(t.Context(), requestFor(OrderBook, sh)); !errors.Is(err, admission.ErrSuspended) {
		t.Fatal(err)
	}
	if attempts.Load() != 0 {
		t.Fatal("预检不应刷新")
	}
	q = requestFor(Quotes, sh)
	if _, _, err = p.Subscribe(t.Context(), q); !errors.Is(err, model.ErrUnauthorized) || attempts.Load() != 1 {
		t.Fatal(err)
	}
	b, _ := json.Marshal(cfg)
	if strings.Contains(string(b)+fmt.Sprintf("%#v%v", cfg, err), secretMarker) {
		t.Fatal("配置或错误泄漏凭据")
	}
}

func TestWebSocketRejection(t *testing.T) {
	for status, want := range map[int]error{401: model.ErrUnauthorized, 403: model.ErrUnauthorized, 429: model.ErrRateLimited, 302: model.ErrProtocol} {
		var calls atomic.Int32
		p := localWS(t, testConfig(), func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.Header().Set("Location", "/redirected")
			http.Error(w, secretMarker, status)
		})
		_, _, err := p.Subscribe(t.Context(), requestFor(Quotes, sh))
		if !errors.Is(err, want) || calls.Load() != 1 || strings.Contains(fmt.Sprint(err), secretMarker) {
			t.Fatal(status, err, calls.Load())
		}
	}
	p := localWS(t, testConfig(), serve(t, func(ws *websocket.Conn, q command) {
		ws.WriteJSON(map[string]string{"op": "error", "message": "no permission for channel: " + secretMarker})
	}))
	if _, _, err := p.Subscribe(t.Context(), requestFor(OrderBook, sh)); !errors.Is(err, model.ErrUnauthorized) || strings.Contains(fmt.Sprint(err), secretMarker) {
		t.Fatal(err)
	}
}

func TestPartialNativeAcknowledgment(t *testing.T) {
	p := localWS(t, testConfig(), serve(t, func(ws *websocket.Conn, q command) {
		ack(ws, q.Channel, q.Symbols[:1])
		expectStop(t, ws, q.Channel, q.Symbols[:1])
	}))
	s, r, err := p.Subscribe(t.Context(), requestFor(Quotes, sh, sz))
	if !errors.Is(err, model.ErrPartial) || s != nil || !slices.Equal(r.Missing, []model.InstrumentID{sz}) {
		t.Fatal(err, r)
	}
}

func TestCancelDuringRead(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p := localWS(t, testConfig(), serve(t, func(ws *websocket.Conn, q command) {
		ack(ws, q.Channel, q.Symbols)
		expectStop(t, ws, q.Channel, q.Symbols)
	}))
	s, _, err := p.Subscribe(ctx, requestFor(Quotes, sh))
	if err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { _, err := s.Next(); ended <- err }()
	cancel()
	select {
	case <-s.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("退订未释放")
	}
	if err := s.Close(); err != nil || !errors.Is(<-ended, context.Canceled) {
		t.Fatal(err)
	}
}

func TestInvalidNativeEvent(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want error
	}{
		{strings.Replace(syntheticQuote, "600000.SH", "600000.SZ", 1), model.ErrProtocol},
		{strings.Replace(syntheticQuote, `"amount"`, `"other"`, 1), model.ErrProtocol},
		{strings.Replace(syntheticQuote, `"amount"`, `"amount":1,"amount"`, 1), model.ErrParse},
	} {
		p := localWS(t, testConfig(), serve(t, func(ws *websocket.Conn, q command) {
			ack(ws, q.Channel, q.Symbols)
			ws.WriteMessage(websocket.TextMessage, []byte(`{"op":"quotes","data":[`+syntheticQuote+","+tc.raw+`]}`))
			if tc.want != model.ErrParse {
				expectStop(t, ws, q.Channel, q.Symbols)
			}
		}))
		s, _, err := p.Subscribe(t.Context(), requestFor(Quotes, sh))
		if err != nil {
			t.Fatal(err)
		}
		if tc.want != model.ErrParse {
			if _, err := s.Next(); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := s.Next(); !errors.Is(err, tc.want) {
			t.Fatal(tc.want, err)
		}
	}
}

func TestUnsubscribeDeniedWithReader(t *testing.T) {
	inRead := make(chan struct{})
	closing := make(chan struct{})
	defer close(closing)
	p := localWS(t, testConfig(), serve(t, func(ws *websocket.Conn, q command) {
		ack(ws, q.Channel, q.Symbols)
		ws.SetPongHandler(func(s string) error { close(inRead); return nil })
		ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(time.Second))
		var stop command
		if ws.ReadJSON(&stop) != nil || stop.Op != "unsubscribe" {
			t.Error("退订缺失")
			return
		}
		ws.WriteJSON(map[string]string{"op": "error", "message": "no permission for channel: " + secretMarker})
		<-closing
	}))
	s, _, err := p.Subscribe(t.Context(), requestFor(Quotes, sh))
	if err != nil {
		t.Fatal(err)
	}
	next := make(chan error, 1)
	go func() { _, err := s.Next(); next <- err }()
	select {
	case <-inRead:
	case <-time.After(3 * time.Second):
		t.Fatal("读取者未进入")
	}
	if err := s.Close(); !errors.Is(err, model.ErrUnauthorized) {
		t.Errorf("关闭未报告拒权 %v", err)
	}
	if err := <-next; !errors.Is(err, model.ErrUnauthorized) {
		t.Errorf("读取未报告拒权 %v", err)
	}
}

func TestUnknownTradingDayJSON(t *testing.T) {
	at, _ := model.ParseInstant("2026-01-05T15:00:00+08:00")
	msg := Event[string]{ID: sh, OriginalCode: "600000.SH", Topic: Quotes, Phase: Unknown, Zone: "Asia/Shanghai",
		Meta: model.Provenance{Source: "demo", Method: model.MethodCustom, Origin: model.OriginRaw, Precision: model.PrecisionUnknown, Collected: &at, Coverage: model.Coverage{Market: "CN"}}}
	raw, err := json.Marshal(msg)
	var received Event[string]
	if err != nil || json.Unmarshal(raw, &received) != nil || received.TradingDay != "" {
		t.Fatal(err)
	}
}

func TestNoUnsubscribeAcknowledgment(t *testing.T) {
	cfg := testConfig()
	cfg.CloseTimeout = 75 * time.Millisecond
	p := localWS(t, cfg, serve(t, func(ws *websocket.Conn, q command) {
		ack(ws, q.Channel, q.Symbols)
		var stop command
		if err := ws.ReadJSON(&stop); err != nil {
			return
		}
		ws.ReadMessage()
	}))
	s, _, err := p.Subscribe(t.Context(), requestFor(Quotes, sh))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); !errors.Is(err, model.ErrTimeout) {
		t.Fatal(err)
	}
	select {
	case <-s.Done():
	default:
		t.Fatal("未释放")
	}
}

func TestUnauthenticatedUpgradeCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p := localWS(t, testConfig(), func(w http.ResponseWriter, r *http.Request) {
		cancel()
		<-r.Context().Done()
	})
	if _, _, err := p.Subscribe(ctx, requestFor(Quotes, sh)); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

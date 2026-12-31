package subscription

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/gorilla/websocket"

	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow/realtime"
)

// 全程只有一个读者，关闭时复用同一读取锁等待退订回执。
type wireSession struct {
	ws         *websocket.Conn
	location   *time.Location
	topic      string
	timeout    time.Duration
	symbols    []string
	subscribed map[string]equity
	confirmed  []model.InstrumentID
	seen       map[string]bool
	mu         sync.Mutex
	stopping   atomic.Bool
	ended      bool
	stopErr    error
	pending    []json.RawMessage
	collected  model.Instant
}

type frame struct {
	Op        string
	Channel   string
	Symbols   []string
	Universes []string
	Total     *int
	Code      string
	Message   string
	Data      []json.RawMessage
}

func (w *wireSession) command(op string, until time.Time) error {
	if err := w.ws.SetWriteDeadline(until); err != nil {
		return wireError(err)
	}
	if err := w.ws.WriteJSON(map[string]any{"op": op, "channel": w.topic, "symbols": w.symbols}); err != nil {
		return wireError(err)
	}
	return nil
}

func frameError(code, message string) error {
	switch {
	case strings.HasPrefix(message, "no permission"), code == "NO_UNIVERSE_WS_PERMISSION", code == "NO_UNIVERSE_DEPTH_PERMISSION", code == "UNIVERSE_PERMISSION_CHANGED":
		return model.ErrUnauthorized
	case strings.HasPrefix(message, "unknown channel"), code == "UNIVERSE_NOT_FOUND":
		return model.ErrUnsupported
	case strings.HasPrefix(message, "exceeded max "), code == "UNIVERSE_CONN_LIMIT":
		return model.ErrQuota
	default:
		return model.ErrProtocol
	}
}

func (w *wireSession) receive() (frame, error) {
	kind, raw, err := w.ws.ReadMessage()
	if err != nil {
		return frame{}, wireError(err)
	}
	if kind != websocket.TextMessage {
		return frame{}, model.ErrProtocol
	}
	var f frame
	if !utf8.Valid(raw) || strictjson.Decode(raw, &f) != nil {
		return frame{}, model.ErrParse
	}
	if f.Op == "error" {
		return frame{}, frameError(f.Code, f.Message)
	}
	return f, nil
}

func (w *wireSession) acknowledgment(f frame) error {
	if f.Op != "subscribed" || f.Channel != w.topic || f.Symbols == nil || f.Total == nil ||
		*f.Total != len(f.Symbols) || len(f.Universes) != 0 || len(f.Data) != 0 {
		return model.ErrProtocol
	}
	return nil
}

func (w *wireSession) subscribe(ctx context.Context) error {
	until, _ := ctx.Deadline()
	if err := w.command("subscribe", until); err != nil {
		return err
	}
	f, err := w.receive()
	if err != nil {
		return err
	}
	if err = w.acknowledgment(f); err != nil {
		return err
	}
	for _, symbol := range f.Symbols {
		member, ok := w.subscribed[symbol]
		if !ok {
			return model.ErrProtocol
		}
		w.confirmed = append(w.confirmed, member.id)
	}
	w.symbols = f.Symbols
	return nil
}

func (w *wireSession) read() (Event[realtime.Message], error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var empty Event[realtime.Message]
	if w.stopping.Load() {
		return empty, ErrClosed
	}
	if len(w.pending) == 0 {
		f, err := w.receive()
		if err != nil {
			w.ended = true
			w.stopErr = err
			return empty, err
		}
		if w.stopping.Load() {
			if f.Op == "subscribed" {
				w.checkStopped(f)
			}
			return empty, ErrClosed
		}
		if f.Op != w.topic || len(f.Data) == 0 {
			return empty, model.ErrProtocol
		}
		w.pending = f.Data
		w.collected, err = model.ParseInstant(time.Now().UTC().Format(time.RFC3339Nano))
		if err != nil {
			return empty, err
		}
	}
	raw := w.pending[0]
	w.pending[0] = nil
	w.pending = w.pending[1:]
	var header struct{ Symbol string }
	if json.Unmarshal(raw, &header) != nil {
		return empty, model.ErrParse
	}
	member, ok := w.subscribed[header.Symbol]
	if !ok {
		return empty, model.ErrProtocol
	}
	m, err := realtime.Decode(w.topic, raw, member.units)
	if err != nil {
		return empty, err
	}
	if m.ID != member.id {
		return empty, model.ErrProtocol
	}
	phase := Snapshot
	if w.seen[m.Symbol] {
		phase = Update
	}
	w.seen[m.Symbol] = true
	collected := w.collected
	date, err := model.ParseDate(m.At.Time().In(w.location).Format(time.DateOnly))
	if err != nil {
		return empty, model.ErrData
	}
	meta := model.Provenance{Source: builtin.TickFlow, Method: model.MethodOnline, Origin: model.OriginRaw,
		Precision: model.PrecisionMillisecond, Collected: &collected,
		Coverage: model.Coverage{Market: m.ID.Market, Dates: &model.DateRange{Start: date, End: date}}}
	return Event[realtime.Message]{Topic: w.topic, ID: m.ID, OriginalCode: m.Symbol, Phase: phase, Zone: "Asia/Shanghai", At: &m.At,
		TradingDay: date, Meta: meta, Value: m}, nil
}

func (w *wireSession) checkStopped(f frame) {
	w.ended = true
	if w.acknowledgment(f) != nil || len(f.Symbols) != 0 {
		w.stopErr = model.ErrProtocol
	}
}

// 退订后可能仍有在途行情，只接受同一频道的空回执。超时强制断开，
// 不把仅发送了命令当作已收到回执。定时器同时保护在另一协程阻塞的读取。
func (w *wireSession) shutdown() error {
	w.stopping.Store(true)
	defer w.ws.Close()
	if w.mu.TryLock() {
		done, err := w.ended, w.stopErr
		w.mu.Unlock()
		if done {
			return err
		}
	}
	if len(w.symbols) == 0 {
		return nil
	}
	until := time.Now().Add(w.timeout)
	expired := make(chan struct{})
	timer := time.AfterFunc(w.timeout, func() { close(expired); w.ws.Close() })
	defer timer.Stop()
	if err := w.command("unsubscribe", until); err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for !w.ended {
		f, err := w.receive()
		if err != nil {
			w.stopErr = err
			break
		}
		if f.Op == w.topic {
			continue
		}
		w.checkStopped(f)
	}
	select {
	case <-expired:
		return errors.Join(model.ErrTimeout, w.stopErr)
	default:
	}
	if w.stopErr != nil {
		return w.stopErr
	}
	if err := w.ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), until); err != nil {
		return wireError(err)
	}
	return nil
}

// 按供应商的服务端 Ping 刷新读截止时间，普通行情不能替代协议心跳。
func (w *wireSession) heartbeat(timeout time.Duration) error {
	reset := func() error {
		if err := w.ws.SetReadDeadline(time.Now().Add(timeout)); err != nil {
			return wireError(err)
		}
		return nil
	}
	w.ws.SetPingHandler(func(payload string) error {
		if err := w.ws.WriteControl(websocket.PongMessage, []byte(payload), time.Now().Add(w.timeout)); err != nil {
			return err
		}
		return reset()
	})
	return reset()
}

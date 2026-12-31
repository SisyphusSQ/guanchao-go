package subscription

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestSequenceWindow(t *testing.T) {
	var x, y SequenceWindow
	number := func(n uint64) *uint64 { return &n }
	for _, tc := range []struct {
		w     *SequenceWindow
		n     *uint64
		reset bool
		want  Ordering
	}{
		{&x, number(0), false, Ordering{State: First}},
		{&y, number(0), false, Ordering{State: First}},
		{&x, number(3), false, Ordering{State: Jump, From: 1, To: 2}},
		{&x, number(2), false, Ordering{State: Late}},
		{&x, number(2), false, Ordering{State: Replay}},
		{&x, number(0), false, Ordering{State: Replay}},
		{&y, number(1), false, Ordering{State: NextNumber}},
		{&x, number(4), false, Ordering{State: NextNumber}},
		{&x, number(66), false, Ordering{State: Jump, From: 5, To: 65}},
		{&x, number(3), false, Ordering{State: Replay}},
		{&x, number(2), false, Ordering{State: OutsideWindow}},
		{&x, number(math.MaxUint64), false, Ordering{State: Jump, From: 67, To: math.MaxUint64 - 1}},
		{&x, number(0), false, Ordering{State: OutsideWindow}},
		{&x, number(0), true, Ordering{State: Restart}},
		{&x, nil, false, Ordering{State: Unsequenced}},
		{&x, number(5), false, Ordering{State: First}},
	} {
		if got := tc.w.Observe(tc.n, tc.reset); got != tc.want {
			t.Errorf("got %+v want %+v", got, tc.want)
		}
	}
}

// TickFlow 没有来源序号，同毫秒多条即便内容相同也必须逐项交付。
func TestTickFlowBufferOverflow(t *testing.T) {
	p := localWS(t, testConfig(), serve(t, func(ws *websocket.Conn, q command) {
		ack(ws, q.Channel, q.Symbols)
		rows := strings.Repeat(syntheticQuote+",", 3) + syntheticQuote
		ws.WriteMessage(websocket.TextMessage, []byte(`{"op":"quotes","data":[`+rows+`]}`))
		expectStop(t, ws, q.Channel, q.Symbols)
	}))
	s, _, err := p.Subscribe(t.Context(), requestFor(Quotes, sh))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	b, err := s.Buffer(2)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-s.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("消费者未读，连接未能退出")
	}
	r, err := b.Wait()
	if !errors.Is(err, ErrSlowConsumer) || r.Enqueued != 2 || r.Pending == nil || r.Pending.ID != sh || r.Pending.Phase != Update {
		t.Fatal(r, err)
	}
	first, second := <-b.Events(), <-b.Events()
	if _, ok := <-b.Events(); ok || first.Phase != Snapshot || second.Phase != Update || first.At.String() != second.At.String() {
		t.Fatal("同毫秒通知被合并或覆盖")
	}
}

func TestBufferReleaseOnCancel(t *testing.T) {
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
	if _, err := s.Buffer(0); !errors.Is(err, model.ErrInvalidRequest) {
		t.Error(err)
	}
	b, err := s.Buffer(1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Next(); !errors.Is(err, ErrReading) {
		t.Error(err)
	}
	if _, err := s.Buffer(1); !errors.Is(err, ErrReading) {
		t.Error(err)
	}
	cancel()
	select {
	case _, ok := <-b.Events():
		if ok {
			t.Fatal("未收到事件却入队")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("阻塞的读取者未退出")
	}
	if r, err := b.Wait(); !errors.Is(err, context.Canceled) || r.Enqueued != 0 || r.Pending != nil {
		t.Fatalf("%+v %v", r, err)
	}
}

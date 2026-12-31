package main

import (
	"context"
	"errors"
	"io"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/subscription"
)

type connection = subscription.Connection[model.Value]
type event = subscription.Event[model.Value]

func source(t *testing.T, fn subscription.Connect[model.Value]) *subscription.Provider[model.Value] {
	t.Helper()
	p, err := subscription.NewProvider([]subscription.Path{path}, fn)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestBeforeConnect(t *testing.T) {
	p := source(t, func(context.Context, subscription.Request) (connection, error) {
		t.Fatal("未核准的路径不应连接")
		return connection{}, nil
	})
	paths := p.Paths()
	paths[0].Topic = "minute"
	q := request()
	if err := p.Check(q); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*subscription.Request){
		func(q *subscription.Request) { q.IDs = nil },
		func(q *subscription.Request) { q.IDs = append(q.IDs, id) },
		func(q *subscription.Request) { q.Environment = guanchao.Offline },
	} {
		q := request()
		mutate(&q)
		if _, _, err := p.Subscribe(t.Context(), q); !errors.Is(err, model.ErrInvalidRequest) {
			t.Fatal(err)
		}
	}
	q.Topic = "poll"
	if _, _, err := p.Subscribe(t.Context(), q); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := p.Subscribe(canceled, request()); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestAcknowledgment(t *testing.T) {
	second := id
	second.Code = "600519"
	q := request()
	q.IDs = append(q.IDs, second)
	for _, tc := range []struct {
		reply []model.InstrumentID
		kind  error
	}{
		{nil, model.ErrNotCovered},
		{[]model.InstrumentID{id}, model.ErrPartial},
		{[]model.InstrumentID{id, id}, model.ErrProtocol},
		{[]model.InstrumentID{second, id}, nil},
	} {
		closes := 0
		p := source(t, func(ctx context.Context, q subscription.Request) (connection, error) {
			c, err := synthetic(ctx, q)
			c.Confirmed = tc.reply
			c.Close = func() error { closes++; return nil }
			return c, err
		})
		s, r, err := p.Subscribe(t.Context(), q)
		if !errors.Is(err, tc.kind) {
			t.Fatal(tc, err)
		}
		if tc.kind == model.ErrPartial && (!slices.Equal(r.Missing, []model.InstrumentID{second}) || !slices.Equal(r.Confirmed, []model.InstrumentID{id})) {
			t.Fatal(r)
		}
		if err == nil {
			r.Confirmed[0] = second
			v, err := s.Next()
			if err != nil || v.ID != id || v.Phase != subscription.Snapshot || v.Value.Number.String() != "10.00" {
				t.Fatal(v, err)
			}
			if _, err := s.Next(); !errors.Is(err, io.EOF) {
				t.Fatal(err)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
		} else if s != nil {
			t.Fatal("部分或错误回执仍在推送")
		}
		if closes != 1 {
			t.Fatal("退订次数", closes)
		}
	}
}

func TestCancellationAndRelease(t *testing.T) {
	for _, cancelFirst := range []bool{true, false} {
		ctx, cancel := context.WithCancel(t.Context())
		var closes atomic.Int32
		entered, released := make(chan struct{}), make(chan struct{})
		p := source(t, func(_ context.Context, q subscription.Request) (connection, error) {
			return connection{Confirmed: q.IDs,
				Read:  func() (event, error) { close(entered); <-released; return sample(), nil },
				Close: func() error { closes.Add(1); close(released); return nil },
			}, nil
		})
		s, _, err := p.Subscribe(ctx, request())
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		result := make(chan error, 1)
		go func() { _, err := s.Next(); result <- err }()
		<-entered
		if _, err := s.Next(); !errors.Is(err, subscription.ErrReading) {
			t.Fatal(err)
		}
		var want error = subscription.ErrClosed
		if cancelFirst {
			cancel()
			want = context.Canceled
			select {
			case <-s.Done():
			case <-time.After(3 * time.Second):
				t.Fatal("没有释放")
			}
		}
		var group sync.WaitGroup
		for range 8 {
			group.Go(func() {
				if err := s.Close(); err != nil {
					t.Error(err)
				}
			})
		}
		group.Wait()
		if err := <-result; !errors.Is(err, want) || closes.Load() != 1 {
			t.Fatal(err, closes.Load())
		}
		cancel()
	}
}

func TestOffTopicStops(t *testing.T) {
	for _, bad := range []func(*event){
		func(e *event) { e.ID.Venue = model.VenueXSHE },
		func(e *event) { e.Topic = "depth" },
		func(e *event) { e.Meta.Source = "other" },
		func(e *event) { e.Meta.Collected = nil },
		func(e *event) { e.At = nil; e.Zone = "Local" },
	} {
		p := source(t, func(ctx context.Context, q subscription.Request) (connection, error) {
			c, err := synthetic(ctx, q)
			c.Read = func() (event, error) { v := sample(); bad(&v); return v, nil }
			return c, err
		})
		s, _, err := p.Subscribe(t.Context(), request())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Next(); !errors.Is(err, model.ErrInvalidResult) {
			t.Fatal(err)
		}
		if _, err := s.Next(); !errors.Is(err, subscription.ErrClosed) {
			t.Fatal(err)
		}
	}
}

func TestReadDeniedDuringCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p := source(t, func(ctx context.Context, q subscription.Request) (connection, error) {
		c, err := synthetic(ctx, q)
		c.Read = func() (event, error) {
			cancel()
			return event{}, model.ErrUnauthorized
		}
		return c, err
	})
	s, _, err := p.Subscribe(ctx, request())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Next(); !errors.Is(err, context.Canceled) || !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
}

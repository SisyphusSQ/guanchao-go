package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/subscription"
)

// 使用可控的本地断流。每次都确认同一范围，第二次新快照不补齐历史。
func TestRecover(t *testing.T) {
	opened, closed := 0, 0
	p := source(t, func(ctx context.Context, q subscription.Request) (subscription.Connection[model.Value], error) {
		if opened != closed {
			t.Fatal("旧连接仍然存在")
		}
		opened++
		conn, _ := synthetic(ctx, q)
		read := conn.Read
		conn.Read = func() (subscription.Event[model.Value], error) {
			v, err := read()
			if err != nil {
				return v, model.ErrTransport
			}
			return v, nil
		}
		conn.Close = func() error { closed++; return nil }
		return conn, nil
	})
	policy := subscription.Recovery{Reconnects: 1, Backoff: time.Millisecond, MaxBackoff: time.Second}
	events := 0
	r, err := p.Consume(t.Context(), request(), policy, func(ctx context.Context, d subscription.Delivery[model.Value]) error {
		if d.Receipt != nil {
			if d.Session == 2 && (d.Gap == nil || d.Gap.Last.Count != 1 || d.Gap.Until.IsZero()) {
				return errors.New("未记录恢复边界")
			}
			return nil
		}
		events++
		if d.Session == 2 {
			return subscription.Stop
		}
		return nil
	})
	if err != nil || events != 2 || opened != 2 || closed != 2 || r.Last.Count != 2 || r.Last.ID != id {
		t.Fatal(err, r)
	}
	if _, err := json.Marshal(r); err != nil {
		t.Fatal(err)
	}
}

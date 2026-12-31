package main

import (
	"context"
	"errors"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2/subscription"
)

// 有意暂不读取。保留通道内的第一条，再从结果中取出无法入队的第二条。
func TestSlowReader(t *testing.T) {
	p := source(t, func(ctx context.Context, q subscription.Request) (connection, error) {
		return connection{Confirmed: q.IDs, Read: func() (event, error) { return sample(), nil }, Close: func() error { return nil }}, nil
	})
	s, _, err := p.Subscribe(t.Context(), request())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	queue, err := s.Buffer(1)
	if err != nil {
		t.Fatal(err)
	}
	<-s.Done()
	var delivered int
	for range queue.Events() {
		delivered++
	}
	report, err := queue.Wait()
	if !errors.Is(err, subscription.ErrSlowConsumer) || report.Pending == nil || delivered != 1 || report.Enqueued != 1 {
		t.Fatal(report, err)
	}
}

// 此合成来源按证券从零编号。使用渠道全局序号的来源应按其分区管理窗口。
func TestSequence(t *testing.T) {
	var window subscription.SequenceWindow
	a, b := uint64(0), uint64(2)
	if window.Observe(&a, false).State != subscription.First {
		t.Fatal("首个序号丢失")
	}
	gap := window.Observe(&b, false)
	if gap.State != subscription.Jump || gap.From != 1 || gap.To != 1 {
		t.Fatal(gap)
	}
	if window.Observe(&b, false).State != subscription.Replay {
		t.Fatal("重复序号未标识")
	}
	if window.Observe(nil, false).State != subscription.Unsequenced {
		t.Fatal("无序号不能假定连续")
	}
}

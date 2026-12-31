package subscription

import (
	"errors"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ErrSlowConsumer 表示有界通道已满，第一条未入队事件随 Wait 返回，会话已停止。
var ErrSlowConsumer = errors.New("subscription buffer full")

// BufferResult 只统计已进入通道的事件数，不表示业务处理成功。
// Pending 是通道满时未能入队的一条，之后的来源覆盖未知。
type BufferResult[T any] struct {
	Enqueued uint64
	Pending  *Event[T]
}

// Buffered 是一次订阅的单个有界读取者。只有 SDK 会关闭通道。
type Buffered[T any] struct {
	events chan Event[T]
	done   chan struct{}
	result BufferResult[T]
	err    error
}

// Events 按到达顺序交付已入队的事件。即使会话停止也可以读完余项。
func (b *Buffered[T]) Events() <-chan Event[T] { return b.events }

// Wait 在读取结束且连接释放后返回。提前退出时先取消订阅上下文或 Close。
func (b *Buffered[T]) Wait() (BufferResult[T], error) {
	<-b.done
	return b.result, b.err
}

// Buffer 独占读取权，使用一个读取协程和指定容量的通道，不重连。
// 满时停止，不覆盖旧事件、不等待消费者，不在后台堆积更多待发通知。
// 适配器必须保证交付的值可独立持有，不得在下一次 Read 时复用其存储。
func (s *Subscription[T]) Buffer(capacity int) (*Buffered[T], error) {
	if capacity <= 0 {
		return nil, model.ErrInvalidRequest
	}
	if !s.mu.TryLock() {
		return nil, ErrReading
	}
	if err := s.ended(); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	b := &Buffered[T]{events: make(chan Event[T], capacity), done: make(chan struct{})}
	go func() {
		defer close(b.done)
		defer s.mu.Unlock()
		defer close(b.events)
		b.err = s.fill(b)
		if err := s.Close(); err != nil && !errors.Is(b.err, err) {
			b.err = errors.Join(b.err, err)
		}
	}()
	return b, nil
}

func (s *Subscription[T]) fill(b *Buffered[T]) error {
	for {
		event, err := s.next()
		if err != nil {
			return err
		}
		select {
		case b.events <- event:
			b.result.Enqueued++
		default:
			b.result.Pending = &event
			return ErrSlowConsumer
		}
	}
}

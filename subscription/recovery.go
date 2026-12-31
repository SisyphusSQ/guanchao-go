package subscription

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Recovery 控制一次消费允许的重连总数。零值不重连。
// 正数时从 Backoff 开始等待，每次翻倍，最长 MaxBackoff。不会因收到新事件重置次数。
type Recovery struct {
	Reconnects          int
	Backoff, MaxBackoff time.Duration
}

// Position 是消费回调已确认的最后一条通知，Count 是本次消费的累计条数。
// 它不等于来源序号，不能当作供应商的恢复令牌。
type Position struct {
	Session  int
	Count    uint64
	ID       model.InstrumentID `json:",omitzero"`
	Received time.Time          `json:",omitzero"`
}

// Interruption 列出上次会话结束后无法证明连续的接收时间窗口。
// Until 为空表示尚未重新确认。重连不假定供应商能回放缺口。
type Interruption struct {
	After time.Time
	Until time.Time `json:",omitzero"`
	Last  Position
	Kinds []model.ErrorKind
}

// Delivery 先交付一次会话回执，再依次交付该会话的事件。
// 只有回执帧的 Receipt 非空。重订时 Gap 为上一个未证连续的窗口。
type Delivery[T any] struct {
	Session int
	Receipt *Receipt
	Gap     *Interruption
	Event   *Event[T]
}

// Report 只保留最终进度与最近一次中断。需要完整历史时在回调中逐次记录回执。
// Receipt 是最后一次建连的确认结果，包括部分确认，不表示程序退出后仍在订阅。
type Report struct {
	Attempts, Sessions int
	Receipt            Receipt
	Last               Position
	Gap                *Interruption
}

// Stop 表示消费方已提交当前交付并要求正常退出，关闭错误仍会返回。
var Stop = errors.New("subscription consumer stopped")

func retryable(err error) bool {
	if errors.Is(err, ErrClosed) || errors.Is(err, context.Canceled) {
		return false
	}
	var retry bool
	for _, kind := range model.ErrorKinds(err) {
		switch kind {
		case model.ErrTimeout, model.ErrTransport:
			retry = true
		default:
			return false
		}
	}
	return retry
}

// Consume 按请求显式连接。临时超时、断流时依策略重认证并从头订阅原范围。
// 回调返回 nil 或 Stop 才确认事件，返回其他错误则停止且不重试。
// 回调由调用方控制，应响应 ctx 并及时返回，不得长期阻塞心跳。
func (p *Provider[T]) Consume(ctx context.Context, q Request, policy Recovery, handle func(context.Context, Delivery[T]) error) (Report, error) {
	var report Report
	if handle == nil || policy.Reconnects < 0 || policy.Reconnects > 0 && (policy.Backoff <= 0 || policy.MaxBackoff < policy.Backoff) {
		return report, model.ErrInvalidRequest
	}
	if err := p.Check(q); err != nil {
		return report, err
	}
	q.IDs = slices.Clone(q.IDs)
	delay := policy.Backoff
	var gap *Interruption
	for {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		start := time.Now()
		report.Attempts++
		s, r, err := p.Subscribe(ctx, q)
		report.Receipt = r
		if err == nil {
			report.Sessions++
			start = time.Now()
			if gap != nil {
				gap.Until = start
			}
			var stopped bool
			stopped, err = runSession(ctx, s, &report, gap, handle)
			if stopped {
				return report, err
			}
			gap = nil
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) && ctx.Err() != nil {
			return report, err
		}
		if ctx.Err() != nil {
			return report, errors.Join(ctx.Err(), err)
		}
		if gap == nil && (report.Sessions > 0 || retryable(err)) {
			gap = &Interruption{After: start, Last: report.Last, Kinds: model.ErrorKinds(err)}
			if report.Last.Session == report.Sessions && report.Last.Count > 0 {
				gap.After = report.Last.Received
			}
			report.Gap = gap
		}
		if report.Attempts > policy.Reconnects || !retryable(err) {
			return report, err
		}
		select {
		case <-ctx.Done():
			return report, errors.Join(ctx.Err(), err)
		case <-time.After(delay):
		}
		delay += min(delay, policy.MaxBackoff-delay)
	}
}

// 每个会话完全关闭后才可能重新建连。回调自己的错误不会被当作网络恢复信号。
func runSession[T any](ctx context.Context, s *Subscription[T], r *Report, gap *Interruption, handle func(context.Context, Delivery[T]) error) (stopped bool, err error) {
	defer func() {
		closeErr := s.Close()
		if closeErr != nil && !errors.Is(err, closeErr) {
			err = errors.Join(err, closeErr)
		}
	}()
	receipt := Receipt{Confirmed: slices.Clone(r.Receipt.Confirmed)}
	d := Delivery[T]{Session: r.Sessions, Receipt: &receipt}
	if gap != nil {
		copyGap := *gap
		copyGap.Kinds = slices.Clone(gap.Kinds)
		d.Gap = &copyGap
	}
	if ctx.Err() != nil {
		return true, ctx.Err()
	}
	if e := handle(ctx, d); e != nil {
		if e == Stop {
			return true, nil
		}
		return true, e
	}
	for {
		msg, e := s.Next()
		if e != nil {
			return false, e
		}
		position := Position{Session: r.Sessions, Count: r.Last.Count + 1, ID: msg.ID, Received: msg.Meta.Collected.Time()}
		e = handle(ctx, Delivery[T]{Session: r.Sessions, Event: &msg})
		if e != nil && e != Stop {
			return true, e
		}
		r.Last = position
		if e == Stop {
			return true, nil
		}
	}
}

package guanchao

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// HTTPPolicy 控制当前客户端一个来源的请求。零值限制每次 DoHTTP 共 30 秒、一次发送。
// 负数无效。整个查询（包括多页）的更早截止时间由调用方上下文指定。
type HTTPPolicy struct {
	// RequestTimeout 包含队列、限速、签名、传输、读取及所有重试。
	RequestTimeout time.Duration
	// AttemptTimeout 在每次签名前开始计时，为零时沿用剩余总时间。
	AttemptTimeout time.Duration
	// MaxAttempts 包含首次发送。只有 Repeatable 读取才可能重试。
	MaxAttempts int
	// Backoff 是首次重试前的最短等待，默认 1 秒，之后逐次倍增。
	Backoff time.Duration
	// MinInterval 限制同一来源两次发送的最小间隔。零值不设固定间隔。
	MinInterval time.Duration
	// MaxConcurrent 是该来源的并发上限，零值不另设上限。
	MaxConcurrent int
}

// HTTPClock 用于限速、退避和计算服务端要求的等待。默认使用系统时间。
// 实现须并发安全，Wait 仅在经过指定时长后成功返回，等待期间须响应上下文取消。
type HTTPClock interface {
	Now() time.Time
	Wait(context.Context, time.Duration) error
}

type systemHTTPClock struct{}

func (systemHTTPClock) Now() time.Time { return time.Now() }

func (systemHTTPClock) Wait(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

type httpLimit struct {
	slots chan struct{}
	mu    sync.Mutex
	next  time.Time
}

func (t *httpTarget) configurePolicy() bool {
	p := &t.Policy
	if p.MaxAttempts < 0 || p.MaxConcurrent < 0 || p.MinInterval < 0 || p.Backoff < 0 ||
		p.RequestTimeout < 0 || p.AttemptTimeout < 0 {
		return false
	}
	if p.MaxAttempts == 0 {
		p.MaxAttempts = 1
	}
	if p.RequestTimeout == 0 {
		p.RequestTimeout = 30 * time.Second
	}
	if p.Backoff == 0 {
		p.Backoff = time.Second
	}
	if t.Clock == nil {
		t.Clock = systemHTTPClock{}
	} else if nilImplementation(t.Clock) {
		return false
	}
	if p.MaxConcurrent > 0 {
		t.limit.slots = make(chan struct{}, p.MaxConcurrent)
	}
	return true
}

var errWaitBudget = errors.New("insufficient HTTP wait budget")

// 不提前预订未来时隙。等待期间可取消，唤醒后须重新核对其他请求更新的来源限制。
func (t *httpTarget) wait(ctx context.Context, end, earliest time.Time, send bool) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if currentTarget(ctx) != t {
			return context.Canceled
		}
		now := t.Clock.Now()
		if !now.Before(end) {
			return context.DeadlineExceeded
		}
		t.limit.mu.Lock()
		if t.limit.next.After(earliest) {
			earliest = t.limit.next
		}
		ready := !earliest.After(now)
		if ready && send {
			t.limit.next = now.Add(t.Policy.MinInterval)
		}
		t.limit.mu.Unlock()
		if !earliest.Before(end) {
			return errWaitBudget
		}
		if ready {
			return nil
		}
		if err := t.Clock.Wait(ctx, earliest.Sub(now)); err != nil {
			return err
		}
	}
}

func (t *httpTarget) sourceDelay() time.Duration {
	now := t.Clock.Now()
	t.limit.mu.Lock()
	defer t.limit.mu.Unlock()
	return max(t.limit.next.Sub(now), 0)
}

// 在收到状态和响应头后立即限制该来源，不能等到读完错误体才通知后续请求。
func (t *httpTarget) observeLimit(header http.Header) {
	now := t.Clock.Now()
	for _, value := range header.Values("Retry-After") {
		until := retryTime(now, strings.TrimSpace(value))
		t.limit.mu.Lock()
		if until.After(t.limit.next) {
			t.limit.next = until
		}
		t.limit.mu.Unlock()
	}
}

// Retry-After 可用非负整数秒或 HTTP 日期表示。大整数饱和处理，避免溢出导致提前重发。
func retryTime(now time.Time, value string) time.Time {
	if value != "" && strings.Trim(value, "0123456789") == "" {
		seconds, err := strconv.ParseUint(value, 10, 64)
		if err != nil || seconds > math.MaxInt64/uint64(time.Second) {
			return now.Add(math.MaxInt64)
		}
		return now.Add(time.Duration(seconds) * time.Second)
	}
	when, _ := http.ParseTime(value)
	return when
}

package guanchao

import (
	"context"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/internal/httpquota"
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
	slots   chan struct{}
	mu      sync.Mutex
	next    time.Time
	windows []httpquota.Window
	issued  []time.Time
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

// httpSchedule 仅用于本次 DoHTTP。主站和文件站在 prepare 核准目标后分配额度。
type httpSchedule struct {
	*httpTarget
	countWindow bool
	retryAt     time.Time // 当前响应头明确给出的下次发送时间。
}

type httpWaitStage int

const (
	beforeSend httpWaitStage = iota
	sendUnsigned
	sendSigned
)

// HTTP 限速会在认证期间改变。不得拿已生成的签名等待未知时长后再发送。
type stoppedWait struct {
	delay     time.Duration
	exhausted bool
	signed    bool
}

func (*stoppedWait) Error() string { return "HTTP send blocked by a wait" }

// 调用方持有限速锁。文件站共享主站的最小间隔和服务端退避，但不计签发额度。
func (t *httpSchedule) delay(now time.Time) time.Duration {
	var window time.Duration
	if t.countWindow {
		t.limit.issued, window = httpquota.Delay(now, t.limit.issued, t.limit.windows)
	}
	return max(window, t.limit.next.Sub(now))
}

// 不提前预订未来时隙。等待期间可取消，唤醒后须重新核对其他请求更新的来源限制。
func (t *httpSchedule) wait(ctx context.Context, end, earliest time.Time, stage httpWaitStage) error {
	for {
		now := t.Clock.Now()
		if err := t.checkAccess(ctx); err != nil {
			return err
		}
		if !now.Before(end) {
			return context.DeadlineExceeded
		}
		t.limit.mu.Lock()
		delay := max(earliest.Sub(now), t.delay(now))
		if delay == 0 && stage != beforeSend {
			if t.Policy.MinInterval > 0 {
				t.limit.next = now.Add(t.Policy.MinInterval)
			}
			if t.countWindow {
				// 时钟在锁外读取。并发获取许可的顺序若有交错，按较晚时刻记账。
				if n := len(t.limit.issued); n > 0 && now.Before(t.limit.issued[n-1]) {
					now = t.limit.issued[n-1]
				}
				t.limit.issued = append(t.limit.issued, now)
			}
		}
		t.limit.mu.Unlock()
		if delay == 0 {
			return nil
		}
		exhausted := delay >= end.Sub(now)
		if exhausted || stage == sendSigned {
			return &stoppedWait{delay: delay, exhausted: exhausted, signed: stage == sendSigned}
		}
		if err := t.Clock.Wait(ctx, delay); err != nil {
			return err
		}
	}
}

func (t *httpSchedule) sourceDelay() time.Duration {
	now := t.Clock.Now()
	t.limit.mu.Lock()
	defer t.limit.mu.Unlock()
	return t.delay(now)
}

// 响应头到达时立即限制本来源，即使读取响应体失败也要遵守。
// 成功响应只影响后续发送，不能因此丢弃数据或重试本次查询。
func (t *httpSchedule) observeLimit(header http.Header) {
	t.retryAt = time.Time{}
	values := header.Values("Retry-After")
	if len(values) == 0 {
		return
	}
	now := t.Clock.Now()
	for _, value := range values {
		until := retryTime(now, strings.TrimSpace(value))
		if until.After(now) && until.After(t.retryAt) {
			t.retryAt = until
		}
	}
	t.limit.mu.Lock()
	if t.retryAt.After(t.limit.next) {
		t.limit.next = t.retryAt
	}
	t.limit.mu.Unlock()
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

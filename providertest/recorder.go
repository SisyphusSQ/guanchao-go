// Package providertest 在无外部服务的环境中按端点核验 Provider 的公共契约。
// 适配器提供合成响应和来源特有的字段检查。真实访问需另行显式调用。
package providertest

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// Reply 是测试自建的单次响应。Err 非空时模拟传输失败。
type Reply struct {
	Status int
	Header http.Header
	Body   string
	Err    error
}

// Call 仅记录顺序、方法与模拟时刻，不保存路径、参数、认证头或载荷。
type Call struct {
	Method string
	At     time.Time
}

// Recorder 实现 http.RoundTripper。所有响应都来自构造时的副本，用完即报错。
// 可将 Now、Wait 注入被测实现，虚拟等待不会阻塞或读取系统时钟。
type Recorder struct {
	mu      sync.Mutex
	at      time.Time
	replies []Reply
	calls   []Call
}

// NewRecorder 构造独立的响应队列。调用者指定首个时刻。
func NewRecorder(at time.Time, replies ...Reply) *Recorder {
	r := &Recorder{at: at, replies: slices.Clone(replies)}
	for i := range r.replies {
		r.replies[i].Header = r.replies[i].Header.Clone()
	}
	return r
}

// Now 返回当前模拟时刻。
func (r *Recorder) Now() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.at
}

// Wait 在调用方未取消时推进模拟时间。非正时长不改变时间。
func (r *Recorder) Wait(ctx context.Context, d time.Duration) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if d > 0 {
		r.at = r.at.Add(d)
	}
	return nil
}

// Calls 返回已观察到的调用副本，包括超出响应队列的请求。
func (r *Recorder) Calls() []Call {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.calls)
}

// ErrUnexpectedCall 表示请求数超过本用例提供的响应数。
var ErrUnexpectedCall = errors.New("providertest: no reply for this request")

// RoundTrip 按请求顺序返回一条合成响应，不打开网络连接。
func (r *Recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		defer req.Body.Close()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	n := len(r.calls)
	r.calls = append(r.calls, Call{Method: req.Method, At: r.at})
	if err := req.Context().Err(); err != nil {
		return nil, err
	}
	if n >= len(r.replies) {
		return nil, ErrUnexpectedCall
	}
	reply := r.replies[n]
	if reply.Err != nil {
		return nil, reply.Err
	}
	return &http.Response{StatusCode: reply.Status, Header: reply.Header.Clone(), Body: io.NopCloser(strings.NewReader(reply.Body)), ContentLength: int64(len(reply.Body)), Request: req}, nil
}

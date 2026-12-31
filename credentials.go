package guanchao

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// 凭据失败均可匹配 model.ErrUnauthorized。只保留以下安全分类，禁止传播刷新服务的原始错误。
var (
	ErrCredentialMissing = errors.New("guanchao: credential missing")
	ErrCredentialExpired = errors.New("guanchao: credential expired")
	ErrCredentialRevoked = errors.New("guanchao: credential revoked")
	ErrCredentialRefresh = errors.New("guanchao: credential refresh failed")
	ErrPermissionDenied  = errors.New("guanchao: permission denied")
)

// AccessToken 只在内存中使用。ExpiresAt 为应用指定的可用截止时间，零值表示无已知期限。
// 需要刷新余量时，应用应将截止时间提前。Value 不能写入日志。
type AccessToken struct {
	Value     string `json:"-"`
	ExpiresAt time.Time
}

func (AccessToken) String() string   { return "AccessToken" }
func (AccessToken) GoString() string { return "AccessToken" }

func (t AccessToken) status() error {
	if !validHeaderValue(t.Value) {
		return ErrCredentialMissing
	}
	if !t.ExpiresAt.IsZero() && !time.Now().Before(t.ExpiresAt) {
		return ErrCredentialExpired
	}
	return nil
}

// TokenSource 属于一个产品、账号和用途。可并发使用，复制后共享同一状态。
// 每个目标分别构造，应用仍须在凭据回调里核对请求路径。零值没有凭据。
type TokenSource struct{ state *tokenState }

type tokenState struct {
	mu      sync.Mutex
	current AccessToken
	refresh func(context.Context) (AccessToken, error)
	pending *renewal
	revoked bool
}

type renewal struct {
	callerStopped bool
	done          chan struct{}
	cancel        context.CancelFunc
	err           error
}

// NewTokenSource 不触发登录、读取或刷新。首次缺少有效值时按需调用 refresh。
// refresh 可为空，必须遵守上下文，不能递归获取同一来源的令牌。
func NewTokenSource(initial AccessToken, refresh func(context.Context) (AccessToken, error)) TokenSource {
	return TokenSource{&tokenState{current: initial, refresh: refresh}}
}

func credentialReason(err, fallback error) error {
	for _, kind := range []error{ErrCredentialRevoked, ErrPermissionDenied, context.Canceled, context.DeadlineExceeded, ErrCredentialExpired, ErrCredentialMissing, ErrCredentialRefresh} {
		if errors.Is(err, kind) {
			return kind
		}
	}
	return fallback
}

func credentialError(reason error) error {
	if reason == context.Canceled || reason == context.DeadlineExceeded {
		return reason
	}
	return model.NewError(model.ErrUnauthorized, reason)
}

// Token 提供未到期的令牌。同一轮刷新只有一个调用者执行，等待者可独立取消。
// 首个调用者取消会终止这一轮，其他仍有效的请求可以自行接续刷新。刷新失败不回落到旧值。
func (s TokenSource) Token(ctx context.Context) (string, error) {
	state := s.state
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if state == nil {
			return "", credentialError(ErrCredentialMissing)
		}
		state.mu.Lock()
		if state.revoked {
			state.mu.Unlock()
			return "", credentialError(ErrCredentialRevoked)
		}
		reason := state.current.status()
		if reason == nil {
			value := state.current.Value
			state.mu.Unlock()
			return value, nil
		}
		if state.refresh == nil {
			state.mu.Unlock()
			return "", credentialError(reason)
		}
		if active := state.pending; active != nil {
			state.mu.Unlock()
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-active.done:
				if active.err != nil && !active.callerStopped {
					return "", credentialError(active.err)
				}
				continue
			}
		}
		child, cancel := context.WithCancel(ctx)
		call := &renewal{done: make(chan struct{}), cancel: cancel}
		state.pending = call
		refresh := state.refresh
		state.mu.Unlock()

		next, err := refresh(child)
		cancel()
		if err != nil {
			err = credentialReason(err, ErrCredentialRefresh)
		}
		state.mu.Lock()
		if state.revoked {
			state.mu.Unlock()
			return "", credentialError(ErrCredentialRevoked)
		}
		switch {
		case err == ErrCredentialRevoked || err == ErrPermissionDenied:
			// 明确拒权优先于单个调用者的取消，等待者不能再接续刷新。
			call.err = err
		case ctx.Err() != nil:
			call.err = ctx.Err()
			call.callerStopped = true
		case err != nil:
			call.err = err
		default:
			call.err = next.status()
		}
		state.pending = nil
		if call.err == nil {
			state.current = next
		} else if call.err == ErrCredentialRevoked {
			state.revoke()
		}
		close(call.done)
		state.mu.Unlock()
		if stopped := ctx.Err(); stopped != nil {
			return "", stopped
		}
		if call.err != nil {
			return "", credentialError(call.err)
		}
		return next.Value, nil
	}
}

// Revoke 永久停用该实例，丢弃缓存，取消刷新并唤醒等待者。已发出的请求由调用方取消。
// 服务端的撤销操作由应用处理，重新获权后创建新实例。
func (s TokenSource) Revoke() {
	if state := s.state; state != nil {
		state.mu.Lock()
		defer state.mu.Unlock()
		state.revoke()
	}
}

func (state *tokenState) revoke() {
	state.revoked = true
	state.current = AccessToken{}
	state.refresh = nil
	if active := state.pending; active != nil {
		active.cancel()
		active.err = ErrCredentialRevoked
		close(active.done)
		state.pending = nil
	}
}

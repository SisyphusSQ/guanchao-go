package guanchao

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"math"
	"net/http"
	"syscall"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func temporaryStatus(code int) bool {
	switch code {
	case http.StatusRequestTimeout, http.StatusTooManyRequests, http.StatusBadGateway,
		http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// 同一错误链可能还带有超时或连接中断。拒权、限额与证书失败必须阻止重试和切换，
// 需在原始传输错误脱敏前判断，不能依赖传给上层的单一分类。
func blocksRetry(err error) bool {
	var verification *tls.CertificateVerificationError
	var authority x509.UnknownAuthorityError
	var certificate x509.CertificateInvalidError
	var hostname x509.HostnameError
	return errors.Is(err, model.ErrUnauthorized) || errors.Is(err, model.ErrQuota) || errors.Is(err, model.ErrRateLimited) ||
		errors.As(err, &verification) || errors.As(err, &authority) || errors.As(err, &certificate) || errors.As(err, &hostname)
}

func temporaryFailure(event HTTPDiagnostic, err error) bool {
	if blocksRetry(err) {
		return false
	}
	if event.StatusCode >= 300 {
		return temporaryStatus(event.StatusCode)
	}
	if event.Stage != HTTPTransport && event.Stage != HTTPRead {
		return false
	}
	// 不能将证书错误、固定的地址错误或所有 ErrTransport 一概当成临时故障。
	return event.Kind == model.ErrTimeout || errors.Is(err, syscall.ECONNRESET) ||
		(event.Stage == HTTPRead && errors.Is(err, io.ErrUnexpectedEOF))
}

// execute 只向调用方返回最后一次的安全分类和允许跨越传输边界的原因。
func (t *httpTarget) execute(ctx context.Context, in HTTPRequest) (HTTPResponse, HTTPDiagnostic, error) {
	event := HTTPDiagnostic{Source: t.Source, Stage: HTTPPrepare}
	if t.host == "" {
		event.Kind = model.ErrInvalidRequest
		return HTTPResponse{}, event, nil
	}

	ctx, cancel := context.WithTimeout(ctx, t.Policy.RequestTimeout)
	defer cancel()
	// 时钟与调用方可以有不同的时间原点，只把实际剩余时长投射到限速时钟。
	deadline, _ := ctx.Deadline()
	end := t.Clock.Now().Add(time.Until(deadline))
	backoff := t.Policy.Backoff
	var earliest time.Time
	var previous HTTPResponse
	var cause error
	schedule := httpSchedule{httpTarget: t}
	for {
		response, stage, err := schedule.attempt(ctx, in, end, earliest)
		if stopped, ok := err.(*stoppedWait); ok {
			// 许可时间超过预算或签名后仍需要等待时停止。未真正到达截止时间，
			// 不伪造 context.DeadlineExceeded，也不丢掉已收到的状态码和业务响应。
			if stopped.exhausted {
				event.Exhausted = HTTPTimeBudget
			}
			event.RetryAfter = stopped.delay
			if stopped.signed && event.Kind != "" {
				cause = errors.Join(event.Kind, cause)
			}
			if event.Attempts == 0 || stopped.signed {
				event.Stage, event.Kind = HTTPWait, model.ErrRateLimited
				event.Retryable = in.Repeatable
			}
			return previous, event, cause
		}

		last := event
		event = HTTPDiagnostic{Source: t.Source, Stage: stage, StatusCode: response.StatusCode, Attempts: last.Attempts}
		sent := stage == HTTPTransport || stage == HTTPStatus || stage == HTTPRead || stage == HTTPComplete
		if sent {
			event.Attempts++
		}
		// 头已交付时即使响应体中断也要报告上游要求的剩余等待。
		if !schedule.retryAt.IsZero() {
			event.RetryAfter = max(0, schedule.retryAt.Sub(t.Clock.Now()))
		}
		if err == nil {
			return response, event, nil
		}

		event.Kind, cause = classifyHTTP(ctx, stage, response.StatusCode, err)
		if !sent && last.Kind != "" {
			// 退避或重新签名失败，保留已经收到的最后一次发送结果的分类。
			event.StatusCode = last.StatusCode
			cause = errors.Join(last.Kind, cause)
		}
		if ctx.Err() != nil || event.Kind == model.ErrCanceled || (!sent && event.Kind == model.ErrTimeout) {
			if event.Kind == model.ErrTimeout {
				event.Exhausted = HTTPTimeBudget
			}
			return response, event, cause
		}

		event.Retryable = sent && in.Repeatable && temporaryFailure(event, err)
		if !event.Retryable {
			if temporaryStatus(response.StatusCode) {
				event.RetryAfter = schedule.sourceDelay()
			}
			return response, event, cause
		}
		event.RetryAfter = max(backoff, schedule.sourceDelay())
		if event.Attempts >= t.Policy.MaxAttempts {
			event.Exhausted = HTTPAttemptBudget
			return response, event, cause
		}
		previous = response
		earliest = t.Clock.Now().Add(backoff)
		if backoff > math.MaxInt64/2 {
			backoff = math.MaxInt64
		} else {
			backoff *= 2
		}
	}
}

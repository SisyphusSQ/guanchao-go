package guanchao

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

var authHeaderName = regexp.MustCompile(`^X-[A-Za-z0-9-]+$`)

// 认证回调只返回本次所需的认证头。不得改写主机、正文、代理、Cookie 或转发目标。
func addAuthHeaders(dst, headers http.Header) bool {
	if len(headers) == 0 {
		return false
	}
	for key, values := range headers {
		name := http.CanonicalHeaderKey(key)
		if name != "Authorization" && (!authHeaderName.MatchString(name) || strings.HasPrefix(name, "X-Forwarded-")) {
			return false
		}
		if len(values) != 1 || dst.Get(name) != "" || !validHeaderValue(values[0]) {
			return false
		}
		dst.Set(name, values[0])
	}
	return true
}

func validHeaderValue(s string) bool {
	return strings.TrimSpace(s) != "" && strings.IndexFunc(s, func(r rune) bool {
		return r < ' ' && r != '\t' || r == 0x7f
	}) < 0
}

func (target *httpTarget) prepare(ctx context.Context, in HTTPRequest) (*http.Request, HTTPStage, error) {
	if err := target.checkAccess(ctx); err != nil {
		return nil, HTTPPrepare, err
	}
	if target.MaxResponseBytes < 1 || target.MaxResponseBytes == math.MaxInt64 ||
		(in.Method != http.MethodGet && in.Method != http.MethodPost) || strings.Contains(in.URL, "#") {
		return nil, HTTPPrepare, model.ErrInvalidRequest
	}
	req, err := http.NewRequestWithContext(ctx, in.Method, in.URL, bytes.NewReader(in.Body))
	if err != nil || req.URL.Scheme != "https" || req.URL.Host == "" || req.URL.User != nil {
		return nil, HTTPPrepare, model.ErrInvalidRequest
	}
	if req.URL.Host != target.host && req.URL.Host != target.downloadHost {
		return nil, HTTPPrepare, model.ErrInvalidRequest
	}
	if target.downloadHost != "" && (in.Method != http.MethodGet || in.RequireAuth || len(in.Body) != 0 || in.ContentType != "") {
		return nil, HTTPPrepare, model.ErrInvalidRequest
	}
	if in.ContentType != "" {
		if !validHeaderValue(in.ContentType) {
			return nil, HTTPPrepare, model.ErrInvalidRequest
		}
		req.Header.Set("Content-Type", in.ContentType)
	}
	if target.jsonToken != nil && (!in.RequireAuth || in.Method != http.MethodPost || in.ContentType != "application/json") {
		return nil, HTTPPrepare, model.ErrInvalidRequest
	}
	if in.RequireAuth && target.Credentials == nil && target.jsonToken == nil {
		return nil, HTTPMissingCredentials, model.ErrUnauthorized
	}
	return req, HTTPPrepare, nil
}

// attempt 内的错误只在本次调用栈中用于分类。不得将其直接传给诊断或包装为公共错误。
func (target *httpSchedule) attempt(ctx context.Context, in HTTPRequest, end, earliest time.Time) (HTTPResponse, HTTPStage, error) {
	var out HTTPResponse
	req, stage, err := target.prepare(ctx, in)
	if err != nil {
		return out, stage, err
	}
	target.countWindow = req.URL.Host == target.host && len(target.limit.windows) > 0
	// 退避期间不占用并发名额。签名前先等来源恢复，发送前再核准实际的时隙。
	if !earliest.IsZero() || target.countWindow {
		if err := target.wait(ctx, end, earliest, beforeSend); err != nil {
			return out, HTTPWait, err
		}
	}
	if slots := target.limit.slots; slots != nil {
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		case <-ctx.Done():
			return out, HTTPWait, ctx.Err()
		}
	}
	if err := target.wait(ctx, end, earliest, beforeSend); err != nil {
		return out, HTTPWait, err
	}
	if timeout := target.Policy.AttemptTimeout; timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
		if attemptEnd := target.Clock.Now().Add(timeout); attemptEnd.Before(end) {
			end = attemptEnd
		}
	}
	mode := sendUnsigned
	if in.RequireAuth {
		mode = sendSigned
		// 每次尝试重新签名，回调不能通过修改副本影响实际发送的请求。
		in.Body = bytes.Clone(in.Body)
		if err := target.checkAccess(ctx); err != nil {
			return out, HTTPCredentials, err
		}
		if target.jsonToken != nil {
			err = target.jsonToken.authorize(ctx, in, req)
			if err == model.ErrInvalidRequest {
				return out, HTTPPrepare, err
			}
		} else {
			var headers http.Header
			headers, err = target.Credentials(ctx, in)
			if err == nil && !addAuthHeaders(req.Header, headers) {
				err = model.ErrUnauthorized
			}
		}
		if stopped := target.checkAccess(ctx); stopped != nil {
			return out, HTTPCredentials, stopped
		}
		if err != nil {
			return out, HTTPCredentials, err
		}
	}
	if err := target.wait(ctx, end, earliest, mode); err != nil {
		return out, HTTPWait, err
	}
	return target.roundTrip(req.WithContext(ctx))
}

func (target *httpSchedule) roundTrip(req *http.Request) (HTTPResponse, HTTPStage, error) {
	var out HTTPResponse
	ctx := req.Context()
	// 单次 RoundTrip 不使用 http.Client 的自动重定向、CookieJar 或默认传输。
	resp, err := target.Transport.RoundTrip(req)
	if resp != nil && resp.Body != nil {
		defer resp.Body.Close()
	}
	if err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return out, HTTPTransport, err
	}
	if resp == nil || resp.StatusCode < 100 || resp.StatusCode > 599 {
		return out, HTTPStatus, model.ErrProtocol
	}
	out.StatusCode = resp.StatusCode
	if values := resp.Header.Values("Content-Type"); len(values) == 1 {
		out.ContentType = values[0]
	}
	if (resp.StatusCode >= 200 && resp.StatusCode < 300) || temporaryStatus(resp.StatusCode) {
		target.observeLimit(resp.Header)
	}
	if resp.StatusCode < 200 || (resp.StatusCode >= 300 && resp.StatusCode < 400) || resp.Body == nil {
		return out, HTTPStatus, model.ErrProtocol
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, target.MaxResponseBytes+1))
	if int64(len(body)) > target.MaxResponseBytes {
		return out, HTTPStatus, ErrHTTPResponseTooLarge
	}
	if err := ctx.Err(); err != nil {
		return out, HTTPRead, err
	}
	if err != nil {
		return out, HTTPRead, err
	}
	// 标准传输会识别短读，注入的单跳传输也必须交齐其声明的长度。
	if resp.ContentLength > 0 && int64(len(body)) != resp.ContentLength {
		return out, HTTPRead, io.ErrUnexpectedEOF
	}
	out.Body = body
	if resp.StatusCode >= 400 {
		return out, HTTPStatus, model.ErrProtocol
	}
	return out, HTTPComplete, nil
}

// classifyHTTP 仅让标准上下文原因和 SDK 超限标记越过传输边界。即使显式 errors.As 也不能取回原始 URL、
// 认证回调错误或夹有响应内容的读取错误。HTTP 拒权和限流优先于错误体的解析问题。
func classifyHTTP(ctx context.Context, stage HTTPStage, status int, err error) (model.ErrorKind, error) {
	var restriction model.ErrorKind
	var reason error
	switch status {
	case http.StatusForbidden:
		restriction, reason = model.ErrUnauthorized, ErrPermissionDenied
	case http.StatusUnauthorized:
		restriction = model.ErrUnauthorized
	case http.StatusTooManyRequests:
		restriction = model.ErrRateLimited
	}
	// 读响应时任务终止仍以任务原因为主，但不能掩盖已经收到的来源限制。
	if stopped := ctx.Err(); stopped != nil {
		kind := model.ErrCanceled
		if stopped == context.DeadlineExceeded {
			kind = model.ErrTimeout
		}
		if restriction != "" {
			return kind, errors.Join(stopped, restriction, reason)
		}
		return kind, stopped
	}
	if restriction != "" {
		return restriction, reason
	}
	if status == http.StatusRequestTimeout || status == http.StatusGatewayTimeout {
		return model.ErrTimeout, nil
	}
	switch {
	case errors.Is(err, context.Canceled):
		return model.ErrCanceled, context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return model.ErrTimeout, context.DeadlineExceeded
	case stage == HTTPPrepare:
		return model.ErrInvalidRequest, nil
	case stage == HTTPMissingCredentials:
		return model.ErrUnauthorized, ErrCredentialMissing
	case stage == HTTPCredentials:
		return model.ErrUnauthorized, credentialReason(err, nil)
	case stage == HTTPStatus:
		if err == ErrHTTPResponseTooLarge {
			return model.ErrProtocol, ErrHTTPResponseTooLarge
		}
		return model.ErrProtocol, nil
	}
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() {
		return model.ErrTimeout, nil
	}
	return model.ErrTransport, nil
}

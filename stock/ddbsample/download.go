package ddbsample

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const url = "https://cdn.dolphindb.cn/downloads/tutorial/2013.zip"

type provider struct {
	transport http.RoundTripper
	archive   archive
	interval  time.Duration
	gate      chan struct{}
	last      time.Time
}

func (p *provider) file(ctx context.Context, name string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	select {
	case p.gate <- struct{}{}:
		defer func() { <-p.gate }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return p.archive.extract(name, func(off, n int64) ([]byte, error) {
		if off < 0 || n <= 0 || n > memberLimit+16 || off > p.archive.size-n {
			return nil, model.ErrProtocol
		}
		if wait := time.Until(p.last.Add(p.interval)); wait > 0 {
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		p.last = time.Now()
		return p.read(ctx, off, n)
	})
}

// 只请求教材中的一段。生产传输不跟随跳转，不接收凭据，不向用户回显响应体。
func (p *provider) read(ctx context.Context, off, n int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, model.ErrInvalidRequest
	}
	req.Header.Set("User-Agent", "Guanchao-personal-study/1.0")
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", off, off+n-1))
	resp, err := p.transport.RoundTrip(req)
	if err != nil {
		return nil, transferError(ctx, err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusPartialContent:
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, model.ErrUnauthorized
	case http.StatusTooManyRequests:
		return nil, model.ErrRateLimited
	case http.StatusNotFound:
		return nil, model.ErrNotCovered
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return nil, model.ErrTimeout
	default:
		return nil, model.ErrProtocol
	}
	ranges := resp.Header.Values("Content-Range")
	if len(ranges) != 1 || ranges[0] != fmt.Sprintf("bytes %d-%d/%d", off, off+n-1, p.archive.size) {
		return nil, model.ErrProtocol
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, n+1))
	if err != nil {
		return nil, transferError(ctx, err)
	}
	if int64(len(data)) != n {
		return nil, model.ErrProtocol
	}
	return data, nil
}

func transferError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() {
		return model.ErrTimeout
	}
	return model.ErrTransport
}

package ashareminute

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	prefix   = "https://huggingface.co/datasets/neigezhu/china-a-share-1min-ohlcv/resolve/" + Revision + "/data/stock_1m/"
	maxBytes = 32 << 20
)

// ErrChecksum 表示无法核实固定版本或单股摘要，或者文件与声明不符。不会解码。
var ErrChecksum = errors.New("ashareminute: SHA-256 mismatch")

// 只信任固定提交的 Hub 首跳。302 的 ETag 可能仅指跳转响应，
// LFS 对象摘要必须取自 X-Linked-Etag，不能由 CDN 或正文自证。
func hubDigest(resp *http.Response, pinned []byte) ([]byte, error) {
	rev := resp.Header.Values("X-Repo-Commit")
	if len(rev) == 0 && len(pinned) == 0 {
		return nil, ErrChecksum
	}
	if len(rev) > 1 || len(rev) == 1 && rev[0] != Revision {
		return nil, ErrChecksum
	}
	// 直返文件时，首跳声明的每个对象摘要和调用方给出的摘要必须一致。
	for _, name := range []string{"X-Linked-Etag", "ETag"} {
		if name == "ETag" && resp.StatusCode != http.StatusOK {
			continue
		}
		values := resp.Header.Values(name)
		if len(values) == 0 {
			continue
		}
		if len(values) != 1 {
			return nil, ErrChecksum
		}
		v := values[0]
		if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
			v = v[1 : len(v)-1]
		}
		sum, err := hex.DecodeString(v)
		if err != nil || len(sum) != sha256.Size || len(pinned) != 0 && !bytes.Equal(pinned, sum) {
			return nil, ErrChecksum
		}
		pinned = sum
	}
	if len(pinned) == 0 {
		return nil, ErrChecksum
	}
	return pinned, nil
}

func (c *Client) download(ctx context.Context, file string, digest []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	select {
	case c.gate <- struct{}{}:
		defer func() { <-c.gate }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if wait := time.Until(c.last.Add(time.Second)); wait > 0 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	c.last = time.Now()
	resp, err := c.get(ctx, prefix+file+".parquet")
	if err != nil {
		return nil, err
	}
	digest, err = hubDigest(resp, digest)
	if err != nil {
		resp.Body.Close()
		return nil, model.NewError(model.ErrProtocol, err)
	}
	// Hub 的 /resolve/ 可能直接返回文件，也可能签发一次 CDN 下载。
	// 不启用 http.Client 的自动重定向。第二跳从空请求开始，不转交任何首跳头部。
	if resp.StatusCode == http.StatusFound {
		resp.Body.Close()
		loc := resp.Header.Values("Location")
		if len(loc) != 1 {
			return nil, model.ErrProtocol
		}
		u, err := url.Parse(loc[0])
		if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" ||
			u.Host != "us.aws.cdn.hf.co" && u.Host != "us.gcp.cdn.hf.co" {
			return nil, model.ErrProtocol
		}
		resp, err = c.get(ctx, loc[0])
		if err != nil {
			return nil, err
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, model.ErrProtocol
	}
	if resp.ContentLength > maxBytes {
		return nil, model.NewError(model.ErrProtocol, guanchao.ErrHTTPResponseTooLarge)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, transferError(ctx, err)
	}
	if len(data) > maxBytes {
		return nil, model.NewError(model.ErrProtocol, guanchao.ErrHTTPResponseTooLarge)
	}
	if resp.ContentLength > 0 && int64(len(data)) != resp.ContentLength {
		return nil, model.ErrTransport
	}
	sum := sha256.Sum256(data)
	if !bytes.Equal(sum[:], digest) {
		return nil, model.NewError(model.ErrProtocol, ErrChecksum)
	}
	return data, nil
}

func (c *Client) get(ctx context.Context, endpoint string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, model.ErrProtocol
	}
	resp, err := c.transport.RoundTrip(req)
	if err != nil {
		return nil, transferError(ctx, err)
	}
	switch resp.StatusCode {
	case http.StatusOK, http.StatusFound:
		return resp, nil
	case http.StatusUnauthorized, http.StatusForbidden:
		err = model.ErrUnauthorized
	case http.StatusNotFound:
		err = model.ErrNotCovered
	case http.StatusTooManyRequests:
		err = model.ErrRateLimited
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		err = model.ErrTimeout
	default:
		err = model.ErrProtocol
	}
	resp.Body.Close()
	return nil, err
}

// 不向调用者暴露带签名的临时地址、响应正文或传输错误原文。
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

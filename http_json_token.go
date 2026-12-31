package guanchao

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

type jsonTokenAuth struct {
	token TokenSource
	field string
	allow func(HTTPRequest) bool
}

// WithHTTPJSONToken 仅为使用顶层 JSON 字段认证的 HTTPS POST 来源配置一次传输。
// 它替代 WithHTTP，不能再配认证头、匿名请求或下载站。每次请求须指定 RequireAuth，
// ContentType 为 application/json。allow 在取凭据之前按完整 URL 及业务字段核对产品权限，
// 收到的是无凭据的请求副本。仅接受不含同名字段的单个 JSON 对象。
func WithHTTPJSONToken(config HTTPConfig, token TokenSource, field string, allow func(HTTPRequest) bool) Option {
	return withHTTP(config, nil, &jsonTokenAuth{token: token, field: field, allow: allow})
}

func (a *jsonTokenAuth) authorize(ctx context.Context, in HTTPRequest, req *http.Request) error {
	var payload map[string]json.RawMessage
	if !utf8.Valid(in.Body) || strictjson.Decode(in.Body, &payload) != nil || payload == nil {
		return model.ErrInvalidRequest
	}
	for key := range payload {
		if strings.EqualFold(key, a.field) {
			return model.ErrInvalidRequest
		}
	}
	if !a.allow(in) {
		return model.ErrUnauthorized
	}
	value, err := a.token.Token(ctx)
	if err != nil {
		return err
	}
	if !utf8.ValidString(value) {
		return model.ErrUnauthorized
	}
	payload[a.field], _ = json.Marshal(value)
	body, err := json.Marshal(payload)
	if err != nil {
		return model.ErrInvalidRequest
	}
	req.Body = io.NopCloser(bytes.NewReader(body))
	req.GetBody = nil
	req.ContentLength = int64(len(body))
	return nil
}

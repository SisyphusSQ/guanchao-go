package content

import (
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/model"
)

// Target 仅用于本次授权。地址可含临时签名，不能写入 Origin 或日志。
type Target struct {
	URL         string `json:"-"`
	RequireAuth bool   `json:"-"`
}

// String 只给出类型，不显示地址。
func (Target) String() string { return "content.Target" }

// GoString 隐藏调试格式中的地址。
func (t Target) GoString() string { return t.String() }

// Authorize 由调用方逐件核对当前账号、渠道、附件和用途，获准才返回受信的目标。
// 不得直接将索引 URL 拼接或转换为下载地址。返回空目标表示拒绝。
type Authorize func(context.Context, Resource) (Target, error)

type remote struct {
	source    string
	authorize Authorize
}

type payload struct{ data []byte }

var endpoint = guanchao.NewEndpoint[Resource, payload]("content.remote", func(r Resource) (guanchao.Scope, error) {
	return guanchao.Scope{Market: r.Market, Granularity: string(r.Kind)}, r.Validate()
})

// RegisterRemote 只登记本机主动直取的授权规则。须另行配置 WithHTTP。
// 登记不联网。只有显式 OpenRemote 会核对权限、取得目标并按单跳策略直接读取。
func RegisterRemote(c *guanchao.Client, source string, market model.Market, kind Kind, authorize Authorize) error {
	return RegisterRemoteFor(c, source, market, kind, authorize, guanchao.Local)
}

// RegisterRemoteFor 为一个自定义来源、市场和原件类型登记获准的在线用途。
// 只有客户端所需用途全部获准才会调用 authorize。每次 OpenRemote 仍须逐件授权。
func RegisterRemoteFor(c *guanchao.Client, source string, market model.Market, kind Kind, authorize Authorize, env guanchao.Environment) error {
	if authorize == nil || kind != PDF && kind != Transcript {
		return model.ErrInvalidRequest
	}
	return guanchao.RegisterFor(c, endpoint, source, model.MethodOnline, []guanchao.Scope{{Market: market, Granularity: string(kind)}}, remote{source, authorize}, env)
}

// OpenRemote 只取指定来源的这一件内容。读取上限为该来源的 HTTPConfig.MaxResponseBytes。
// 确认原件有效后返回与调用方上下文绑定的内存流，调用方负责关闭。
func OpenRemote(ctx context.Context, c *guanchao.Client, source string, r Resource) (io.ReadCloser, error) {
	sel := guanchao.Selection{Source: source, Method: model.MethodOnline}
	result, err := guanchao.Query(ctx, c, endpoint, sel, r)
	if err != nil {
		return nil, err
	}
	return newStream(ctx, result.Records[0].Value.data)
}

func (p remote) FetchPage(ctx context.Context, r Resource, cursor string) (guanchao.Page[payload], error) {
	var page guanchao.Page[payload]
	if cursor != "" {
		return page, guanchao.ErrCursor
	}
	r.Origin = r.Origin.Clone()
	target, err := p.authorize(ctx, r)
	if stopped := ctx.Err(); stopped != nil {
		return page, stopped
	}
	if err != nil || target.URL == "" {
		// 即使授权方返回了带地址或账号信息的错误，也只返回公共分类。
		for _, kind := range []model.ErrorKind{model.ErrUnauthorized, model.ErrUnsupported, model.ErrNotCovered, model.ErrQuota, model.ErrRateLimited, model.ErrTimeout, model.ErrCanceled} {
			if errors.Is(err, kind) {
				return page, kind
			}
		}
		return page, model.ErrUnauthorized
	}
	res, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodGet, URL: target.URL, RequireAuth: target.RequireAuth})
	if err != nil {
		return page, remoteError(res.StatusCode, err)
	}
	if res.StatusCode != http.StatusOK {
		return page, model.NewError(model.ErrProtocol, ErrInterrupted)
	}
	if err := r.check(res.Body, res.ContentType, true); err != nil {
		return page, err
	}
	page.Result = model.Result[payload]{
		Records: []model.Record[payload]{{Value: payload{res.Body}}}, Completeness: model.Complete,
		Meta: model.Provenance{Source: p.source, Method: model.MethodOnline, Coverage: model.Coverage{Market: r.Market}, Precision: model.PrecisionUnknown, Origin: model.OriginRaw},
	}
	return page, nil
}

func remoteError(status int, err error) error {
	var detail *guanchao.HTTPError
	if !errors.As(err, &detail) {
		return err
	}
	switch {
	case errors.Is(err, guanchao.ErrHTTPResponseTooLarge):
		return errors.Join(err, ErrTooLarge)
	case errors.Is(err, model.ErrCanceled), errors.Is(err, model.ErrTimeout), errors.Is(err, model.ErrUnauthorized):
		return err
	case status >= 300 && status < 400:
		return errors.Join(err, ErrRedirect)
	case status == http.StatusNotFound || status == http.StatusGone:
		return errors.Join(err, ErrUnavailable)
	case detail.Stage == guanchao.HTTPRead:
		return errors.Join(err, ErrInterrupted)
	}
	return err
}

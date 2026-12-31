package subscription

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/gorilla/websocket"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow/realtime"
)

const (
	// Quotes 是 TickFlow 的原生报价频道。
	Quotes = "quotes"
	// OrderBook 是独立授权的五档盘口频道。
	OrderBook   = "depth"
	tickFlowURL = "wss://api.tickflow.org/v1/ws/stream"
)

// TickFlowConfig 只用于本人已有持续推送权限的人民币股票。
// ConfirmedCNY 由调用方独立核实证券身份、币种和权限，按证券指定已知原报单位。
// 建连和确认共用 OpenTimeout，默认 10 秒。退订等待 CloseTimeout，默认 2 秒。
// HeartbeatTimeout 限制等待下一次服务端 Ping 的时间，默认 75 秒。
// MaxMessageBytes 控制每个 JSON 文本帧的读取上限，默认 4 MiB。
type TickFlowConfig struct {
	Token                     guanchao.TokenSource                  `json:"-"`
	ConfirmedCNY              map[model.InstrumentID]realtime.Units `json:"-"`
	Catalog                   *admission.Catalog                    `json:"-"`
	OpenTimeout, CloseTimeout time.Duration
	HeartbeatTimeout          time.Duration
	MaxMessageBytes           int64
}

// String 隐去凭据、账号和关注的标的。
func (TickFlowConfig) String() string { return "subscription.TickFlowConfig" }

// GoString 隐去调试输出中的配置。
func (c TickFlowConfig) GoString() string { return c.String() }

// NewTickFlow 声明 TickFlow 统一推送。不会访问凭据、订购产品或建立连接。
// 仅支持显式证券列表，每次订阅一个频道，不复用其他请求的会话。
func NewTickFlow(c TickFlowConfig) (*Provider[realtime.Message], error) {
	return tickFlowProvider(c, tickFlowURL, websocket.Dialer{})
}

type equity struct {
	id    model.InstrumentID
	units realtime.Units
}

func tickFlowProvider(c TickFlowConfig, address string, dialer websocket.Dialer) (*Provider[realtime.Message], error) {
	if c.HeartbeatTimeout < 0 || c.OpenTimeout < 0 || c.CloseTimeout < 0 || c.MaxMessageBytes < 0 || len(c.ConfirmedCNY) == 0 {
		return nil, model.ErrInvalidRequest
	}
	if c.HeartbeatTimeout == 0 {
		c.HeartbeatTimeout = 75 * time.Second
	}
	if c.OpenTimeout == 0 {
		c.OpenTimeout = 10 * time.Second
	}
	if c.CloseTimeout == 0 {
		c.CloseTimeout = 2 * time.Second
	}
	if c.MaxMessageBytes == 0 {
		c.MaxMessageBytes = 4 << 20
	}
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return nil, model.ErrInvalidTime
	}
	book := make(map[model.InstrumentID]realtime.Units, len(c.ConfirmedCNY))
	venues := map[model.Venue]bool{}
	for id, u := range c.ConfirmedCNY {
		if _, err := realtime.Symbol(id); err != nil || u.Validate() != nil {
			return nil, model.ErrInvalidRequest
		}
		book[id] = u
		venues[id.Venue] = true
	}
	catalog := admission.Builtin()
	if c.Catalog != nil {
		catalog = *c.Catalog
	}
	c.ConfirmedCNY = nil
	c.Catalog = nil
	p := &Provider[realtime.Message]{}
	for _, v := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		if !venues[v] {
			continue
		}
		for _, topic := range []string{Quotes, OrderBook} {
			p.paths = append(p.paths, Path{Source: builtin.TickFlow, Topic: topic, Market: model.MarketCN, Venue: v, Asset: model.AssetStock, Environments: guanchao.Server | guanchao.Local})
		}
	}
	p.check = func(q Request) error {
		for _, id := range q.IDs {
			if _, ok := book[id]; !ok {
				return model.ErrNotCovered
			}
			path := admission.Path{Source: builtin.TickFlow, Market: id.Market, Venue: id.Venue, Asset: id.Asset, Capability: "subscription." + q.Topic, Granularity: "event", Mode: admission.Online}
			if _, err := catalog.Check(path, q.Use); err != nil {
				if errors.Is(err, admission.ErrConditions) {
					return model.NewError(model.ErrUnauthorized, err)
				}
				return model.NewError(model.ErrUnsupported, err)
			}
		}
		return nil
	}
	p.connect = func(ctx context.Context, q Request) (Connection[realtime.Message], error) {
		open, cancel := context.WithTimeout(ctx, c.OpenTimeout)
		defer cancel()
		var empty Connection[realtime.Message]
		token, err := c.Token.Token(open)
		if err != nil {
			return empty, err
		}
		ws, err := dialTickFlow(open, dialer, address, token)
		if err != nil {
			return empty, err
		}
		ws.SetReadLimit(c.MaxMessageBytes)
		w := &wireSession{location: loc, ws: ws, topic: q.Topic, timeout: c.CloseTimeout, subscribed: map[string]equity{}, seen: map[string]bool{}}
		for _, id := range q.IDs {
			sym, _ := realtime.Symbol(id)
			w.symbols = append(w.symbols, sym)
			w.subscribed[sym] = equity{id, book[id]}
		}
		stop := context.AfterFunc(open, func() { ws.Close() })
		err = w.subscribe(open)
		if err == nil {
			err = w.heartbeat(c.HeartbeatTimeout)
		}
		stop()
		if open.Err() != nil {
			err = errors.Join(open.Err(), err)
		}
		if err != nil {
			ws.Close()
			return empty, err
		}
		return Connection[realtime.Message]{Confirmed: w.confirmed, Read: w.read, Close: w.shutdown}, nil
	}
	return p, nil
}

// Dialer 仅向固定 WSS 主机发出一次升级，不跟随重定向。
// 错误可能包含完整的签名 URL、响应或关闭原因，绝不透传。
func dialTickFlow(ctx context.Context, d websocket.Dialer, address, token string) (*websocket.Conn, error) {
	var stop func() bool
	d.NetDialContext = func(call context.Context, network, addr string) (net.Conn, error) {
		conn, err := (&net.Dialer{}).DialContext(call, network, addr)
		if err == nil {
			stop = context.AfterFunc(ctx, func() { conn.Close() })
		}
		return conn, err
	}
	ws, resp, err := d.DialContext(ctx, address+"?api_key="+url.QueryEscape(token), nil)
	if stop != nil {
		stop()
	}
	if err == nil {
		return ws, nil
	}
	if resp != nil {
		if resp.Body != nil {
			resp.Body.Close()
		}
		switch resp.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			return nil, model.NewError(model.ErrUnauthorized, guanchao.ErrPermissionDenied)
		case http.StatusTooManyRequests:
			return nil, model.ErrRateLimited
		case http.StatusRequestTimeout, http.StatusGatewayTimeout:
			return nil, model.ErrTimeout
		case http.StatusBadGateway, http.StatusServiceUnavailable:
			return nil, model.ErrTransport
		}
		return nil, model.ErrProtocol
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, wireError(err)
}

func wireError(err error) error {
	var certificate *tls.CertificateVerificationError
	if errors.As(err, &certificate) {
		return model.ErrProtocol
	}
	if errors.Is(err, websocket.ErrReadLimit) {
		return model.NewError(model.ErrNotCovered, guanchao.ErrTruncated)
	}
	if websocket.IsCloseError(err, websocket.ClosePolicyViolation) {
		return model.ErrUnauthorized
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return model.ErrTimeout
	}
	var stop *websocket.CloseError
	if errors.As(err, &stop) && stop.Code != websocket.CloseAbnormalClosure && stop.Code != websocket.CloseGoingAway && stop.Code != websocket.CloseInternalServerErr {
		return model.ErrProtocol
	}
	return model.ErrTransport
}

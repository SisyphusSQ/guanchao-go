package pcf

import (
	"context"
	"net/http"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// EFundsSource 表示易方达深证 100 官网公开的 ETF100 文本档案。
const EFundsSource = "efunds100"

const efundsOrigin = "https://cdn.efunds.com.cn"

// EFundsQuery 要求调用方从管理人场内申赎清单取得一份公开文件的原始链接。
// 只接受已核对的 159901 档案路径。日期、基金代码与文件名必须一致。
type EFundsQuery struct {
	ETF         model.InstrumentID
	Day         model.Date
	BulletinURL string
}

var efundsEndpoint = guanchao.NewEndpoint[EFundsQuery, Basket]("etf.basket", func(q EFundsQuery) (guanchao.Scope, error) {
	id := q.ETF
	if id.Market != model.MarketCN || id.Asset != model.AssetETF || id.Venue != model.VenueXSHE ||
		id.Code != "159901" || q.Day.Validate() != nil {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	// 完整匹配能同时排除其他主机、查询参数及转义路径，不从日期猜测或枚举下载地址。
	day := strings.ReplaceAll(string(q.Day), "-", "")
	if q.BulletinURL != efundsOrigin+"/owch/data/pcf_etf/159901/ETF100EFundBulletin"+day+"_159901_1.txt" {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return dayScope(id.Venue, q.Day), nil
})

// EFundsEndpoint 返回管理人档案端点。文件自带的业务日和基金代码会再次与请求核对。
func EFundsEndpoint() *guanchao.Endpoint[EFundsQuery, Basket] {
	ep := *efundsEndpoint
	return &ep
}

// NewEFundsClient 构造单份档案客户端，不联网。调用者须明确选择 EFundsSource、
// model.MethodOnline 和 admission.PersonalResearch。仅限有权进行的个人非商业研究。
func NewEFundsClient(options ...guanchao.Option) (*guanchao.Client, error) {
	return newEFundsClient(&http.Transport{DisableKeepAlives: true}, options...)
}

func newEFundsClient(transport http.RoundTripper, options ...guanchao.Option) (*guanchao.Client, error) {
	c := bulletinClient(EFundsSource, efundsOrigin, transport, options)
	fetch := func(ctx context.Context, q EFundsQuery, cursor string) (guanchao.Page[Basket], error) {
		if cursor != "" {
			return guanchao.Page[Basket]{}, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
		}
		doc := Query{ETF: q.ETF, Day: q.Day, Format: EFunds100}
		return provider(EFundsSource).download(ctx, doc, q.BulletinURL)
	}
	p := builtin.Bind(EFundsSource, model.MethodOnline, fetch)
	if err := guanchao.Register(c, efundsEndpoint, EFundsSource, model.MethodOnline, []guanchao.Scope{scope(model.VenueXSHE)}, p); err != nil {
		return nil, err
	}
	return c, nil
}

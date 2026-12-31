package credit

import (
	"context"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func (i Item) money() bool { return i == M1 || i == M2 }

func (i Item) capability() string {
	if i.money() {
		return "macro.money"
	}
	return "macro.credit"
}

func endpoint(money bool) *guanchao.Endpoint[Query, Observation] {
	item := SocialTotal
	if money {
		item = M2
	}
	return guanchao.NewEndpoint[Query, Observation](item.capability(), func(q Query) (guanchao.Scope, error) {
		k := q.series()
		if k.Indicator == "" || k.Basis == "" || q.Item.money() != money || strings.TrimSpace(q.Region) == "" || strings.TrimSpace(q.Edition) == "" ||
			q.Ends.Validate() != nil || q.AsOf.IsZero() != q.Latest {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		return guanchao.Scope{Market: model.MarketCN, Granularity: "month", Dates: &q.Ends}, nil
	})
}

var creditEndpoint = endpoint(false)
var moneyEndpoint = endpoint(true)

// Endpoint 查询社融和金融机构贷款。
func Endpoint() *guanchao.Endpoint[Query, Observation] { ep := *creditEndpoint; return &ep }

// MoneyEndpoint 查询 M1 与 M2。
func MoneyEndpoint() *guanchao.Endpoint[Query, Observation] { ep := *moneyEndpoint; return &ep }

type provider struct{ b *Book }

func (p provider) FetchPage(ctx context.Context, q Query, cursor string) (guanchao.Page[Observation], error) {
	if cursor != "" {
		return guanchao.Page[Observation]{}, guanchao.ErrCursor
	}
	r, err := p.b.lookup(ctx, q)
	return guanchao.Page[Observation]{Result: r}, err
}

func (b *Book) register(c *guanchao.Client, env guanchao.Environment, ep *guanchao.Endpoint[Query, Observation]) error {
	return guanchao.RegisterFor(c, ep, b.source, model.MethodFile, []guanchao.Scope{{Market: model.MarketCN, Granularity: "month"}}, provider{b}, env)
}

// RegisterCredit 仅为本机注册已载入的社融与信贷月表。
func (b *Book) RegisterCredit(c *guanchao.Client) error {
	return b.RegisterCreditFor(c, guanchao.Local)
}

// RegisterCreditFor 按已获准用途单独注册社融与信贷文件查询。
func (b *Book) RegisterCreditFor(c *guanchao.Client, env guanchao.Environment) error {
	if b == nil || !b.credit {
		return model.ErrNotCovered
	}
	return b.register(c, env, creditEndpoint)
}

// RegisterMoney 仅为本机注册已载入的货币供应月表。
func (b *Book) RegisterMoney(c *guanchao.Client) error {
	return b.RegisterMoneyFor(c, guanchao.Local)
}

// RegisterMoneyFor 按已获准用途单独注册货币供应文件查询。
func (b *Book) RegisterMoneyFor(c *guanchao.Client, env guanchao.Environment) error {
	if b == nil || !b.money {
		return model.ErrNotCovered
	}
	return b.register(c, env, moneyEndpoint)
}

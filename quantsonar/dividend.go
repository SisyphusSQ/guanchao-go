package quantsonar

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// DividendQuery 查询一只股票的当前分红资料。三个精确日期可选一个，
// 分别表示登记日、除权除息日和实施公告日。日期均按上海时区。
type DividendQuery struct {
	// ConfirmedCNY 由调用方依据对应期间的证券资料确认该身份是人民币 A 股。
	ConfirmedCNY                             bool
	ID                                       model.InstrumentID
	RecordDate, ExDate, ImplementationNotice model.Date
}

func (q DividendQuery) describe() (guanchao.Scope, error) {
	if !q.ConfirmedCNY {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if _, err := symbol(q.ID); err != nil {
		return guanchao.Scope{}, err
	}
	s := guanchao.Scope{Market: q.ID.Market, Venue: q.ID.Venue, Asset: q.ID.Asset, Granularity: "event"}
	for _, d := range []model.Date{q.RecordDate, q.ExDate, q.ImplementationNotice} {
		if d == "" {
			continue
		}
		if d.Validate() != nil || s.Dates != nil {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		s.Dates = &model.DateRange{Start: d, End: d}
	}
	return s, nil
}

// Dividend 保留来源每股原报，金额为人民币元，股数以股计。
// Cash、CashAfterTax 按供应商所列税前、税后字段读取。进度只作原文，
// 实施公告日与预案公告日分开。PayDate 不能证明特定股东实际到账。
// Absent 列出完全缺少的数值列，显式 null 则只标记它的 Missing。
type Dividend struct {
	ID                           model.InstrumentID
	Symbol, Zone, Progress       string
	PeriodEnd                    model.Date
	Proposal                     model.Date `json:",omitempty"`
	ImplementationNotice         model.Date `json:",omitempty"`
	RecordDate                   model.Date `json:",omitempty"`
	ExDate                       model.Date `json:",omitempty"`
	PayDate                      model.Date `json:",omitempty"`
	ListingDate                  model.Date `json:",omitempty"`
	Stock, Bonus, Capitalization model.Value
	Cash, CashAfterTax           model.Value
	Absent                       []string `json:",omitempty"`
}

var dividendEndpoint = guanchao.NewEndpoint[DividendQuery, Dividend]("equity.dividends", DividendQuery.describe)

// DividendEndpoint 返回分红原始条目的查询端点，不自动生成历史方案或除权因子。
func DividendEndpoint() *guanchao.Endpoint[DividendQuery, Dividend] {
	ep := *dividendEndpoint
	return &ep
}

func fetchDividends(ctx context.Context, q DividendQuery, cursor string) (guanchao.Page[Dividend], error) {
	if cursor != "" {
		return guanchao.Page[Dividend]{}, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	sym, _ := symbol(q.ID)
	args := url.Values{"symbol": {sym}}
	for name, d := range map[string]model.Date{"record_date": q.RecordDate, "ex_date": q.ExDate, "imp_ann_date": q.ImplementationNotice} {
		if d != "" {
			args.Set(name, strings.ReplaceAll(string(d), "-", ""))
		}
	}
	s, _ := q.describe()
	meta := model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: q.ID.Market, Dates: s.Dates}}
	return rows(ctx, "/v1/shareholders/dividend", args, meta, 6000, func(raw json.RawMessage) (Dividend, error) {
		return q.parse(raw, sym)
	})
}

func (q DividendQuery) parse(raw json.RawMessage, sym string) (Dividend, error) {
	var r struct {
		Symbol         string          `json:"symbol"`
		Progress       string          `json:"div_proc"`
		End            string          `json:"end_date"`
		Ann            string          `json:"ann_date"`
		Imp            string          `json:"imp_ann_date"`
		Record         string          `json:"record_date"`
		Ex             string          `json:"ex_date"`
		Pay            string          `json:"pay_date"`
		Listing        string          `json:"div_listdate"`
		Stock          json.RawMessage `json:"stk_div"`
		Bonus          json.RawMessage `json:"stk_bo_rate"`
		Capitalization json.RawMessage `json:"stk_co_rate"`
		Cash           json.RawMessage `json:"cash_div"`
		After          json.RawMessage `json:"cash_div_tax"`
	}
	var v Dividend
	if strictjson.DecodeExtensible(raw, &r) != nil || r.Symbol != sym || strings.TrimSpace(r.Progress) == "" || r.End == "" {
		return v, model.ErrProtocol
	}
	v.ID, v.Symbol, v.Zone, v.Progress = q.ID, sym, "Asia/Shanghai", r.Progress
	for _, f := range []struct {
		text string
		to   *model.Date
		want model.Date
	}{
		{r.End, &v.PeriodEnd, ""}, {r.Ann, &v.Proposal, ""}, {r.Record, &v.RecordDate, q.RecordDate},
		{r.Ex, &v.ExDate, q.ExDate}, {r.Pay, &v.PayDate, ""}, {r.Listing, &v.ListingDate, ""}, {r.Imp, &v.ImplementationNotice, q.ImplementationNotice},
	} {
		d, err := date(f.text)
		if err != nil {
			return v, err
		}
		if f.want != "" && d != f.want {
			return v, model.ErrProtocol
		}
		*f.to = d
	}
	for _, f := range []struct {
		name     string
		raw      json.RawMessage
		to       *model.Value
		unit     model.Unit
		currency model.Currency
	}{
		{"stk_div", r.Stock, &v.Stock, model.UnitShare, ""},
		{"stk_bo_rate", r.Bonus, &v.Bonus, model.UnitShare, ""},
		{"stk_co_rate", r.Capitalization, &v.Capitalization, model.UnitShare, ""},
		{"cash_div", r.Cash, &v.Cash, model.UnitCurrency, model.CurrencyCNY},
		{"cash_div_tax", r.After, &v.CashAfterTax, model.UnitCurrency, model.CurrencyCNY},
	} {
		if len(f.raw) == 0 {
			v.Absent = append(v.Absent, f.name)
		}
		n, err := number(f.raw, f.unit, f.currency)
		if err != nil {
			return v, err
		}
		if n.Number != nil && n.Number.Sign() < 0 {
			return v, model.ErrData
		}
		*f.to = n
	}
	if len(v.Absent) == 5 {
		return v, model.ErrProtocol
	}
	return v, nil
}

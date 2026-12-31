package quantsonar

import (
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/finance"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ReportQuery 只查一个明确的期末和报表范围。期末不能代替实际公告时间。
type ReportQuery struct {
	ID        model.InstrumentID
	PeriodEnd model.Date
	Scope     finance.Scope
}

func (q ReportQuery) reportType() string {
	switch q.Scope {
	case finance.Consolidated:
		return "1"
	case finance.Parent:
		return "6"
	}
	return ""
}

func (q ReportQuery) describe() (guanchao.Scope, error) {
	if _, err := symbol(q.ID); err != nil {
		return guanchao.Scope{}, err
	}
	if q.PeriodEnd.Validate() != nil || q.reportType() == "" {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return guanchao.Scope{Market: q.ID.Market, Venue: q.ID.Venue, Asset: q.ID.Asset, Granularity: "report", Dates: &model.DateRange{Start: q.PeriodEnd, End: q.PeriodEnd}}, nil
}

// ReportField 保留原始数字文本及十进制值。原报 null 的 Number 为 nil，未提供的字段不出现在列表内。
// 接口没有给出整表币种和倍率，不能在这里按人民币元处理。
type ReportField struct {
	Name, Raw string
	Number    *model.Decimal
}

// Report 是一条未经公告核验的来源记录。Updated 是更新标识，不是修订公告 ID。
// 同期多条记录原样分列，不按返回顺序或更新标识推断历史版本。
type Report struct {
	ReportQuery
	Kind                               finance.Kind
	Symbol, Zone, CompanyType, Updated string
	Announced, Actual                  model.Date `json:",omitempty"`
	Fields                             []ReportField
}

type reportSpec struct {
	kind     finance.Kind
	path     string
	accounts map[string]finance.Account
	// 其余已列明的数值字段不强行映射通用科目。
	extra []string
}

func (spec reportSpec) fetch(ctx context.Context, q ReportQuery, cursor string) (guanchao.Page[Report], error) {
	if cursor != "" {
		return guanchao.Page[Report]{}, guanchao.ErrCursor
	}
	sym, _ := symbol(q.ID)
	params := url.Values{"symbol": {sym}, "period": {strings.ReplaceAll(string(q.PeriodEnd), "-", "")}, "report_type": {q.reportType()}}
	scope, _ := q.describe()
	meta := model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: q.ID.Market, Dates: scope.Dates}}
	return rows(ctx, "/v1/financials/"+spec.path, params, meta, 20000, func(raw json.RawMessage) (Report, error) {
		r := Report{ReportQuery: q, Kind: spec.kind, Symbol: sym, Zone: "Asia/Shanghai"}
		var m map[string]json.RawMessage
		if strictjson.DecodeExtensible(raw, &m) != nil {
			return r, model.ErrProtocol
		}
		var code, end, ann, actual string
		for k, dst := range map[string]*string{"symbol": &code, "end_date": &end, "ann_date": &ann, "f_ann_date": &actual} {
			if data, ok := m[k]; ok && json.Unmarshal(data, dst) != nil {
				return r, model.ErrProtocol
			}
		}
		var err error
		if code != sym || end != params.Get("period") {
			return r, model.ErrProtocol
		}
		if r.Announced, err = date(ann); err != nil {
			return r, err
		}
		if r.Actual, err = date(actual); err != nil {
			return r, err
		}
		var typ string
		for k, dst := range map[string]*string{"report_type": &typ, "comp_type": &r.CompanyType, "update_flag": &r.Updated} {
			data := m[k]
			if len(data) == 0 || string(data) == "null" {
				continue
			}
			if data[0] == '"' {
				if json.Unmarshal(data, dst) != nil {
					return r, model.ErrProtocol
				}
			} else {
				var n json.Number
				if json.Unmarshal(data, &n) != nil {
					return r, model.ErrProtocol
				}
				*dst = n.String()
			}
		}
		if typ != q.reportType() {
			return r, model.ErrProtocol
		}
		for name, data := range m {
			if spec.accounts[name] == "" && !slices.Contains(spec.extra, name) {
				continue
			}
			v, err := number(data, "", "")
			if err != nil {
				return r, err
			}
			r.Fields = append(r.Fields, ReportField{Name: name, Raw: string(data), Number: v.Number})
		}
		if len(r.Fields) == 0 {
			return r, model.ErrData
		}
		slices.SortFunc(r.Fields, func(a, b ReportField) int { return strings.Compare(a.Name, b.Name) })
		return r, nil
	})
}

// ConfirmedSheet 在调用方确认公司、公告版本、币种、倍率和期间口径后生成当期列。
// 实际公告日期必须与该版本在上海的披露日相符。同日多版本仍须调用方依据公告逐项匹配。
// 不会将早期快照拼成当版重述的比较列。
func (r Report) ConfirmedSheet(e finance.Edition, unit model.Unit) (finance.Sheet, error) {
	f, err := e.Filing(r.Kind)
	if err != nil {
		return finance.Sheet{}, err
	}
	k := f.Report
	if k.ID != r.ID || k.Period.End != r.PeriodEnd || k.Scope != r.Scope {
		return finance.Sheet{}, finance.ErrIncomparable
	}
	dates, err := f.Published.DatesIn("Asia/Shanghai")
	if err != nil || dates.Start != dates.End || r.Actual == "" {
		return finance.Sheet{}, model.ErrTimeUncertain
	}
	if dates.Start != r.Actual || r.Actual < k.Period.End {
		return finance.Sheet{}, finance.ErrIncomparable
	}
	if err := (model.Value{Unit: unit, Currency: k.Currency, Missing: model.MissingEmpty}).Validate(); err != nil {
		return finance.Sheet{}, err
	}
	spec, ok := statements[r.Kind]
	if !ok {
		return finance.Sheet{}, model.ErrUnsupported
	}
	s := finance.Sheet{Filing: f}
	for _, field := range r.Fields {
		a := spec.accounts[field.Name]
		if a == "" || k.Scope == finance.Parent && (a == finance.ParentEquity || a == finance.MinorityEquity || a == finance.ParentProfit) {
			continue
		}
		l := finance.Line{Label: field.Name, Mapping: Source + "/" + spec.path, Account: a, Column: finance.Current, Unit: unit, Currency: k.Currency}
		if field.Number == nil {
			l.Absence = finance.Blank
		} else {
			l.Raw = field.Number.String()
		}
		s.Lines = append(s.Lines, l)
	}
	if len(s.Lines) == 0 {
		return finance.Sheet{}, finance.ErrMissingLine
	}
	return s, nil
}

var statements = map[finance.Kind]reportSpec{
	finance.IncomeStatement: {kind: finance.IncomeStatement, path: "income", accounts: map[string]finance.Account{
		"total_revenue":   finance.TotalRevenue,
		"revenue":         finance.Revenue,
		"oper_cost":       finance.Cost,
		"sell_exp":        finance.SellingExpenses,
		"admin_exp":       finance.AdminExpenses,
		"fin_exp":         finance.FinanceExpenses,
		"rd_exp":          finance.ResearchExpenses,
		"operate_profit":  finance.OperatingProfit,
		"total_profit":    finance.ProfitBeforeTax,
		"income_tax":      finance.IncomeTax,
		"n_income":        finance.NetProfit,
		"n_income_attr_p": finance.ParentProfit,
	}, extra: []string{"basic_eps", "diluted_eps", "total_cogs", "non_oper_income", "non_oper_exp", "ebit", "ebitda"}},
	finance.CashFlowStatement: {kind: finance.CashFlowStatement, path: "cash-flow", accounts: map[string]finance.Account{
		"n_cashflow_act":        finance.OperatingCash,
		"n_cashflow_inv_act":    finance.InvestingCash,
		"n_cash_flows_fnc_act":  finance.FinancingCash,
		"n_incr_cash_cash_equ":  finance.NetCashChange,
		"c_cash_equ_beg_period": finance.OpeningCash,
		"c_cash_equ_end_period": finance.ClosingCash,
	}, extra: []string{"net_profit", "c_fr_sale_sg", "c_pay_goods_purch_serv_rec", "c_pay_acq_const_fix_intang_oasset", "c_fr_disp_fix_intang_oasset", "c_fr_borr", "c_pay_dist_dpcp_int_exp", "free_cashflow"}},
	finance.BalanceSheet: {
		kind: finance.BalanceSheet, path: "balance-sheet",
		accounts: map[string]finance.Account{
			"total_assets": finance.Assets, "total_liab": finance.Liabilities, "total_hldr_eqy_inc_min_int": finance.Equity,
			"total_hldr_eqy_exc_min_int": finance.ParentEquity, "minority_int": finance.MinorityEquity,
			"total_cur_assets": finance.CurrentAssets, "money_cap": finance.Cash, "accounts_receiv": finance.Receivables,
			"inventories": finance.Inventory, "fix_assets": finance.FixedAssets, "total_cur_liab": finance.CurrentLiabilities,
			"st_borr": finance.ShortLoans, "acct_payable": finance.Payables, "lt_borr": finance.LongLoans,
		},
		extra: []string{"notes_receiv", "total_nca", "fa_avail_for_sale", "lt_eqt_invest", "cip", "intan_assets", "goodwill", "notes_payable", "total_ncl", "bond_payable"},
	},
}

// BalanceSheets 是 PRO 资产负债表。各报表产品分别获得权益、分别注册。
const BalanceSheets Product = "balance_sheet"

var balanceSheetEndpoint = guanchao.NewEndpoint[ReportQuery, Report]("finance.balance_sheet", ReportQuery.describe)

// BalanceSheetEndpoint 返回指定期末的来源资产负债表。
func BalanceSheetEndpoint() *guanchao.Endpoint[ReportQuery, Report] {
	ep := *balanceSheetEndpoint
	return &ep
}

// IncomeStatements 为 PRO 利润表，只注册本人有权查询的范围。
const IncomeStatements Product = "income"

var incomeStatementEndpoint = guanchao.NewEndpoint[ReportQuery, Report]("finance.income_statement", ReportQuery.describe)

// IncomeStatementEndpoint 按证券、期末和报表范围取得原报。
func IncomeStatementEndpoint() *guanchao.Endpoint[ReportQuery, Report] {
	ep := *incomeStatementEndpoint
	return &ep
}

// CashFlowStatements 为 PRO 现金流量表，只注册本人有权查询的范围。
const CashFlowStatements Product = "cash_flow"

var cashFlowStatementEndpoint = guanchao.NewEndpoint[ReportQuery, Report]("finance.cash_flow", ReportQuery.describe)

// CashFlowStatementEndpoint 按证券、期末和报表范围取得原报。
func CashFlowStatementEndpoint() *guanchao.Endpoint[ReportQuery, Report] {
	ep := *cashFlowStatementEndpoint
	return &ep
}

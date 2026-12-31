package finance

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Account 是通用货币科目。不将行业专用科目或同名异义项目猜成某个通用口径。
type Account string

const (
	Cash               Account = "cash"                // 货币资金，与现金及现金等价物余额分开。
	Receivables        Account = "receivables"         // 应收账款。
	Inventory          Account = "inventory"           // 存货。
	CurrentAssets      Account = "current_assets"      // 流动资产。
	FixedAssets        Account = "fixed_assets"        // 固定资产。
	Assets             Account = "assets"              // 资产总计。
	ShortLoans         Account = "short_loans"         // 短期借款。
	Payables           Account = "payables"            // 应付账款。
	CurrentLiabilities Account = "current_liabilities" // 流动负债。
	LongLoans          Account = "long_loans"          // 长期借款。
	Liabilities        Account = "liabilities"         // 负债合计。
	ShareCapital       Account = "share_capital"       // 股本账面金额，不表示股数。
	Equity             Account = "equity"              // 所有者权益合计。
	ParentEquity       Account = "parent_equity"       // 归属于母公司所有者的权益。
	MinorityEquity     Account = "minority_equity"     // 少数股东权益。

	TotalRevenue     Account = "total_revenue"     // 营业总收入。
	Revenue          Account = "revenue"           // 营业收入。
	Cost             Account = "cost"              // 营业成本。
	SellingExpenses  Account = "selling_expenses"  // 销售费用。
	AdminExpenses    Account = "admin_expenses"    // 管理费用。
	ResearchExpenses Account = "research_expenses" // 研发费用。
	FinanceExpenses  Account = "finance_expenses"  // 财务费用。
	OperatingProfit  Account = "operating_profit"  // 营业利润。
	ProfitBeforeTax  Account = "profit_before_tax" // 利润总额。
	IncomeTax        Account = "income_tax"        // 所得税费用。
	NetProfit        Account = "net_profit"        // 净利润。
	ParentProfit     Account = "parent_profit"     // 归属于母公司所有者的净利润。
	MinorityProfit   Account = "minority_profit"   // 少数股东损益。

	OperatingCash  Account = "operating_cash"  // 经营活动产生的现金流量净额。
	InvestingCash  Account = "investing_cash"  // 投资活动产生的现金流量净额。
	FinancingCash  Account = "financing_cash"  // 筹资活动产生的现金流量净额。
	ExchangeEffect Account = "exchange_effect" // 汇率变动对现金及现金等价物的影响。
	NetCashChange  Account = "net_cash_change" // 现金及现金等价物净增加额。
	OpeningCash    Account = "opening_cash"    // 期初现金及现金等价物。
	ClosingCash    Account = "closing_cash"    // 期末现金及现金等价物。
)

// Nature 指明期间流量或时点余额。
type Nature string

const (
	Flow    Nature = "flow"    // 期间流量，可加性还需期间和口径相容。
	Opening Nature = "opening" // 期初余额。
	Closing Nature = "closing" // 期末余额。
)

type definition struct {
	kind   Kind
	nature Nature
	label  string
}

var accounts = map[Account]definition{
	Cash:               {BalanceSheet, Closing, "货币资金"},
	Receivables:        {BalanceSheet, Closing, "应收账款"},
	Inventory:          {BalanceSheet, Closing, "存货"},
	CurrentAssets:      {BalanceSheet, Closing, "流动资产合计"},
	FixedAssets:        {BalanceSheet, Closing, "固定资产"},
	Assets:             {BalanceSheet, Closing, "资产总计"},
	ShortLoans:         {BalanceSheet, Closing, "短期借款"},
	Payables:           {BalanceSheet, Closing, "应付账款"},
	CurrentLiabilities: {BalanceSheet, Closing, "流动负债合计"},
	LongLoans:          {BalanceSheet, Closing, "长期借款"},
	Liabilities:        {BalanceSheet, Closing, "负债合计"},
	ShareCapital:       {BalanceSheet, Closing, "股本"},
	Equity:             {BalanceSheet, Closing, "所有者权益合计"},
	ParentEquity:       {BalanceSheet, Closing, "归属于母公司所有者权益合计"},
	MinorityEquity:     {BalanceSheet, Closing, "少数股东权益"},
	TotalRevenue:       {IncomeStatement, Flow, "营业总收入"},
	Revenue:            {IncomeStatement, Flow, "营业收入"},
	Cost:               {IncomeStatement, Flow, "营业成本"},
	SellingExpenses:    {IncomeStatement, Flow, "销售费用"},
	AdminExpenses:      {IncomeStatement, Flow, "管理费用"},
	ResearchExpenses:   {IncomeStatement, Flow, "研发费用"},
	FinanceExpenses:    {IncomeStatement, Flow, "财务费用"},
	OperatingProfit:    {IncomeStatement, Flow, "营业利润"},
	ProfitBeforeTax:    {IncomeStatement, Flow, "利润总额"},
	IncomeTax:          {IncomeStatement, Flow, "所得税费用"},
	NetProfit:          {IncomeStatement, Flow, "净利润"},
	ParentProfit:       {IncomeStatement, Flow, "归属于母公司所有者的净利润"},
	MinorityProfit:     {IncomeStatement, Flow, "少数股东损益"},
	OperatingCash:      {CashFlowStatement, Flow, "经营活动产生的现金流量净额"},
	InvestingCash:      {CashFlowStatement, Flow, "投资活动产生的现金流量净额"},
	FinancingCash:      {CashFlowStatement, Flow, "筹资活动产生的现金流量净额"},
	ExchangeEffect:     {CashFlowStatement, Flow, "汇率变动对现金及现金等价物的影响"},
	NetCashChange:      {CashFlowStatement, Flow, "现金及现金等价物净增加额"},
	OpeningCash:        {CashFlowStatement, Opening, "期初现金及现金等价物余额"},
	ClosingCash:        {CashFlowStatement, Closing, "期末现金及现金等价物余额"},
}

// Kind 返回科目所属的报表。未知科目返回空值。
func (a Account) Kind() Kind { return accounts[a].kind }

// Nature 返回科目的期间属性。未知科目返回空值。
func (a Account) Nature() Nature { return accounts[a].nature }

// Label 返回通用科目名。原始字段保存在每条 Line 内。
func (a Account) Label() string { return accounts[a].label }

var (
	// ErrUnmapped 表示没有明确字段映射或缺少更名依据。
	ErrUnmapped = errors.New("unmapped financial line")
	// ErrLineConflict 表示同表同列的字段有歧义或同一科目的多行冲突。
	ErrLineConflict = errors.New("conflicting financial lines")
	// ErrMissingLine 表示表中没有给出该行，不能当作已披露的空值。
	ErrMissingLine = errors.New("financial line not supplied")
	// ErrIncomparable 表示口径、期间或币种不匹配。
	ErrIncomparable = errors.New("incomparable financial inputs")
)

// Column 表明实际取数列，不按列的位置推断语义。
type Column string

const (
	Current       Column = "current"        // 报告本期或本期的时点。
	Comparative   Column = "comparative"    // 独立列明的比较期或比较时点。
	SingleQuarter Column = "single_quarter" // 报表直接提供的本季流量。
)

// Absence 记录已提供行的缺数原因，实际数值包括零时留空。
type Absence string

const (
	Blank         Absence = "blank"          // 原格为空。
	Undisclosed   Absence = "undisclosed"    // 明确未披露。
	NotApplicable Absence = "not_applicable" // 明确不适用。
)

// Line 是用户选取的一项来源字段。Label 和 Raw 原样保留，金额按原值的符号录入。
// 对于比较列和单季列，必须显式给出期间。时点余额以同日起止表示。
// Account 留空时只按通用名精确匹配，更名时显式给出科目与 Mapping 依据。
type Line struct {
	Account  Account
	Label    string
	Mapping  string
	Column   Column
	Period   model.DateRange
	Raw      string
	Unit     model.Unit
	Currency model.Currency
	Absence  Absence
}

// MarshalJSON 省略来源中未单列的期间。已解析的期间在 Item.Period 中单独提供。
func (l Line) MarshalJSON() ([]byte, error) {
	type fields Line
	var period *model.DateRange
	if l.Period != (model.DateRange{}) {
		period = &l.Period
	}
	return json.Marshal(struct {
		fields
		Period *model.DateRange `json:",omitempty"`
	}{fields(l), period})
}

// Item 同时保留来源、已核对的科目和期间。Amount 为空时须读取 Source.Absence。
type Item struct {
	Account Account
	Period  model.DateRange
	Source  Line
	Amount  *model.Conversion `json:",omitempty"`
}

func resolveAccount(kind Kind, line Line) (Account, error) {
	var known Account
	for account, d := range accounts {
		if line.Label == d.label {
			known = account
			break
		}
	}
	if known != "" {
		if known.Kind() != kind || line.Account != "" && line.Account != known {
			return "", ErrLineConflict
		}
		return known, nil
	}
	if strings.TrimSpace(line.Label) == "" || line.Account.Kind() != kind || strings.TrimSpace(line.Mapping) == "" {
		return "", ErrUnmapped
	}
	return line.Account, nil
}

func resolvePeriod(report model.DateRange, nature Nature, line Line) (model.DateRange, error) {
	period := line.Period
	switch line.Column {
	case Current:
		want := report
		if nature == Closing {
			want.Start = want.End
		}
		if nature == Opening {
			want.End = want.Start
		}
		if period == (model.DateRange{}) || period == want {
			return want, nil
		}
	case Comparative:
		if period.Validate() == nil && period.End < report.End && (nature == Flow || period.Start == period.End) {
			return period, nil
		}
	case SingleQuarter:
		if nature == Flow && period.Validate() == nil && period.End == report.End && report.Contains(period.Start) {
			return period, nil
		}
	}
	return model.DateRange{}, ErrIncomparable
}

func mapItem(f Filing, line Line) (Item, error) {
	a, err := resolveAccount(f.Kind, line)
	if err != nil {
		return Item{}, err
	}
	item := Item{Account: a, Source: line}
	item.Period, err = resolvePeriod(f.Report.Period, a.Nature(), line)
	if err != nil {
		return item, err
	}
	switch line.Absence {
	case Blank, Undisclosed, NotApplicable:
		// 即使带有缺失标记，也不能把真实金额（包括 0）抹掉。
		if _, err := model.ParseDecimal(strings.TrimSpace(line.Raw)); err == nil || errors.Is(err, model.ErrDecimalOverflow) {
			return item, model.ErrInvalidValue
		}
		if line.Absence == Blank && strings.TrimSpace(line.Raw) != "" {
			return item, model.ErrInvalidValue
		}
		return item, nil
	case "":
		if strings.TrimSpace(line.Raw) == "" {
			item.Source.Absence = Blank
			return item, nil
		}
	default:
		return item, model.ErrInvalidValue
	}
	if line.Currency != f.Report.Currency {
		return item, model.ErrInvalidCurrency
	}
	value, err := model.ParseValue(line.Raw, line.Unit, line.Currency)
	if err != nil {
		return item, err
	}
	conversion, err := value.Convert(model.UnitCurrency, nil)
	if err != nil {
		return item, err
	}
	item.Amount = &conversion
	return item, nil
}

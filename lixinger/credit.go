package lixinger

import (
	"encoding/json"
	"strings"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	// MoneySupply 是大陆货币供应量产品。
	MoneySupply Product = "money-supply"
	// SocialFinancing 是大陆社会融资规模产品。
	SocialFinancing Product = "social-financing"
	// RMBLoans 是人民币贷款产品，不能用社融分项代替。
	RMBLoans Product = "rmb-loans"
)

// ReportedCredit 是大陆金融月度原报。Month 为北京时间观察月（YYYY-MM）。
// Expression 保留来源表达式，不推断年初累计、统计范围版本或发布时间。
type ReportedCredit struct {
	Product    Product
	Metric     string
	Item       string
	Expression string
	Date       model.Date
	Month      string
	Zone       string
	Echoed     bool
	Raw        model.Decimal
}

// Normalize 按持有人确认的原报单位换算。金额需明确币种并转为该币种的主单位。
// 同比与环比不填币种，转为百分值。不从数字大小猜倍率或换汇。
func (r ReportedCredit) Normalize(unit model.Unit, currency model.Currency) (model.Conversion, error) {
	to := model.UnitPercent
	if r.Expression == "c" || r.Expression == "t" {
		to = model.UnitCurrency
	}
	return (model.Value{Number: &r.Raw, Unit: unit, Currency: currency}).Convert(to, nil)
}

func creditProduct(item string) Product {
	switch item {
	case "m0", "m1", "m2":
		return MoneySupply
	case "sf", "sf_rmbl", "sf_fl", "sf_el", "sf_tl", "sf_ubc", "sf_nf_cb", "sf_gb", "sf_nfef_dsm", "sf_abs_dfi", "sf_lwo":
		return SocialFinancing
	case "rmb_l", "rmb_d_l", "rmb_o_l", "rmb_h_l", "rmb_h_s_l", "rmb_h_ml_l", "rmb_nfeg_l", "rmb_nfeg_s_l", "rmb_nfeg_ml_l", "rmb_nfeg_p_f", "rmb_nfeg_f_l", "rmb_nfeg_ta_l", "rmb_nbfo_l":
		return RMBLoans
	}
	return ""
}

func creditEndpoint(name string, p Product) *gc.Endpoint[MacroQuery, ReportedCredit] {
	return macroEndpoint[ReportedCredit](name, "month", func(metric string) bool {
		tail, ok := strings.CutPrefix(metric, "m.")
		item, expr, _ := strings.Cut(tail, ".")
		if !ok || creditProduct(item) != p {
			return false
		}
		switch expr {
		case "t", "t_y2y", "t_c2c", "c", "c_y2y", "c_c2c":
			return true
		}
		return false
	})
}

var moneySupplyEP = creditEndpoint("macro.reported_money", MoneySupply)
var socialFinancingEP = creditEndpoint("macro.reported_financing", SocialFinancing)
var rmbLoansEP = creditEndpoint("macro.reported_loans", RMBLoans)

// MoneySupplyEndpoint 查询大陆 M0、M1 和 M2 月频指标。
func MoneySupplyEndpoint() *gc.Endpoint[MacroQuery, ReportedCredit] { ep := *moneySupplyEP; return &ep }

// SocialFinancingEndpoint 查询社融总额及各分项的月频指标。
func SocialFinancingEndpoint() *gc.Endpoint[MacroQuery, ReportedCredit] {
	ep := *socialFinancingEP
	return &ep
}

// RMBLoansEndpoint 查询人民币贷款总额及各分项的月频指标。
func RMBLoansEndpoint() *gc.Endpoint[MacroQuery, ReportedCredit] { ep := *rmbLoansEP; return &ep }

func registerCredit(c *gc.Client, p Product) error {
	var ep *gc.Endpoint[MacroQuery, ReportedCredit]
	switch p {
	case MoneySupply:
		ep = moneySupplyEP
	case SocialFinancing:
		ep = socialFinancingEP
	case RMBLoans:
		ep = rmbLoansEP
	}
	return registerMacro(c, p, ep, "month", readCredit)
}

func readCredit(day model.Date, fields map[string]json.RawMessage) (metricReader[ReportedCredit], error) {
	var items map[string]json.RawMessage
	if m := fields["m"]; len(m) > 0 && json.Unmarshal(m, &items) != nil {
		return nil, model.ErrProtocol
	}
	// 逐项解码，单个项目格式错误不丢弃同月其他项目。
	data := make(map[string]map[string]json.RawMessage)
	for item, b := range items {
		if creditProduct(item) == "" || string(b) == "null" {
			continue
		}
		var obj map[string]json.RawMessage
		if json.Unmarshal(b, &obj) != nil {
			obj = nil
		}
		data[item] = obj
	}
	return func(metric string) (ReportedCredit, error) {
		item, expr, _ := strings.Cut(metric[2:], ".")
		obj, ok := data[item]
		if ok && obj == nil {
			return ReportedCredit{}, model.ErrProtocol
		}
		n, err := decimal(obj[expr])
		if err != nil {
			return ReportedCredit{}, err
		}
		if n == nil {
			return ReportedCredit{}, model.ErrNotCovered
		}
		return ReportedCredit{Product: creditProduct(item), Metric: metric, Item: item, Expression: expr, Date: day, Month: string(day[:7]), Zone: zone, Echoed: len(fields["areaCode"]) > 0, Raw: *n}, nil
	}, nil
}

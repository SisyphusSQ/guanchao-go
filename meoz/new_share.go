package meoz

import (
	"encoding/json"
	"io"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/internal/stocklist"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// NewShare 保留 new_share 所报的一轮发行与申购资料。日期仅按来源标注，
// 不证明计划已执行、曾经延期或何时首次可见。ListedDate 为空时不能推断具体原因。
type NewShare struct {
	ID                  model.InstrumentID
	Symbol              string // 原始股票代码，含场所后缀。
	Zone                string
	Name                *string
	SubscriptionCode    *string
	SubscriptionDate    model.Date
	ListedDate          model.Date  `json:",omitempty"`
	IssuePrice          model.Value // 每股人民币元。
	SubscriptionLimit   model.Value // 股。
	BallotRate          model.Value // 网上中签率，百分数。
	IssueQuantity       model.Value // 股。
	OnlineIssueQuantity model.Value // 股。
	PE                  RawPE       // 发行市盈率原数。
	IndustryPE          RawPE       // 行业市盈率原数。
}

// RawPE 保留来源所报的市盈率数字或缺失原因，未确认单位和数值尺度，不作换算。
type RawPE struct {
	Number  *model.Decimal    `json:"number"`
	Missing model.MissingKind `json:"missing,omitempty"`
}

const shareFields = "symbol,name,market,subscription_code,subscription_date,issue_price,listed_date," +
	"subscription_limit,ballot_rate,issue_quantity,online_issue_quantity,pe,industry_pe"

// ReadNewShares 离线读取 new_share 默认十三列，按申购日期定位。
// Limit 为零时用 200，最大 6000。空表未覆盖，非空页读满或偏移非零时报告 ErrPageBoundary。
func ReadNewShares(r io.Reader, p Page) (model.Result[NewShare], error) {
	m := matrix[NewShare]{
		source:       "meoz.new_share",
		fields:       strings.Split(shareFields, ","),
		defaultLimit: 200, maxLimit: 6000, decode: decodeNewShare,
	}
	return m.read(r, p)
}

func (s NewShare) rowScope() (*model.InstrumentID, model.Date, bool) {
	missing := s.Name == nil || s.SubscriptionCode == nil || s.ListedDate == "" || s.IssuePrice.Number == nil ||
		s.SubscriptionLimit.Number == nil || s.BallotRate.Number == nil || s.IssueQuantity.Number == nil ||
		s.OnlineIssueQuantity.Number == nil || s.PE.Number == nil || s.IndustryPE.Number == nil
	return &s.ID, s.SubscriptionDate, missing
}

func decodeNewShare(raw json.RawMessage, cols map[string]int) (NewShare, error) {
	var v []json.RawMessage
	if json.Unmarshal(raw, &v) != nil || len(v) != len(cols) {
		return NewShare{}, model.ErrData
	}
	return decodeShareCells(v, cols)
}

func decodeShareCells(v []json.RawMessage, cols map[string]int) (NewShare, error) {
	var s NewShare
	var market, subscription string
	var listed *string
	for _, f := range []struct {
		name string
		dst  any
	}{
		{"symbol", &s.Symbol}, {"name", &s.Name}, {"market", &market},
		{"subscription_code", &s.SubscriptionCode}, {"subscription_date", &subscription}, {"listed_date", &listed},
	} {
		if json.Unmarshal(v[cols[f.name]], f.dst) != nil {
			return s, model.ErrData
		}
	}
	code, _, _ := strings.Cut(s.Symbol, ".")
	id, err := stocklist.ID(s.Symbol, market, code)
	if err != nil {
		return s, err
	}
	s.ID = id
	s.Zone = "Asia/Shanghai"
	if s.Name != nil && strings.TrimSpace(*s.Name) == "" || s.SubscriptionCode != nil && strings.TrimSpace(*s.SubscriptionCode) == "" {
		return s, model.ErrData
	}
	s.SubscriptionDate, err = compactDate(subscription)
	if err != nil {
		return s, err
	}
	if listed != nil {
		s.ListedDate, err = compactDate(*listed)
		if err != nil || s.ListedDate < s.SubscriptionDate {
			return s, model.ErrData
		}
	}

	for _, f := range []struct {
		name string
		dst  *model.Value
		unit model.Unit
	}{
		{"issue_price", &s.IssuePrice, model.UnitCurrency}, {"subscription_limit", &s.SubscriptionLimit, model.UnitShare},
		{"ballot_rate", &s.BallotRate, model.UnitPercent}, {"issue_quantity", &s.IssueQuantity, model.UnitShare},
		{"online_issue_quantity", &s.OnlineIssueQuantity, model.UnitShare},
	} {
		cell := string(v[cols[f.name]])
		f.dst.Unit = f.unit
		if f.unit == model.UnitCurrency {
			f.dst.Currency = model.CurrencyCNY
		}
		if cell == "null" {
			f.dst.Missing = model.MissingEmpty
			continue
		}
		n, err := (table.Cell{Raw: cell}).Decimal()
		if err != nil {
			return s, err
		}
		if f.unit == model.UnitCurrency && n.Sign() <= 0 || f.unit == model.UnitShare && n.Sign() < 0 ||
			f.unit == model.UnitPercent && (n.Sign() < 0 || n.Cmp(model.DecimalFromInt(100)) > 0) {
			return s, model.ErrInvalidValue
		}
		f.dst.Number = &n
	}
	for name, dst := range map[string]*RawPE{"pe": &s.PE, "industry_pe": &s.IndustryPE} {
		cell := string(v[cols[name]])
		if cell == "null" {
			dst.Missing = model.MissingEmpty
			continue
		}
		n, err := (table.Cell{Raw: cell}).Decimal()
		if err != nil {
			return s, err
		}
		dst.Number = &n
	}
	return s, nil
}

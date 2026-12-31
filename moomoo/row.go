package moomoo

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// Bounds 为来源计划上下限。金额和价格以人民币元计，数量以股计。空指针表示未披露。
type Bounds struct {
	Floor, Ceiling *model.Decimal
}

// Buyback 记录来源原报。ID 与 Symbol 来自单股请求，非逐行回显。
// 日期为上海市场日，不能当作实际披露时刻或入账凭证。已回购数没有期间/累计和费用证据。
type Buyback struct {
	ID                                                          model.InstrumentID
	Symbol, Zone                                                string
	Proposal, Approved, Start, End, Payment, Change, Registered model.Date `json:",omitempty"`
	Progress, Seller, Mode, ShareType                           string
	// Shares 以股计，Amount 以人民币元计，Percent 为占总股本的百分值。
	Shares, Amount, Percent                    *model.Decimal
	PlannedShares, PlannedAmount, PlannedPrice Bounds
}

// ErrConflict 表示原报内部日期或区间冲突，不能拿来确认实施。
var ErrConflict = errors.New("moomoo: inconsistent buyback report")

type rawRow struct {
	Proposal       *int64          `json:"advance_date"`
	ProposalText   *string         `json:"advance_date_str"`
	Approved       *int64          `json:"meet_pass_date"`
	ApprovedText   *string         `json:"meet_pass_date_str"`
	Start          *int64          `json:"start_date"`
	StartText      *string         `json:"start_date_str"`
	End            *int64          `json:"end_date"`
	EndText        *string         `json:"end_date_str"`
	Payment        *int64          `json:"pay_date"`
	PaymentText    *string         `json:"pay_date_str"`
	Change         *int64          `json:"change_date"`
	ChangeText     *string         `json:"change_date_str"`
	Registered     *int64          `json:"change_reg_date"`
	RegisteredText *string         `json:"change_reg_date_str"`
	Progress       string          `json:"event_proce_desc"`
	Seller         string          `json:"seller"`
	Mode           string          `json:"buy_back_mode"`
	ShareType      string          `json:"share_type"`
	Shares         json.RawMessage `json:"buy_back_sum"`
	Amount         json.RawMessage `json:"buy_back_money"`
	Percent        json.RawMessage `json:"percentage"`
	ValueLower     json.RawMessage `json:"value_floor"`
	ValueUpper     json.RawMessage `json:"value_ceiling"`
	PriceLower     json.RawMessage `json:"price_floor"`
	PriceUpper     json.RawMessage `json:"price_ceiling"`
	VolumeLower    json.RawMessage `json:"volume_floor"`
	VolumeUpper    json.RawMessage `json:"volume_ceiling"`
}

func marketDay(ms *int64, s *string) (model.Date, error) {
	var day model.Date
	var err error
	if ms != nil {
		day, err = model.DateAt(time.UnixMilli(*ms), "Asia/Shanghai")
		if err != nil {
			return "", err
		}
	}
	if s != nil {
		d, err := model.ParseDate(*s)
		if err != nil {
			return "", err
		}
		if day != "" && d != day {
			return "", ErrConflict
		}
		day = d
	}
	return day, nil
}

func (q BuybackQuery) decode(raw json.RawMessage) (Buyback, string, error) {
	var x rawRow
	if strictjson.DecodeExtensible(raw, &x) != nil {
		return Buyback{}, "record", model.ErrProtocol
	}
	v := Buyback{ID: q.ID, Symbol: q.symbol(), Zone: "Asia/Shanghai", Progress: x.Progress, Seller: x.Seller, Mode: x.Mode, ShareType: x.ShareType}
	observed := strings.TrimSpace(v.Progress) != ""
	for _, p := range []struct {
		name string
		ms   *int64
		date *string
		dest *model.Date
	}{
		{"advance_date", x.Proposal, x.ProposalText, &v.Proposal},
		{"meet_pass_date", x.Approved, x.ApprovedText, &v.Approved},
		{"start_date", x.Start, x.StartText, &v.Start},
		{"end_date", x.End, x.EndText, &v.End},
		{"pay_date", x.Payment, x.PaymentText, &v.Payment},
		{"change_date", x.Change, x.ChangeText, &v.Change},
		{"change_reg_date", x.Registered, x.RegisteredText, &v.Registered},
	} {
		d, err := marketDay(p.ms, p.date)
		if err != nil {
			return Buyback{}, p.name, err
		}
		*p.dest = d
		observed = observed || d != ""
	}
	for _, p := range []struct {
		name  string
		src   json.RawMessage
		dest  **model.Decimal
		whole bool
	}{
		{"buy_back_sum", x.Shares, &v.Shares, true},
		{"buy_back_money", x.Amount, &v.Amount, false},
		{"percentage", x.Percent, &v.Percent, false},
		{"value_floor", x.ValueLower, &v.PlannedAmount.Floor, false},
		{"value_ceiling", x.ValueUpper, &v.PlannedAmount.Ceiling, false},
		{"price_floor", x.PriceLower, &v.PlannedPrice.Floor, false},
		{"price_ceiling", x.PriceUpper, &v.PlannedPrice.Ceiling, false},
		{"volume_floor", x.VolumeLower, &v.PlannedShares.Floor, true},
		{"volume_ceiling", x.VolumeUpper, &v.PlannedShares.Ceiling, true},
	} {
		if p.src == nil || string(p.src) == "null" {
			continue
		}
		n, err := (table.Cell{Raw: string(p.src)}).Decimal()
		if err != nil {
			return Buyback{}, p.name, err
		}
		if n.Sign() < 0 || p.whole && !n.Rat().IsInt() {
			return Buyback{}, p.name, model.ErrInvalidValue
		}
		*p.dest = &n
		observed = true
	}
	if !observed {
		return Buyback{}, "record", model.ErrProtocol
	}
	// 两端均有原数时保留相互矛盾的值，不能擅自调换。
	if v.Start != "" && v.End != "" && v.Start > v.End {
		return v, "end_date", ErrConflict
	}
	for _, b := range []struct {
		name  string
		value Bounds
	}{{"volume", v.PlannedShares}, {"value", v.PlannedAmount}, {"price", v.PlannedPrice}} {
		if b.value.Floor != nil && b.value.Ceiling != nil && b.value.Floor.Cmp(*b.value.Ceiling) > 0 {
			return v, b.name, ErrConflict
		}
	}
	return v, "", nil
}

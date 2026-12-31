package lixinger

import (
	"context"
	"encoding/json"
	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// UnlockOutlooks 获取当前预计解除限售截面，不含历史实际执行。
const UnlockOutlooks Product = "hot/elr"

// UnlockOutlook 区分最近一期和未来一年合计，两者可能重叠。
// 日期是预计解除限售日，并非实际上市、公告或统计基准日。比例和市值仅保留
// 来源数值，未核实倍率、币种及价格时点。Absent 记录缺列，空数值为 nil。
type UnlockOutlook struct {
	ID                              model.InstrumentID
	Zone                            string
	Expected                        model.Date `json:",omitempty"`
	NextShares, YearShares          *model.Decimal
	NextRatio, YearRatio, YearValue *model.Decimal
	Absent                          []string `json:",omitempty"`
}

func current(id model.InstrumentID) (guanchao.Scope, error) {
	if id.Validate() != nil {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if !eligible(id) {
		return guanchao.Scope{}, model.ErrUnsupported
	}
	return guanchao.Scope{Market: id.Market, Venue: id.Venue, Asset: id.Asset, Granularity: "snapshot"}, nil
}

var outlookEP = guanchao.NewEndpoint[model.InstrumentID, UnlockOutlook]("equity.unlock_outlook", current)

// UnlockOutlookEndpoint 按单股返回最新预计解禁信息，不接收历史日期。
func UnlockOutlookEndpoint() *guanchao.Endpoint[model.InstrumentID, UnlockOutlook] {
	ep := *outlookEP
	return &ep
}

func fetchOutlook(ctx context.Context, id model.InstrumentID, cursor string) (guanchao.Page[UnlockOutlook], error) {
	return rows(ctx, UnlockOutlooks, Query{ID: id}, cursor, func(raw json.RawMessage) (UnlockOutlook, error) {
		var v UnlockOutlook
		var header struct {
			StockCode string
			Expected  string `json:"last_data_date"`
		}
		var fields map[string]json.RawMessage
		if strictjson.DecodeExtensible(raw, &header) != nil || json.Unmarshal(raw, &fields) != nil || header.StockCode == "" {
			return v, model.ErrProtocol
		}
		if header.StockCode != id.Code {
			return v, model.ErrData
		}
		d, err := date(header.Expected)
		if err != nil {
			return v, err
		}
		v = UnlockOutlook{ID: id, Zone: zone, Expected: d}
		for _, pair := range []struct {
			name  string
			dst   **model.Decimal
			whole bool
		}{
			{"srl_last", &v.NextShares, true}, {"elr_s_y1", &v.YearShares, true},
			{"srl_cap_r_last", &v.NextRatio, false}, {"elr_s_cap_r_y1", &v.YearRatio, false}, {"elr_mc_y1", &v.YearValue, false},
		} {
			if fields[pair.name] == nil {
				v.Absent = append(v.Absent, pair.name)
			}
			n, err := decimal(fields[pair.name])
			if err != nil {
				return v, err
			}
			if n != nil && (n.Sign() < 0 || pair.whole && !n.Rat().IsInt()) {
				return v, model.ErrData
			}
			*pair.dst = n
		}
		if v.NextShares == nil && v.YearShares == nil {
			return v, model.ErrProtocol
		}
		return v, nil
	})
}

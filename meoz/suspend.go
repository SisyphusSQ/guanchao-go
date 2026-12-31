package meoz

import (
	"encoding/json"
	"io"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Suspension 保存 suspend 的原始日内记录。Symbol 是六位裸码，须另按 Day 核实场所与证券。
// Type 仅 S（停牌）、R（复牌）或 nil（未提供）。Timing 不确定时保留原文或 nil。
// 报告时段、公告原因及已确认的实际恢复需分别核对。
type Suspension struct {
	Symbol string
	Day    model.Date
	Zone   string
	Type   *string
	Timing *string
}

const suspensionFields = "symbol,tradedate,suspend_type,suspend_timing"

// ReadSuspensions 离线读取 suspend 默认四列。该产品未声明分页，Limit 和 Offset 应留零。
// 空表返回 NotCovered。Complete 仅表示所给文件逐行字段齐备，不代表该日全市场覆盖。
func ReadSuspensions(r io.Reader, p Page) (model.Result[Suspension], error) {
	m := matrix[Suspension]{
		source: "meoz.suspend",
		fields: strings.Split(suspensionFields, ","),
		decode: decodeSuspension,
	}
	return m.read(r, p)
}

func (s Suspension) rowScope() (*model.InstrumentID, model.Date, bool) {
	return nil, s.Day, s.Type == nil || s.Timing == nil
}

func decodeSuspension(raw json.RawMessage, cols map[string]int) (Suspension, error) {
	var v []*string
	if json.Unmarshal(raw, &v) != nil || len(v) != len(cols) {
		return Suspension{}, model.ErrData
	}
	symbol, date := v[cols["symbol"]], v[cols["tradedate"]]
	if symbol == nil || len(*symbol) != 6 || strings.Trim(*symbol, "0123456789") != "" {
		return Suspension{}, model.ErrInvalidInstrumentID
	}
	if date == nil {
		return Suspension{}, model.ErrData
	}
	day, err := compactDate(*date)
	if err != nil {
		return Suspension{}, err
	}
	kind, timing := v[cols["suspend_type"]], v[cols["suspend_timing"]]
	if kind != nil && *kind != "S" && *kind != "R" || timing != nil && strings.TrimSpace(*timing) == "" {
		return Suspension{}, model.ErrData
	}
	return Suspension{Symbol: *symbol, Day: day, Zone: "Asia/Shanghai", Type: kind, Timing: timing}, nil
}

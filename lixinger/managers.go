package lixinger

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// FundManagers 是单次按来源代码读取的公募基金历任经理产品。
const FundManagers Product = "fund/manager"

// FundManager 原样保留来源经理代码。未给 Departure 时不能推定仍在任。
// Row 是入口对应 managers 数组从一开始的行号，不是版本或任期标识。
type FundManager struct {
	Code, Name  string
	Appointment model.Date
	Departure   model.Date `json:",omitempty"`
	Row         int
}

// FundManagerHistory 是本次获取的来源历史清单。Code 为响应基金原码。
// 主代码和子代码可能返回相同名单，不据此判断人员身份、活动数量或公开日期。
type FundManagerHistory struct {
	Code, Zone string
	Managers   []FundManager
}

var managerEndpoint = guanchao.NewEndpoint[FundCodes, FundManagerHistory]("fund.reported_managers", FundCodes.describe)

// FundManagerEndpoint 按 1 至 100 个已确认基金原码读取历史清单，不自动扩展到其他份额。
func FundManagerEndpoint() *guanchao.Endpoint[FundCodes, FundManagerHistory] {
	ep := *managerEndpoint
	return &ep
}

func fetchManagers(ctx context.Context, codes FundCodes, cursor string) (guanchao.Page[FundManagerHistory], error) {
	var failures []model.Failure
	page, err := fundRows(ctx, FundManagers, FundQuery{Codes: codes}, cursor, func(raw json.RawMessage, code string, _, row int, _ *int) (FundManagerHistory, error) {
		var x struct{ Managers []json.RawMessage }
		v := FundManagerHistory{Code: code, Zone: zone}
		if json.Unmarshal(raw, &x) != nil {
			return v, model.ErrProtocol
		}
		fail := func(i int, kind model.ErrorKind, cause error) {
			label := fmt.Sprintf("row.%d.managers", row)
			if i >= 0 {
				label += fmt.Sprintf(".%d", i+1)
			}
			failures = append(failures, model.Failure{Object: label, Coverage: model.Coverage{Market: model.MarketCN}, Err: model.NewError(kind, cause)})
		}
		if len(x.Managers) == 0 {
			fail(-1, model.ErrNotCovered, nil)
		}
		type key struct {
			code string
			day  model.Date
		}
		seen := map[key]bool{}
		for i, b := range x.Managers {
			var r struct{ Name, ManagerCode, AppointmentDate, DepartureDate string }
			if json.Unmarshal(b, &r) != nil {
				fail(i, model.ErrProtocol, nil)
				continue
			}
			start, e := date(r.AppointmentDate)
			end, e2 := date(r.DepartureDate)
			if e != nil || e2 != nil || end != "" && end < start {
				fail(i, model.ErrData, model.ErrInvalidTime)
				continue
			}
			if start == "" || strings.TrimSpace(r.ManagerCode) == "" || strings.TrimSpace(r.Name) == "" {
				fail(i, model.ErrNotCovered, nil)
				continue
			}
			k := key{r.ManagerCode, start}
			if seen[k] {
				fail(i, model.ErrData, guanchao.ErrKeyConflict)
			}
			seen[k] = true
			v.Managers = append(v.Managers, FundManager{Code: r.ManagerCode, Name: r.Name, Appointment: start, Departure: end, Row: i + 1})
		}
		return v, nil
	})
	if err != nil {
		return page, err
	}
	if len(failures) > 0 {
		page.Result.Failures = append(page.Result.Failures, failures...)
		if len(page.Result.Records) > 0 {
			page.Result.Completeness = model.Partial
		}
	}
	return page, nil
}

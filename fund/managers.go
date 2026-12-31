package fund

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ManagerTerm 是同一产品、一次任期的一版证据。TermID 跨版本不变，连任或再任分别编号。
// PersonID 只在本来源内使用，不由姓名生成。Published 记录本版实际公开时间。
// Departure 是已确认不再任职的第一日。未给离任时，ServedThrough 可记录本版明确确认的在任末日。
type ManagerTerm struct {
	TermID, PersonID, Name string
	Reference, Version     string
	Published              model.Publication
	Appointment            model.Date
	Departure              model.Date `json:",omitempty"`
	ServedThrough          model.Date `json:",omitempty"`
}

// ManagerHistory 保存一只已核实的境内基金产品的任免记录。Dates 是业务日期范围。
// 仅有完整的任免及更正公告覆盖依据时才填 Through，表示已收齐截至该时刻的版本。
type ManagerHistory struct {
	Source  string
	Product ProductID
	Dates   model.DateRange
	Through time.Time
	Terms   []ManagerTerm
}

// ManagerState 是已知任期相对指定业务日的状态。
type ManagerState string

const (
	ManagerUpcoming    ManagerState = "upcoming"    // 已公开，任职日尚未到达。
	ManagerServing     ManagerState = "serving"     // 已有证据确认在任。
	ManagerDeparted    ManagerState = "departed"    // 已达到离任生效日。
	ManagerUnconfirmed ManagerState = "unconfirmed" // 已到任，指定日在任情况无法确认。
)

// ManagerPosition 只保留截至查询时刻可知的一版。未披露离任日期也可能有当期在任证据。
type ManagerPosition struct {
	ManagerTerm
	Product        ProductID
	State          ManagerState
	DepartureKnown bool
}

// ErrManagerCoverage 表示无法确认公告已收齐或指定日的任职状态。
var ErrManagerCoverage = errors.New("fund: incomplete manager coverage")

func (v ManagerTerm) state(day model.Date) (ManagerState, error) {
	if strings.TrimSpace(v.TermID) == "" || strings.TrimSpace(v.PersonID) == "" || strings.TrimSpace(v.Name) == "" ||
		strings.TrimSpace(v.Version) == "" || strings.TrimSpace(v.Reference) == "" || v.Appointment.Validate() != nil ||
		v.Departure != "" && (v.Departure.Validate() != nil || v.Departure < v.Appointment) ||
		v.ServedThrough != "" && (v.ServedThrough.Validate() != nil || v.ServedThrough < v.Appointment || v.Departure != "" && v.ServedThrough >= v.Departure) {
		return "", model.ErrData
	}
	if v.ServedThrough != "" {
		span, err := v.Published.DatesIn("Asia/Shanghai")
		if err != nil || v.ServedThrough > span.End {
			return "", model.ErrInvalidTime
		}
	}
	switch {
	case day < v.Appointment:
		return ManagerUpcoming, nil
	case v.Departure != "" && day >= v.Departure:
		return ManagerDeparted, nil
	case v.Departure != "" || day == v.Appointment || day <= v.ServedThrough:
		return ManagerServing, nil
	default:
		return ManagerUnconfirmed, ErrManagerCoverage
	}
}

// Lookup 按任期选择截止时刻已知的最新整版。不同人员可以同时在任。
// 结果包括已宣布的待任、历史离任及未确定状态，只取在任人时请筛选 ManagerServing 并核对错误。
func (h ManagerHistory) Lookup(day model.Date, asOf time.Time) (model.Result[ManagerPosition], error) {
	var out model.Result[ManagerPosition]
	cov := model.Coverage{Market: model.MarketCN, Dates: &model.DateRange{Start: day, End: day}}
	meta := model.Provenance{Source: h.Source, Method: model.MethodCustom, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: cov}
	if strings.TrimSpace(string(h.Product)) == "" || h.Dates.Validate() != nil || meta.Validate() != nil || asOf.IsZero() {
		return out, model.ErrInvalidRequest
	}
	out.Meta = meta
	if !h.Dates.Contains(day) {
		out.Completeness = model.NotCovered
		return out, out.Err()
	}
	fail := func(label string, err error) {
		kind := model.ErrData
		if errors.Is(err, model.ErrTimeUncertain) || errors.Is(err, ErrManagerCoverage) {
			kind = model.ErrNotCovered
		}
		out.Failures = append(out.Failures, model.Failure{Coverage: cov, Object: label, Err: model.NewError(kind, err)})
	}
	if h.Through.IsZero() || h.Through.Before(asOf) {
		fail("coverage", ErrManagerCoverage)
	}
	byTerm := make(map[string][]ManagerTerm)
	var order []string
	for _, term := range h.Terms {
		rows := byTerm[term.TermID]
		if len(rows) == 0 {
			order = append(order, term.TermID)
		}
		if !slices.ContainsFunc(rows, func(x ManagerTerm) bool { return reflect.DeepEqual(term, x) }) {
			byTerm[term.TermID] = append(rows, term)
		}
	}
	serving := map[string]int{}
	for _, id := range order {
		rows := byTerm[id]
		times := make([]model.VersionTimes, len(rows))
		for i, r := range rows {
			times[i].Published = r.Published
		}
		i, err := model.LatestKnown(times, asOf)
		if err != nil {
			fail("publication", err)
			continue
		}
		if i < 0 {
			continue
		}
		v := rows[i]
		if slices.ContainsFunc(rows, func(other ManagerTerm) bool {
			ok, _ := other.Published.VisibleAt(asOf)
			return ok && other.PersonID != v.PersonID
		}) {
			fail("identity", model.ErrVersionConflict)
			continue
		}
		state, err := v.state(day)
		if err != nil {
			fail("tenure", err)
			if state == "" {
				continue
			}
		}
		if state == ManagerServing {
			if pos, exists := serving[v.PersonID]; exists {
				fail("overlap", model.ErrVersionConflict)
				out.Records[pos].Value.State = ManagerUnconfirmed
				state = ManagerUnconfirmed
			} else {
				serving[v.PersonID] = len(out.Records)
			}
		}
		v.Published = clonePublication(v.Published)
		pos := ManagerPosition{ManagerTerm: v, Product: h.Product, State: state, DepartureKnown: v.Departure != ""}
		out.Records = append(out.Records, model.Record[ManagerPosition]{Value: pos})
	}
	out.Completeness = model.Complete
	if len(out.Failures) > 0 {
		out.Completeness = model.Partial
		if len(out.Records) == 0 {
			out.Completeness = model.Failed
		}
	}
	return out, out.Err()
}

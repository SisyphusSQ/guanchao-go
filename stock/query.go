package stock

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Order 控制结果交易日的排列，默认升序。
type Order uint8

const (
	// Ascending 按交易日从早到晚排列。
	Ascending Order = iota
	// Descending 按交易日从晚到早排列。
	Descending
)

// DailyRequest 查询一只股票在日期闭区间内的未复权日线。
// Expected 是调用方另行确认的完整应有日期集。nil 不核日历，空切片明确预期无记录。
type DailyRequest struct {
	ID       model.InstrumentID
	Dates    model.DateRange
	Order    Order
	Expected []model.Date
}

// DailyConflict 单列同一交易日的不同记录，未选出任何一个作为权威值。
type DailyConflict struct {
	Date    model.Date
	Records []model.Record[DailyBar]
}

// DailyResult 的 Result 包含可直接使用的唯一记录及公共失败定位。
// Duplicates 仅列完全相同的多余记录。Gaps 仅表示预期日期未出现在本次返回中。
type DailyResult struct {
	Result          model.Result[DailyBar]
	Duplicates      []model.Record[DailyBar]
	Conflicts       []DailyConflict
	ExpectedChecked bool
	Gaps            []model.Date
}

// ErrInvalidDailyRow 表示适配器已收到并核实证券和交易日，但无法映射该行的字段。
// Failure 需同时指定该证券和单日范围。保留原错误，勿用于缺页或身份不明的记录。
var ErrInvalidDailyRow = errors.New("invalid daily row with known identity")

var daily = guanchao.NewEndpoint[DailyRequest, DailyInput]("stock.daily", dailyScope)

// DailyEndpoint 返回供注册、声明核对和取页使用的端点。单页仍是适配器原始映射，
// 请通过 QueryDaily 进行全区间校验、换算及同日归并。
func DailyEndpoint() *guanchao.Endpoint[DailyRequest, DailyInput] {
	ep := *daily
	return &ep
}

func dailyScope(q DailyRequest) (guanchao.Scope, error) {
	if err := q.ID.Validate(); err != nil {
		return guanchao.Scope{}, err
	}
	if q.ID.Asset != model.AssetStock || q.Order > Descending {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if err := q.Dates.Validate(); err != nil {
		return guanchao.Scope{}, err
	}
	seen := make(map[model.Date]bool, len(q.Expected))
	for _, d := range q.Expected {
		if d.Validate() != nil || !q.Dates.Contains(d) || seen[d] {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		seen[d] = true
	}
	return guanchao.Scope{Market: q.ID.Market, Venue: q.ID.Venue, Asset: q.ID.Asset, Granularity: "day", Dates: &q.Dates}, nil
}

// LimitDailyPage 供限条数的来源在返回 FetchPage 之前调用。maxRows 必须为正。
// 当末页正好触及上限且无其他终点证据时，返回可用记录和未确认覆盖的失败项。
// 上游报告截断时，即使是短页，适配器也应主动返回 Partial。
func LimitDailyPage(page guanchao.Page[DailyInput], maxRows int, confirmedEnd bool) (guanchao.Page[DailyInput], error) {
	if maxRows <= 0 {
		return guanchao.Page[DailyInput]{}, model.ErrInvalidRequest
	}
	r := &page.Result
	// 页码来源在客户端接收返回值后才生成 Next，适配器此处已能确认 More。
	hasNext := page.Next != "" || page.Info.More
	if len(r.Records) > maxRows || hasNext && confirmedEnd {
		return guanchao.Page[DailyInput]{}, model.ErrProtocol
	}
	r.Records = slices.Clone(r.Records)
	for i := range r.Records {
		r.Records[i].Value.pageLimit = maxRows
	}
	if r.Completeness == model.Complete && len(r.Failures) == 0 && len(r.Records) == maxRows && !hasNext && !confirmedEnd {
		r.Completeness = model.Partial
		r.Failures = []model.Failure{{Object: "source_limit", Coverage: r.Meta.Coverage, Err: model.NewError(model.ErrNotCovered, errors.Join(ErrSourceLimit, guanchao.ErrTruncated))}}
	}
	return page, nil
}

// QueryDaily 使用显式来源读取全部页。它不会隐式调整价格、查询日历或切换来源。
// 同日冲突只出现在 Conflicts，不填补缺日。发生错误时仍可检查可用部分。
func QueryDaily(ctx context.Context, c *guanchao.Client, selection guanchao.Selection, q DailyRequest) (DailyResult, error) {
	raw, readErr := guanchao.Query(ctx, c, DailyEndpoint(), selection, q)
	out := DailyResult{Result: model.Result[DailyBar]{
		Meta: raw.Meta, Completeness: raw.Completeness, Failures: slices.Clone(raw.Failures),
	}}
	expected := make(map[model.Date]bool, len(q.Expected))
	for _, day := range q.Expected {
		expected[day] = true
	}
	observed := make(map[model.Date]bool)
	// 客户端能核对市场、场所和资产。单票端点还须拒绝其他代码的失败项。
	for _, f := range raw.Failures {
		if f.Instrument == nil {
			continue
		}
		if *f.Instrument != q.ID {
			// 身份不符须拒绝整项，但不能抹掉来源同时报告的拒权或限流。
			return DailyResult{}, model.NewError(model.ErrProtocol, errors.Join(fieldError("id", model.ErrInvalidInstrumentID), readErr))
		}
		// 单日失败也可能是整页未取到。只有明确核实过行身份才计入已收到日期。
		if d := f.Coverage.Dates; d != nil && d.Start == d.End && errors.Is(f.Err, ErrInvalidDailyRow) {
			observed[d.Start] = true
			if q.Expected != nil && !expected[d.Start] {
				out.failure(q, d.Start, "unexpected_day", model.ErrData, ErrUnexpectedDay)
			}
		}
	}
	if raw.Completeness != model.Complete && raw.Completeness != model.Partial && len(observed) == 0 {
		return out, readErr
	}
	if raw.Completeness == model.Complete && len(raw.Records) == 0 && raw.Meta.Origin != model.OriginRaw {
		return DailyResult{}, model.NewError(model.ErrProtocol, fieldError("provenance", model.ErrInvalidResult))
	}

	out.ExpectedChecked = q.Expected != nil
	groups := make(map[model.Date][]model.Record[DailyBar])
	for _, r := range raw.Records {
		v := r.Value
		meta := raw.Meta
		if r.Meta != nil {
			meta = *r.Meta
		}
		if v.Date.Validate() != nil || !q.Dates.Contains(v.Date) {
			out.failure(q, "", "date", model.ErrProtocol, fieldError("date", model.ErrInvalidTime))
			continue
		}
		if v.ID != q.ID {
			out.failure(q, v.Date, "id", model.ErrProtocol, fieldError("id", model.ErrInvalidInstrumentID))
			continue
		}
		observed[v.Date] = true
		if meta.Origin != model.OriginRaw || meta.Coverage.Dates == nil || !meta.Coverage.Dates.Contains(v.Date) {
			out.failure(q, v.Date, "provenance", model.ErrProtocol, fieldError("provenance", model.ErrInvalidResult))
			continue
		}
		if out.ExpectedChecked && !expected[v.Date] {
			out.failure(q, v.Date, "unexpected_day", model.ErrData, ErrUnexpectedDay)
			continue
		}
		bar, err := NormalizeDaily(v)
		if err != nil {
			var field *FieldError
			name, kind := "daily", model.ErrData
			if errors.As(err, &field) {
				name = field.Field
			}
			if errors.Is(err, model.ErrUnsupported) {
				kind = model.ErrUnsupported
			}
			out.failure(q, v.Date, name, kind, err)
			continue
		}
		record := model.Record[DailyBar]{Value: bar, Meta: r.Meta}
		// 源精度、换算依据或完成标记不同都不能视为完全重复。
		// 采集时刻等页级元数据可以变化，保留在各自的记录上。
		if slices.ContainsFunc(groups[v.Date], func(other model.Record[DailyBar]) bool {
			return reflect.DeepEqual(other.Value, bar)
		}) {
			out.Duplicates = append(out.Duplicates, record)
		} else {
			groups[v.Date] = append(groups[v.Date], record)
		}
	}

	days := slices.Sorted(maps.Keys(groups))
	slices.SortStableFunc(out.Duplicates, func(a, b model.Record[DailyBar]) int {
		if q.Order == Descending {
			return cmp.Compare(b.Value.Date, a.Value.Date)
		}
		return cmp.Compare(a.Value.Date, b.Value.Date)
	})
	if q.Order == Descending {
		slices.Reverse(days)
	}
	for _, d := range days {
		records := groups[d]
		if len(records) > 1 {
			out.Conflicts = append(out.Conflicts, DailyConflict{Date: d, Records: records})
			out.failure(q, d, "conflict", model.ErrData, ErrConflict)
		} else {
			out.Result.Records = append(out.Result.Records, records[0])
		}
	}
	for d := range expected {
		if !observed[d] {
			out.Gaps = append(out.Gaps, d)
		}
	}
	slices.Sort(out.Gaps)
	if q.Order == Descending {
		slices.Reverse(out.Gaps)
	}
	for _, d := range out.Gaps {
		out.failure(q, d, "missing_day", model.ErrNotCovered, ErrMissingDay)
	}
	if len(out.Result.Failures) == len(raw.Failures) {
		return out, readErr
	}
	if raw.Completeness == model.Complete {
		out.Result.Completeness = model.Partial
		if len(out.Result.Records) == 0 {
			out.Result.Completeness = model.Failed
		}
	}
	return out, errors.Join(readErr, out.Result.Err())
}

func (out *DailyResult) failure(q DailyRequest, day model.Date, object string, kind model.ErrorKind, cause error) {
	dates := q.Dates
	if day != "" {
		dates = model.DateRange{Start: day, End: day}
	}
	out.Result.Failures = append(out.Result.Failures, model.Failure{
		Instrument: &q.ID, Object: object,
		Coverage: model.Coverage{Market: q.ID.Market, Dates: &dates},
		Err:      model.NewError(kind, cause),
	})
}

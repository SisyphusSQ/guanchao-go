package reconcile

import (
	"errors"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/longbridge"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/tdx"
)

const zone = "Asia/Shanghai"

// Validate 限定上海时区已结束的历史自然日。日历缺失可分析，但不能判作一致。
func (q Request) Validate() error {
	cutoff, err := model.DateAt(q.AsOf, zone)
	if err != nil || q.AsOf.IsZero() || q.AsOf.After(time.Now()) || q.ID.Validate() != nil || q.Dates.Validate() != nil || q.Dates.End >= cutoff {
		return model.ErrInvalidRequest
	}
	if q.Calendar != nil {
		c := q.Calendar.Info()
		if c.Market != q.ID.Market || c.Venue != q.ID.Venue || c.Zone != zone {
			return model.ErrInvalidRequest
		}
	}
	for d, ref := range q.Halted {
		if d.Validate() != nil || !q.Dates.Contains(d) || strings.TrimSpace(ref) == "" {
			return model.ErrInvalidRequest
		}
	}
	return nil
}

// Daily 按交易所当地自然日逐一核对，保留休市、未知和两侧均缺的数据。
// 两份 Bars 应直接取自 stock.QueryDaily，不传 Expected，以免丢失应报集之外的行。
func Daily(q Request, online Online, file File) (Report, error) {
	if err := q.Validate(); err != nil {
		return Report{}, err
	}
	s := online.Spec
	if err := s.Validate(); err != nil {
		return Report{}, model.NewError(model.ErrInvalidRequest, err)
	}
	if s.ID != q.ID || !s.FinalDates.Contains(q.Dates.Start) || !s.FinalDates.Contains(q.Dates.End) ||
		file.Layout != tdx.AShareDay32LE || file.Version == "" || online.Bars.Result.Meta.Source == file.Bars.Result.Meta.Source {
		return Report{}, model.ErrInvalidRequest
	}
	a, b := online.Bars.Result.Meta, file.Bars.Result.Meta
	builtin := a.Source == longbridge.Source && a.Method == model.MethodOnline && b.Source == tdx.Source && b.Method == model.MethodFile
	own := a.Method == model.MethodCustom && b.Method == model.MethodCustom &&
		a.Source != longbridge.Source && b.Source != longbridge.Source && a.Source != tdx.Source && b.Source != tdx.Source
	if !builtin && !own {
		return Report{}, model.ErrInvalidResult
	}
	r, index := newReport(q, false, nil)
	r.Spec, r.Layout = s, file.Layout
	if err := r.collect(index, online, file); err != nil {
		return Report{}, err
	}
	var readErr error
	if file.Raw.Completeness != model.Complete {
		readErr = file.Raw.Err()
	}
	return r.finish(online.Bars, file.Bars, readErr)
}

func newReport(q Request, snapshot bool, ends map[model.Date]time.Time) (Report, map[model.Date]int) {
	r := Report{ID: q.ID, Dates: q.Dates, AsOf: q.AsOf, Snapshot: snapshot}
	if q.Calendar != nil {
		info := q.Calendar.Info()
		r.Calendar = &info
	}
	index := make(map[model.Date]int)
	for date := q.Dates.Start; ; {
		day := Day{Date: date, Halt: q.Halted[date]}
		if q.Calendar == nil {
			day.CalendarError = calendar.ErrGap
		} else {
			d, err := q.Calendar.Lookup(date, q.AsOf)
			day.Status, day.CalendarVersion, day.CalendarError = d.Status, d.Version, err
			if ends != nil && err == nil && len(d.Sessions) > 0 {
				ends[date] = d.Sessions[len(d.Sessions)-1].Period.End
			}
			if snapshot && err == nil && strings.TrimSpace(d.Version) == "" {
				day.CalendarError = calendar.ErrGap
			}
		}
		if day.CalendarError != nil {
			r.UnknownDays++
		} else if day.Status == calendar.Open {
			r.OpenDays++
			if day.Halt == "" {
				day.Expected = true
				r.ExpectedDays++
			}
		}
		index[date] = len(r.Days)
		r.Days = append(r.Days, day)
		if date == q.Dates.End {
			break
		}
		// 已校验闭区间且未至末日，后继日期必定存在。
		date, _ = date.AddDays(1)
	}

	return r, index
}

func (r Report) finish(online, file stock.DailyResult, readErr error) (Report, error) {
	for i := range r.Days {
		if !r.review(&r.Days[i]) {
			r.Days[i].Unresolved = true
			r.UnresolvedDays++
		}
	}
	if r.ComparedDays == 0 || r.UnresolvedDays > 0 || r.Online.Completeness != model.Complete ||
		r.File.Completeness != model.Complete || readErr != nil {
		return r, errors.Join(ErrUnresolved, online.Result.Err(), file.Result.Err(), readErr)
	}
	return r, nil
}

// 整日停牌的依据只适用于开市日，不能用休市来解释个股停牌。
func (d *Day) haltConflict() bool {
	return d.CalendarError == nil && d.Halt != "" && d.Status != calendar.Open
}

func (r *Report) review(d *Day) bool {
	if d.Expected {
		d.Online.Missing = d.Online.Record == nil && len(d.Online.Conflicts) == 0
		d.File.Missing = d.File.Record == nil && len(d.File.Conflicts) == 0
	} else if d.CalendarError == nil {
		d.Unexpected = d.Online.Record != nil || d.File.Record != nil || len(d.Online.Conflicts)+len(d.File.Conflicts)+len(d.Records)+len(d.Observations) > 0
	}
	if r.Snapshot {
		d.checkIndependent()
		r.Online.count(d.Online)
		r.File.count(d.File)
	} else {
		d.checkOnline(r.Spec)
		d.checkFile(r.File.Version)
	}
	if d.CalendarError != nil || d.Unexpected || d.Online.Affected || d.File.Affected ||
		len(d.Online.Issues)+len(d.File.Issues)+len(d.Online.Conflicts)+len(d.File.Conflicts) > 0 {
		return false
	}
	if !d.Expected {
		return !d.haltConflict()
	}
	if d.Online.Missing || d.File.Missing {
		return false
	}
	before := r.Different
	if err := r.compare(d); err != nil {
		d.ComparisonError = err
		return false
	}
	r.ComparedDays++
	if d.Provisional {
		r.ProvisionalDays++
	}
	return r.Different == before
}

func (e *Entry) add(field, reason string) {
	e.Issues = append(e.Issues, Issue{Field: field, Reason: reason})
}

func (r *Report) collect(index map[model.Date]int, online Online, file File) error {
	for _, row := range online.Raw {
		i, ok := index[row.Date]
		if !ok || row.ID != r.ID {
			return model.ErrInvalidResult
		}
		r.Days[i].Observations = append(r.Days[i].Observations, row)
	}
	raw := file.Raw
	if err := raw.Validate(); err != nil {
		return err
	}
	m := file.Bars.Result.Meta
	if raw.Meta.Source != m.Source || raw.Meta.Method != m.Method || raw.Meta.Origin != model.OriginRaw ||
		raw.Meta.Coverage.Market != r.ID.Market || raw.Meta.Coverage.Dates == nil || m.Coverage.Dates == nil || *raw.Meta.Coverage.Dates != *m.Coverage.Dates {
		return model.ErrInvalidResult
	}
	for _, row := range raw.Records {
		v := row.Value
		i, ok := index[v.Input.Date]
		if !ok || v.Input.ID != r.ID {
			return model.ErrInvalidResult
		}
		if !belongsTo(row.Meta, raw.Meta, v.Input.Date) {
			r.Days[i].File.add("source", "provenance")
		}
		r.Days[i].Records = append(r.Days[i].Records, v)
	}
	r.Online.Rows, r.Online.Version = len(online.Raw), online.Spec.Version()
	r.File.Rows, r.File.Version = len(raw.Records), file.Version
	r.File.ReadCompleteness, r.File.ReadFailures = raw.Completeness, raw.Failures
	return r.group(index, online.Bars, file.Bars)
}

func (r *Report) group(index map[model.Date]int, online, file stock.DailyResult) error {
	if err := r.Online.group(r, index, online, func(d *Day) *Entry { return &d.Online }); err != nil {
		return err
	}
	return r.File.group(r, index, file, func(d *Day) *Entry { return &d.File })
}

func belongsTo(meta *model.Provenance, batch model.Provenance, date model.Date) bool {
	return meta == nil || meta.Validate() == nil && meta.Source == batch.Source && meta.Method == batch.Method &&
		meta.Origin == model.OriginRaw && meta.Coverage.Market == batch.Coverage.Market &&
		meta.Coverage.Dates != nil && meta.Coverage.Dates.Contains(date)
}

func (s *Source) group(r *Report, index map[model.Date]int, bars stock.DailyResult, entry func(*Day) *Entry) error {
	b := bars.Result
	if err := b.Validate(); err != nil {
		return err
	}
	m := b.Meta
	dates := m.Coverage.Dates
	if m.Origin != model.OriginRaw || m.Coverage.Market != r.ID.Market || dates == nil || !r.Dates.Contains(dates.Start) || !r.Dates.Contains(dates.End) {
		return model.ErrInvalidResult
	}
	s.Meta, s.Completeness, s.Failures = m, b.Completeness, b.Failures
	s.Unique, s.Duplicates, s.ConflictDays = len(b.Records), len(bars.Duplicates), len(bars.Conflicts)

	// 范围级错误只保存一次，按区间起止累计影响，不为每个日期复制整批失败项。
	changes := make([]int, len(r.Days)+1)
	for _, failures := range [][]model.Failure{s.Failures, s.ReadFailures} {
		for _, f := range failures {
			scope := f.Coverage.Dates
			if scope == nil || f.Coverage.Market != r.ID.Market || !r.Dates.Contains(scope.Start) || !r.Dates.Contains(scope.End) ||
				f.Instrument != nil && *f.Instrument != r.ID {
				return model.ErrInvalidResult
			}
			changes[index[scope.Start]]++
			changes[index[scope.End]+1]--
		}
	}
	active := 0
	for i := range r.Days {
		active += changes[i]
		d := &r.Days[i]
		entry(d).Affected = active > 0 || !dates.Contains(d.Date) || b.Completeness == model.NotCovered || b.Completeness == model.Failed ||
			s.ReadCompleteness == model.NotCovered || s.ReadCompleteness == model.Failed
	}

	if r.Snapshot {
		for _, gap := range bars.Gaps {
			i, ok := index[gap]
			if !ok {
				return model.ErrInvalidResult
			}
			entry(&r.Days[i]).add("date", "missing_day")
		}
	}
	checkSource := func(e *Entry, p *model.Provenance, date model.Date) {
		if !belongsTo(p, m, date) || r.Snapshot && p != nil &&
			(p.Precision != model.PrecisionDate || !dates.Contains(p.Coverage.Dates.Start) || !dates.Contains(p.Coverage.Dates.End)) {
			e.add("source", "provenance")
		}
	}
	for i := range b.Records {
		row := &b.Records[i]
		day, ok := index[row.Value.Date]
		if !ok || row.Value.ID != r.ID {
			return model.ErrInvalidResult
		}
		e := entry(&r.Days[day])
		if e.Record != nil {
			return model.ErrInvalidResult
		}
		e.Record = row
		checkSource(e, row.Meta, row.Value.Date)
	}
	for _, group := range bars.Conflicts {
		i, ok := index[group.Date]
		if !ok || len(group.Records) < 2 {
			return model.ErrInvalidResult
		}
		e := entry(&r.Days[i])
		if e.Record != nil || len(e.Conflicts) > 0 {
			return model.ErrInvalidResult
		}
		for _, row := range group.Records {
			if row.Value.ID != r.ID || row.Value.Date != group.Date {
				return model.ErrInvalidResult
			}
			checkSource(e, row.Meta, group.Date)
		}
		e.Conflicts = group.Records
	}
	for _, row := range bars.Duplicates {
		i, ok := index[row.Value.Date]
		if !ok || row.Value.ID != r.ID {
			return model.ErrInvalidResult
		}
		e := entry(&r.Days[i])
		checkSource(e, row.Meta, row.Value.Date)
		if r.Snapshot && e.Record == nil && len(e.Conflicts) == 0 {
			e.add("rows", "orphan_duplicate")
		}
		e.Duplicates = append(e.Duplicates, row)
	}
	return nil
}

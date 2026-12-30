package model

import (
	"errors"
	"fmt"
	"time"
)

// ErrTimeUncertain 表示缺乏足够的披露时间证据，不能给出严格历史结论。
var ErrTimeUncertain = errors.New("insufficient publication time precision")

// ErrVersionConflict 表示不同版本具有相同的确切发布时间，不能用输入顺序决定版本。
var ErrVersionConflict = errors.New("conflicting versions at the same publication time")

// Publication 二选一记录确切公开时刻，或仅有日期和发布地时区的披露。
// 不把日期级披露转换成一个假想的公开时刻。
type Publication struct {
	At   *Instant `json:"at,omitempty"`
	Day  Date     `json:"day,omitempty"`
	Zone string   `json:"zone,omitempty"`
}

// SameEvidence 判断两条记录能否确认具有相同的公开时间依据。
// 精确时刻按绝对时间比较，日期级须日期和时区均相同。缺失、无效或粒度不同均返回 false。
func (p Publication) SameEvidence(other Publication) bool {
	if p.At == nil && other.At == nil {
		if p.Day != other.Day || p.Zone != other.Zone {
			return false
		}
		_, err := p.window()
		return err == nil
	}
	if p.At == nil || other.At == nil {
		return false
	}
	left, err := p.window()
	if err != nil {
		return false
	}
	right, err := other.window()
	return err == nil && left.start.Equal(right.start)
}

// DatesIn 返回一次披露可能落入目标时区的日期闭区间。精确时刻只对应一天。
// 只有发布地日期时转换整个当地自然日，不把当天零点当作公布时刻。
func (p Publication) DatesIn(zone string) (DateRange, error) {
	w, err := p.window()
	if err != nil {
		return DateRange{}, err
	}
	first, err := DateAt(w.start, zone)
	if err != nil {
		return DateRange{}, err
	}
	last := first
	if w.end.After(w.start) {
		last, err = DateAt(w.end.Add(-time.Nanosecond), zone)
		if err != nil {
			return DateRange{}, err
		}
	}
	return DateRange{Start: first, End: last}, nil
}

// releaseWindow 的 start 和 end 只用于证明先后，不对外提供猜测的披露时刻。
// 确切时刻对应一个点；仅有日期时为整个当地自然日，右端不含。
type releaseWindow struct {
	start, end time.Time
}

func (p Publication) window() (releaseWindow, error) {
	if p.At != nil {
		if p.At.raw == "" || p.Day != "" || p.Zone != "" {
			return releaseWindow{}, fmt.Errorf("%w: ambiguous publication form", ErrInvalidTime)
		}
		t := p.At.Time()
		return releaseWindow{t, t}, nil
	}
	if p.Day == "" || p.Zone == "" {
		return releaseWindow{}, ErrTimeUncertain
	}
	loc, err := location(p.Zone)
	if err != nil {
		return releaseWindow{}, err
	}
	civil, err := p.Day.civil()
	if err != nil {
		return releaseWindow{}, err
	}
	y, m, d := civil.Date()
	start := time.Date(y, m, d, 0, 0, 0, 0, loc)
	end := time.Date(y, m, d+1, 0, 0, 0, 0, loc)
	// 个别地区在午夜跳时或跳过整天。边界不能证明覆盖完整自然日时，不推断先后。
	if start.Format(time.DateOnly) != string(p.Day) || start.Add(-time.Nanosecond).Format(time.DateOnly) == string(p.Day) ||
		end.Add(-time.Nanosecond).Format(time.DateOnly) != string(p.Day) || end.Format(time.DateOnly) == string(p.Day) {
		return releaseWindow{}, ErrTimeUncertain
	}
	return releaseWindow{start, end}, nil
}

func (w releaseWindow) visible(at time.Time) (bool, error) {
	if at.IsZero() {
		return false, fmt.Errorf("%w: missing information cutoff", ErrInvalidTime)
	}
	if at.Before(w.start) {
		return false, nil
	}
	if at.Before(w.end) {
		return false, ErrTimeUncertain
	}
	return true, nil
}

// VisibleAt 判断截至给定时刻能否确认已公开，包含精确发布时间本身。
// 日期级披露在该日内返回 ErrTimeUncertain，至下一当地自然日才确定可见。
func (p Publication) VisibleAt(asOf time.Time) (bool, error) {
	w, err := p.window()
	if err != nil {
		return false, err
	}
	return w.visible(asOf)
}

// VersionTimes 描述同一业务事实的一个版本。Effective 表达生效日，不能代替公开时间。
// 修订版保留首次公开 Published，另填本次修订的公开时间 Revised。
// Collected 仅记录取得时刻，永不用于决定历史可见性。
type VersionTimes struct {
	Effective Date
	Published Publication
	Revised   *Publication `json:",omitempty"`
	Collected *Instant     `json:",omitempty"`
}

func (v VersionTimes) release() (releaseWindow, error) {
	first, err := v.Published.window()
	if err != nil || v.Revised == nil {
		return first, err
	}
	revision, err := v.Revised.window()
	if err != nil {
		return releaseWindow{}, err
	}
	if revision.end.Before(first.start) || (revision.end.Equal(first.start) && revision.start.Before(revision.end)) {
		return releaseWindow{}, fmt.Errorf("%w: revision precedes publication", ErrInvalidTime)
	}
	return revision, nil
}

// VisibleAt 判断这个版本是否已公开，不判断它在某个业务日是否已生效。
func (v VersionTimes) VisibleAt(asOf time.Time) (bool, error) {
	w, err := v.release()
	if err != nil {
		return false, err
	}
	return w.visible(asOf)
}

// AvailableAt 判断截至 asOf，这一版是否既已公开，又已在指定来源可用。
// firstAvailable 是该来源首次提供该版本的时间证据，支持精确时刻或来源当地日期。
// 修订版需要自己的可用时间。缺少证据返回 ErrTimeUncertain，不使用 Collected 补值。
// 可用不证明当前用户已获权或已经取得该记录。
func (v VersionTimes) AvailableAt(asOf time.Time, firstAvailable Publication) (bool, error) {
	release, err := v.release()
	if err != nil {
		return false, err
	}
	source, err := firstAvailable.window()
	if err != nil {
		return false, err
	}
	// 取两个事件中较晚者的可能时间范围。任一事件尚未发生，便可确定不可用。
	if source.start.After(release.start) {
		release.start = source.start
	}
	if source.end.After(release.end) {
		release.end = source.end
	}
	return release.visible(asOf)
}

// LatestKnown 返回同一事实各版本中截止时刻最新可知版本的下标，无已知版本时为 -1, nil。
// 调用方按业务键分组并消除完全重复记录。不同精度导致最新版本无法排序时返回错误。
func LatestKnown(versions []VersionTimes, asOf time.Time) (int, error) {
	if asOf.IsZero() {
		return -1, fmt.Errorf("%w: missing information cutoff", ErrInvalidTime)
	}
	return latestVersion(versions, &asOf)
}

// LatestPublished 返回输入中披露时间最晚的版本下标，不以当前系统时间截断。
// 仅可传入有实际披露依据的版本。历史重放应使用 LatestKnown。
func LatestPublished(versions []VersionTimes) (int, error) {
	return latestVersion(versions, nil)
}

func latestVersion(versions []VersionTimes, asOf *time.Time) (int, error) {
	best := -1
	windows := make([]releaseWindow, len(versions))
	for i, version := range versions {
		w, err := version.release()
		if err != nil {
			return -1, fmt.Errorf("version %d: %w", i, err)
		}
		visible := true
		if asOf != nil {
			visible, err = w.visible(*asOf)
			if err != nil {
				return -1, fmt.Errorf("version %d: %w", i, err)
			}
		}
		windows[i] = w
		if visible && (best < 0 || w.start.After(windows[best].start)) {
			best = i
		}
	}
	if best < 0 {
		return -1, nil
	}
	// 较早开始的日期级披露可能覆盖多个精确时刻。只比较相邻两个版本会漏掉这种重叠。
	last := windows[best]
	for i, w := range windows {
		if i == best || asOf != nil && w.start.After(*asOf) {
			continue
		}
		if last.start.Before(w.end) || (last.start.Equal(w.start) && last.start.Before(last.end)) {
			return -1, ErrTimeUncertain
		}
		if last.start.Equal(w.start) {
			return -1, ErrVersionConflict
		}
	}
	return best, nil
}

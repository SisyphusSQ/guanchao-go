package macro

import (
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/admission"
	"github.com/SisyphusSQ/guanchao-go/model"
)

// EventStatus 描述截至查询时可知的状态。只有前三项可以出现在计划通知中。
type EventStatus string

const (
	Scheduled EventStatus = "scheduled"
	Delayed   EventStatus = "delayed"
	Canceled  EventStatus = "canceled"
	Released  EventStatus = "released"
	Revised   EventStatus = "revised"
)

// Notice 是一版日程通知。Known 是通知本身可见的时间，Planned 是计划发布的时间。
// 延期未定时保留上一次计划。取消时可给出被取消的原日期，已有旧计划时也可留空。
type Notice struct {
	Status         EventStatus
	Known, Planned model.Publication
	Reference      string
}

// Indication 按各自的可见时点保留来源报告的预期或前值。
// End 明确这个值所针对的观察期末，单位须与关联的指标定义一致。
type Indication struct {
	Source, Reference string
	Published         model.Publication
	End               model.Date
	Value             model.Value
}

// Event 用同一目录的序列键和观察期末定位唯一发布及所有后续修订。
// Notices 依通知公布时间递增排列。实际值只能来自 Catalog。
type Event struct {
	ID                     string
	Key                    Key
	End                    model.Date
	Notices                []Notice
	Expectations, Previous []Indication
}

// Calendar 用目录中各经济体自己的发布时区，不从交易日或节假日推算公布时间。
type Calendar struct {
	catalog *Catalog
	events  []Event
}

var ErrEvent = errors.New("inconsistent economic calendar event")

func copyPublication(p model.Publication) model.Publication {
	if p.At != nil {
		v := *p.At
		p.At = &v
	}
	return p
}

func (n Notice) clone() Notice {
	n.Known, n.Planned = copyPublication(n.Known), copyPublication(n.Planned)
	return n
}

func (i Indication) clone() Indication {
	i.Published = copyPublication(i.Published)
	if i.Value.Number != nil {
		v := *i.Value.Number
		i.Value.Number = &v
	}
	return i
}

func checkPublication(p model.Publication, zone string) error {
	if p.Day != "" && zone != "" && p.Zone != zone {
		return model.ErrInvalidTime
	}
	_, err := model.LatestPublished([]model.VersionTimes{{Published: p}})
	return err
}

func (n Notice) validate(zone string, prior *Notice) error {
	if strings.TrimSpace(n.Reference) == "" {
		return ErrEvent
	}
	if err := checkPublication(n.Known, ""); err != nil {
		return err
	}
	if prior != nil {
		last, err := model.LatestPublished([]model.VersionTimes{{Published: prior.Known}, {Published: n.Known}})
		if err != nil {
			return err
		}
		if last != 1 {
			return ErrEvent
		}
	}
	absent := n.Planned == (model.Publication{})
	switch n.Status {
	case Scheduled:
		if absent {
			return ErrEvent
		}
	case Delayed, Canceled:
		if absent && prior == nil {
			return ErrEvent
		}
	default:
		return ErrEvent
	}
	if !absent {
		return checkPublication(n.Planned, zone)
	}
	return nil
}

func (v Indication) validate(d Definition, end model.Date, expected bool) error {
	if strings.TrimSpace(v.Source) == "" || strings.TrimSpace(v.Reference) == "" || !d.Frequency.end(v.End) ||
		expected && v.End != end || !expected && v.End >= end {
		return ErrEvent
	}
	if err := checkPublication(v.Published, ""); err != nil {
		return err
	}
	if v.Value.Unit != d.Unit || v.Value.Currency != d.Currency {
		return model.ErrUnitMismatch
	}
	return v.Value.Validate()
}

func (e Event) prepare(seq sequence) (Event, error) {
	releases := seq.byEnd[e.End]
	if seq.Archive != Vintages {
		return Event{}, ErrArchive
	}
	if strings.TrimSpace(e.ID) == "" || !seq.Ends.Contains(e.End) || !seq.Frequency.end(e.End) ||
		len(e.Notices) == 0 && len(releases) == 0 {
		return Event{}, ErrEvent
	}
	out := Event{ID: e.ID, Key: e.Key, End: e.End}
	var prior *Notice
	for i, n := range e.Notices {
		if prior != nil && reflect.DeepEqual(*prior, n) {
			continue
		}
		if err := n.validate(seq.Zone, prior); err != nil {
			return Event{}, fmt.Errorf("notice %d: %w", i+1, err)
		}
		out.Notices = append(out.Notices, n.clone())
		prior = &out.Notices[len(out.Notices)-1]
	}
	if prior != nil && len(releases) > 0 {
		// 计划不能明确晚于首次公布。只有日期时允许计划与实际时间重叠。
		// 已取消的单独报告如另有数据披露，必须能证明取消在先。
		idx, err := model.LatestPublished([]model.VersionTimes{{Published: prior.Known}, {Published: releases[0].Published}})
		if err != nil && (prior.Status == Canceled || !errors.Is(err, model.ErrTimeUncertain) && !errors.Is(err, model.ErrVersionConflict)) {
			return Event{}, err
		}
		if err == nil && idx != 1 {
			return Event{}, ErrEvent
		}
	}
	for i, list := range [][]Indication{e.Expectations, e.Previous} {
		target := &out.Expectations
		if i == 1 {
			target = &out.Previous
		}
		for _, v := range list {
			if err := v.validate(seq.Definition, e.End, i == 0); err != nil {
				return Event{}, err
			}
			*target = append(*target, v.clone())
		}
	}
	return out, nil
}

// NewCalendar 关联自有目录和事件表。每个指标的同一期只有一个事件，日期调整不新建事件。
// 重复输入的同一行不增加事件数，身份冲突直接拒绝。
func NewCalendar(c *Catalog, input []Event) (*Calendar, error) {
	if c == nil || len(input) == 0 {
		return nil, model.ErrInvalidRequest
	}
	for _, d := range admission.Builtin().Entries() {
		if strings.EqualFold(c.source, d.Source) {
			return nil, model.ErrUnsupported
		}
	}
	type identity struct {
		k   Key
		end model.Date
	}
	ids := map[string]int{}
	seen := map[identity]bool{}
	cal := &Calendar{catalog: c}
	for i, e := range input {
		seq, ok := c.data[e.Key]
		if !ok {
			return nil, fmt.Errorf("event %d: %w", i+1, ErrUnknownSeries)
		}
		item, err := e.prepare(seq)
		if err != nil {
			return nil, fmt.Errorf("event %d: %w", i+1, err)
		}
		key := identity{e.Key, e.End}
		if j, dup := ids[e.ID]; dup {
			if reflect.DeepEqual(cal.events[j], item) {
				continue
			}
			return nil, model.ErrVersionConflict
		}
		if seen[key] {
			return nil, model.ErrVersionConflict
		}
		ids[e.ID] = len(cal.events)
		seen[key] = true
		cal.events = append(cal.events, item)
	}
	return cal, nil
}

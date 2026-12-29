package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
	_ "time/tzdata" // 在没有系统时区库的纯 Go 消费环境中也可解析 IANA 时区。
)

// ErrInvalidTime 表示日期、时区、时刻或区间无效。
var ErrInvalidTime = errors.New("invalid date, time or zone")

// Date 是公历业务日期，规范写法为 YYYY-MM-DD。有效值可直接比较先后，不含隐式时区。
type Date string

// ParseDate 只接受真实存在、四位正年份的规范日期。
func ParseDate(s string) (Date, error) {
	d := Date(s)
	if err := d.Validate(); err != nil {
		return "", err
	}
	return d, nil
}

func (d Date) civil() (time.Time, error) {
	t, err := time.Parse(time.DateOnly, string(d))
	if err != nil || t.Year() < 1 {
		return time.Time{}, fmt.Errorf("%w: expected YYYY-MM-DD", ErrInvalidTime)
	}
	return t, nil
}

// Validate 检查自行构造的日期。
func (d Date) Validate() error {
	_, err := d.civil()
	return err
}

// AddDays 按公历增加天数，不跳过休市日。
func (d Date) AddDays(days int) (Date, error) {
	t, err := d.civil()
	if err != nil {
		return "", err
	}
	// 任何跨越整个可表示日期域的增量都不可能有效。
	if days < -3652058 || days > 3652058 {
		return "", ErrInvalidTime
	}
	return ParseDate(t.AddDate(0, 0, days).Format(time.DateOnly))
}

// MarshalText 拒绝把缺失或不合法日期作为有效日期输出。
func (d Date) MarshalText() ([]byte, error) {
	if err := d.Validate(); err != nil {
		return nil, err
	}
	return []byte(d), nil
}

// UnmarshalText 解码规范日期，失败时保留原值。
func (d *Date) UnmarshalText(b []byte) error {
	v, err := ParseDate(string(b))
	if err == nil {
		*d = v
	}
	return err
}

// UnmarshalJSON 要求 JSON 字符串。可选日期用 *Date 表示。
func (d *Date) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("%w: expected date string", ErrInvalidTime)
	}
	return d.UnmarshalText([]byte(s))
}

func location(zone string) (*time.Location, error) {
	if zone == "" || zone == "Local" {
		return nil, fmt.Errorf("%w: specify an IANA time zone", ErrInvalidTime)
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, fmt.Errorf("%w: unknown time zone", ErrInvalidTime)
	}
	return loc, nil
}

// DateAt 返回指定时区的自然日，不据此推断交易日。
func DateAt(at time.Time, zone string) (Date, error) {
	loc, err := location(zone)
	if err != nil {
		return "", err
	}
	return ParseDate(at.In(loc).Format(time.DateOnly))
}

// DateRange 是包含首尾两个日期的闭区间。相等表示单日，空日期和反向区间均无效。
type DateRange struct {
	Start Date
	End   Date
}

// Validate 判断区间是否由两个有序日期组成。
func (r DateRange) Validate() error {
	if err := r.Start.Validate(); err != nil {
		return err
	}
	if err := r.End.Validate(); err != nil {
		return err
	}
	if r.End < r.Start {
		return fmt.Errorf("%w: reversed date range", ErrInvalidTime)
	}
	return nil
}

// Contains 在已验证的日期区间上判断业务日归属。
func (r DateRange) Contains(day Date) bool { return r.Start <= day && day <= r.End }

// TimeRange 表示左闭右开的绝对时间区间 [Start, End)，相等表示空区间。
type TimeRange struct {
	Start time.Time
	End   time.Time
}

// Validate 拒绝缺失端点和反向区间。
func (r TimeRange) Validate() error {
	if r.Start.IsZero() || r.End.IsZero() || r.End.Before(r.Start) {
		return fmt.Errorf("%w: missing or reversed time range", ErrInvalidTime)
	}
	return nil
}

// Contains 按绝对时间比较，连续区间的公共端点只属于后一段。
func (r TimeRange) Contains(at time.Time) bool {
	return !at.Before(r.Start) && at.Before(r.End)
}

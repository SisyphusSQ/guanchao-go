package model

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Instant 保存来源报告的绝对时刻、原始 UTC 偏移与小数位数。
// 时间先后用 Time 比较，不比较原始文本。
type Instant struct {
	at  time.Time
	raw string
}

var instantFormat = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,9})?(Z|[+-]([01][0-9]|2[0-3]):[0-5][0-9])$`)

// ParseInstant 读取含秒、明确 UTC 偏移的 RFC 3339 时刻，超过纳秒精度时拒绝截断。
func ParseInstant(s string) (Instant, error) {
	if !instantFormat.MatchString(s) || strings.HasSuffix(s, "-00:00") {
		return Instant{}, fmt.Errorf("%w: expected timestamp with known offset", ErrInvalidTime)
	}
	t, err := time.ParseInLocation(time.RFC3339Nano, s, time.UTC)
	if err != nil || t.Year() < 1 {
		return Instant{}, fmt.Errorf("%w: invalid timestamp", ErrInvalidTime)
	}
	return Instant{at: t, raw: s}, nil
}

// Time 返回可用于绝对时间比较的值。
func (i Instant) Time() time.Time { return i.at }

// String 返回来源的时刻原文，包括小数尾零。
func (i Instant) String() string { return i.raw }

// FractionDigits 为来源的小数秒位数，秒精度为 0。
func (i Instant) FractionDigits() int {
	_, part, ok := strings.Cut(i.raw, ".")
	if !ok {
		return 0
	}
	return strings.IndexAny(part, "Z+-")
}

// MarshalText 按来源精度和原始偏移输出时刻。
func (i Instant) MarshalText() ([]byte, error) {
	if i.raw == "" {
		return nil, fmt.Errorf("%w: empty instant", ErrInvalidTime)
	}
	return []byte(i.raw), nil
}

// UnmarshalText 解码时刻，拒绝不带时区或缺失的输入。
func (i *Instant) UnmarshalText(b []byte) error {
	v, err := ParseInstant(string(b))
	if err == nil {
		*i = v
	}
	return err
}

// UnmarshalJSON 解码 JSON 时刻字符串，失败时不沿用旧值作为成功结果。
func (i *Instant) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("%w: expected timestamp string", ErrInvalidTime)
	}
	return i.UnmarshalText([]byte(s))
}

// TradingTime 同时记录原始时刻、交易场所时区和交易日。交易日由对应日历的场次确定。
type TradingTime struct {
	At         Instant
	Zone       string
	TradingDay Date
}

// LocalDate 返回场所自然日，跨午夜或夜盘时允许与 TradingDay 不同。
func (t TradingTime) LocalDate() (Date, error) {
	if t.At.raw == "" {
		return "", ErrInvalidTime
	}
	return DateAt(t.At.Time(), t.Zone)
}

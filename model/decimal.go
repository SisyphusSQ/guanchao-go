package model

import (
	"encoding/json"
	"errors"
	"math/big"
	"strconv"
	"strings"
)

const (
	// MaxDecimalDigits 是十进制有效整数位数与全部小数位数之和的上限。
	MaxDecimalDigits = 38
	// MaxDecimalScale 是十进制小数位数上限，包括末尾的零。
	MaxDecimalScale = 18
)

var (
	// ErrInvalidDecimal 表示输入不是普通十进制数。
	ErrInvalidDecimal = errors.New("invalid decimal")
	// ErrDecimalOverflow 表示输入或输出超出十进制精度或小数位数范围。
	ErrDecimalOverflow = errors.New("decimal outside supported precision or scale")
	// ErrDivisionByZero 表示除数为零。
	ErrDivisionByZero = errors.New("division by zero")
	// ErrInexact 表示无法在要求的精度下给出精确结果。
	ErrInexact = errors.New("inexact decimal result")
	// ErrInvalidRounding 表示未识别的舍入方式。
	ErrInvalidRounding = errors.New("invalid rounding mode")
)

// Rounding 指定结果无法精确表示时的处理方式。
type Rounding uint8

const (
	// RoundExact 拒绝丢弃非零小数位，是零值行为。
	RoundExact Rounding = iota
	// RoundHalfAway 就近舍入，正好一半时远离零。
	RoundHalfAway
	// RoundHalfEven 就近舍入，正好一半时取偶数。
	RoundHalfEven
	// RoundTowardZero 向零截断。
	RoundTowardZero
)

// Decimal 是不可变的定点十进制数，零值为数字 0。数值比较使用 Cmp，
// 直接使用 == 还会比较小数位数。JSON 使用字符串，避免经过二进制浮点数。
type Decimal struct {
	text string
}

// ParseDecimal 接受可选正负号、整数和可选小数部分。保留小数末尾的零，
// 去掉多余的整数前导零、正号和零的负号。不接受指数、千分位或单位后缀。
func ParseDecimal(text string) (Decimal, error) {
	negative := strings.HasPrefix(text, "-")
	if negative || strings.HasPrefix(text, "+") {
		text = text[1:]
	}
	whole, frac, dot := strings.Cut(text, ".")
	if !decimalDigits(whole) || (dot && !decimalDigits(frac)) {
		return Decimal{}, ErrInvalidDecimal
	}
	whole = strings.TrimLeft(whole, "0")
	if len(frac) > MaxDecimalScale || len(whole)+len(frac) > MaxDecimalDigits {
		return Decimal{}, ErrDecimalOverflow
	}
	if whole == "" {
		if !dot {
			return Decimal{}, nil
		}
		whole = "0"
		negative = negative && strings.Trim(frac, "0") != ""
	}
	if negative {
		whole = "-" + whole
	}
	if dot {
		whole += "." + frac
	}
	return Decimal{text: whole}, nil
}

func decimalDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

// DecimalFromInt 将整数精确表示为零位小数。
func DecimalFromInt(n int64) Decimal {
	if n == 0 {
		return Decimal{}
	}
	return Decimal{text: strconv.FormatInt(n, 10)}
}

// String 返回保留小数位数的普通十进制文本。
func (d Decimal) String() string {
	if d.text == "" {
		return "0"
	}
	return d.text
}

// Scale 返回小数位数，包括末尾的零。
func (d Decimal) Scale() int {
	_, frac, _ := strings.Cut(d.text, ".")
	return len(frac)
}

// Sign 按负数、零、正数分别返回 -1、0、1。
func (d Decimal) Sign() int {
	if strings.HasPrefix(d.text, "-") {
		return -1
	}
	if strings.Trim(d.text, "0.") == "" {
		return 0
	}
	return 1
}

// Rat 返回独立的精确有理数，调用方可以修改它而不影响原值。
func (d Decimal) Rat() *big.Rat {
	// text 只由已验证的十进制文本生成，零值经 String 转为 "0"。
	r, _ := new(big.Rat).SetString(d.String())
	return r
}

// Cmp 按 d 小于、等于、大于 other 分别返回 -1、0、1，忽略末尾零的差异。
func (d Decimal) Cmp(other Decimal) int {
	return d.Rat().Cmp(other.Rat())
}

// Add 精确相加，结果取两数中较多的小数位数。
func (d Decimal) Add(other Decimal) (Decimal, error) {
	return FromRat(new(big.Rat).Add(d.Rat(), other.Rat()), max(d.Scale(), other.Scale()), RoundExact)
}

// Sub 精确相减，结果取两数中较多的小数位数。
func (d Decimal) Sub(other Decimal) (Decimal, error) {
	return FromRat(new(big.Rat).Sub(d.Rat(), other.Rat()), max(d.Scale(), other.Scale()), RoundExact)
}

// Mul 精确相乘，结果小数位数为两者之和，超出范围时返回 ErrDecimalOverflow。
func (d Decimal) Mul(other Decimal) (Decimal, error) {
	return FromRat(new(big.Rat).Mul(d.Rat(), other.Rat()), d.Scale()+other.Scale(), RoundExact)
}

// Quo 将 d 除以 other，按指定小数位数和舍入方式输出。零分母返回 ErrDivisionByZero。
func (d Decimal) Quo(other Decimal, scale int, mode Rounding) (Decimal, error) {
	if other.Sign() == 0 {
		return Decimal{}, ErrDivisionByZero
	}
	return FromRat(new(big.Rat).Quo(d.Rat(), other.Rat()), scale, mode)
}

// Round 将 d 调整到指定小数位数，只在允许时舍入。
func (d Decimal) Round(scale int, mode Rounding) (Decimal, error) {
	return FromRat(d.Rat(), scale, mode)
}

func powerOfTen(n int) *big.Int {
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n)), nil)
}

// FromRat 将有理数按指定小数位数和舍入方式输出，不修改输入。
// 多步计算可以先在有理数域完成，只在最终输出时舍入一次。
func FromRat(r *big.Rat, scale int, mode Rounding) (Decimal, error) {
	if r == nil {
		return Decimal{}, ErrInvalidDecimal
	}
	if scale < 0 || scale > MaxDecimalScale {
		return Decimal{}, ErrDecimalOverflow
	}
	if mode > RoundTowardZero {
		return Decimal{}, ErrInvalidRounding
	}
	factor := powerOfTen(scale)
	scaled := new(big.Int).Mul(r.Num(), factor)
	q, rem := new(big.Int).QuoRem(scaled, r.Denom(), new(big.Int))
	if rem.Sign() != 0 {
		switch mode {
		case RoundExact:
			return Decimal{}, ErrInexact
		case RoundHalfAway, RoundHalfEven:
			// 比较两倍余数和分母。商可能为零，调整方向须取原数符号。
			cmp := rem.Lsh(rem.Abs(rem), 1).Cmp(r.Denom())
			if cmp > 0 || (cmp == 0 && (mode == RoundHalfAway || q.Bit(0) != 0)) {
				q.Add(q, big.NewInt(int64(r.Sign())))
			}
		}
	}
	if q.CmpAbs(powerOfTen(MaxDecimalDigits)) >= 0 {
		return Decimal{}, ErrDecimalOverflow
	}
	if scale == 0 && q.Sign() == 0 {
		return Decimal{}, nil
	}
	// 此时分母恰为 10^scale，FloatString 只补齐小数位，不会再次舍入。
	return Decimal{text: new(big.Rat).SetFrac(q, factor).FloatString(scale)}, nil
}

// MarshalJSON 使用保留小数位数的 JSON 字符串。
func (d Decimal) MarshalJSON() ([]byte, error) {
	return json.Marshal(d.String())
}

// UnmarshalJSON 只解码十进制字符串。缺失值由 Value 表达，不能以 null 覆盖数字。
func (d *Decimal) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		return ErrInvalidDecimal
	}
	v, err := ParseDecimal(text)
	if err != nil {
		return err
	}
	*d = v
	return nil
}

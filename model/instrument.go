// Package model 定义调用方、数据源和 SDK 共用的金融数据类型。
package model

import (
	"errors"
	"fmt"
	"strings"
)

// Market 表示证券所属市场，例如 CN。
type Market string

// Venue 表示交易场所，例如 XSHE。
type Venue string

// AssetClass 表示资产类别，例如 stock。
type AssetClass string

// InstrumentID 是可比较的证券标识。四个字段共同构成键，名称和供应商别名不参与比较。
type InstrumentID struct {
	Market Market
	Venue  Venue
	Asset  AssetClass
	Code   string // 场所内的本地代码，保留前导零。
}

// ErrInvalidInstrumentID 表示证券标识无效，调用方可用 errors.Is 判断。
var ErrInvalidInstrumentID = errors.New("invalid instrument ID")

// Validate 检查标识字段是否齐全且无首尾空白，不查询证券名录或推断交易场所。
func (id InstrumentID) Validate() error {
	fields := [...]struct{ name, value string }{
		{"market", string(id.Market)},
		{"venue", string(id.Venue)},
		{"asset", string(id.Asset)},
		{"code", id.Code},
	}
	for _, field := range fields {
		if field.value == "" || strings.TrimSpace(field.value) != field.value {
			return fmt.Errorf("%w: %s is empty or has surrounding whitespace", ErrInvalidInstrumentID, field.name)
		}
	}
	return nil
}

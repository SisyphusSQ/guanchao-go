package ashareapi

import (
	"math/big"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// SectorClosingBasis 是独立核实的收盘榜口径，不能由榜单自身生成。
// 必须证明这一行适用的分类版本、统计范围、业务日、同口径基准收盘日，
// 并确认两份日线点位可与该收盘涨幅比较。Received 及 Position 锁定原表的行。
// ClosedAt 是该板块实际收盘时刻，Published 是上述依据的可见时间。两者均不能用接收时间填充。
type SectorClosingBasis struct {
	Code, Classification, Version, Scope string
	Day, BaseDay                         model.Date
	Received, ClosedAt                   model.Instant
	Position                             int
	Published                            model.Publication
}

// CompareDaily 以同源两条 SectorDaily 收盘点位精确复算涨跌百分数，
// 同时返回原报减复算的百分点差。不舍入，不给名次或时间同步结论。
// 不能用仅有日期的盘中报价、当前成员或不同来源的同名板块参与比较。
func (v SectorBoardRow) CompareDaily(b SectorClosingBasis, base, close SectorPrice, asOf time.Time) (percent, difference *big.Rat, err error) {
	if v.Conflict {
		return nil, nil, guanchao.ErrKeyConflict
	}
	if !sectorCode.MatchString(v.Code) || v.Code != b.Code || v.Position < 1 || b.Position != v.Position || !b.Received.Time().Equal(v.Received.Time()) || v.Zone != sectorZone || v.Upstream == "" ||
		strings.TrimSpace(b.Classification) == "" || strings.TrimSpace(b.Version) == "" || strings.TrimSpace(b.Scope) == "" {
		return nil, nil, ErrSectorBasis
	}
	if asOf.IsZero() || b.ClosedAt.Time().IsZero() || v.Received.Time().IsZero() || v.Received.Time().After(asOf) {
		return nil, nil, model.ErrTimeUncertain
	}
	day, err := model.DateAt(b.ClosedAt.Time(), sectorZone)
	if err != nil || b.Day.Validate() != nil || b.BaseDay.Validate() != nil || b.BaseDay >= b.Day || b.Day != day || b.ClosedAt.Time().After(v.Received.Time()) {
		return nil, nil, model.ErrInvalidTime
	}
	visible, err := b.Published.VisibleAt(asOf)
	if err != nil {
		return nil, nil, err
	}
	if !visible {
		return nil, nil, model.ErrTimeUncertain
	}
	if v.ServiceStale || v.Degraded || v.ChangePercent == nil {
		return nil, nil, model.ErrNotCovered
	}
	if base.Date != b.BaseDay || close.Date != b.Day {
		return nil, nil, ErrSectorBasis
	}
	for _, p := range []SectorPrice{base, close} {
		if p.Product != SectorDaily || p.Upstream != v.Upstream || p.Zone != v.Zone || p.Code != v.Code {
			return nil, nil, ErrSectorBasis
		}
		received, e := model.DateAt(p.Received.Time(), sectorZone)
		if e != nil || p.Received.Time().IsZero() || p.Received.Time().After(asOf) || p.Date >= received {
			return nil, nil, model.ErrInvalidTime
		}
		if p.Degraded || p.ServiceStale || p.Last == nil || p.Last.Sign() <= 0 {
			return nil, nil, model.ErrNotCovered
		}
	}
	percent = new(big.Rat).Sub(close.Last.Rat(), base.Last.Rat())
	percent.Quo(percent, base.Last.Rat())
	percent.Mul(percent, big.NewRat(100, 1))
	return percent, new(big.Rat).Sub(v.ChangePercent.Rat(), percent), nil
}

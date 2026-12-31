package reconcile

import (
	"math"
	"math/big"
	"slices"

	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/moneytree"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/sh1"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// IndependentDaily 对齐同一沪市主板 A 股的 MoneyTree 在线原价和 SH1 自备文件日线。
// 两侧均直接传入 stock.QueryDaily 的结果。调用方另行确认证券身份及开休市安排。
// 当前两端只报告临时值，成功只说明已结束交易日的两份快照可互相核对。
func IndependentDaily(q Request, online, file stock.DailyResult) (Report, error) {
	if q.Validate() != nil || !ashare.InShanghaiMainBoard(q.ID) {
		return Report{}, model.ErrInvalidRequest
	}
	a, b := online.Result.Meta, file.Result.Meta
	if a.Source != moneytree.Source || a.Method != model.MethodOnline || a.Precision != model.PrecisionDate ||
		b.Source != sh1.Source || b.Method != model.MethodFile || b.Precision != model.PrecisionDate {
		return Report{}, model.ErrInvalidResult
	}
	r, index := newReport(q, true, nil)
	if err := r.group(index, online, file); err != nil {
		return Report{}, err
	}
	return r.finish(online, file, nil)
}

func (s *Source) count(e Entry) {
	n := e.rows()
	if n == 0 {
		return
	}
	if s.Rows == 0 {
		s.Version = e.Version
	} else if s.Version != e.Version {
		s.Version = ""
	}
	s.Rows += n
}

// 已确认的版本决定来源单位和可解释的存储精度。只将受支持的版本放进可序列化摘要。
func (d *Day) checkIndependent() {
	d.Online.checkSnapshot(model.UnitLot, model.UnitThousand, 100, moneytree.DateVersion, moneytree.OriginVersion)
	d.File.checkSnapshot(model.UnitShare, model.UnitCurrency, 0, sh1.Version(table.XLSX, d.Date), sh1.Version(table.CSV, d.Date))
	d.Provisional = d.Online.Status == stock.Provisional || d.File.Status == stock.Provisional
}

func (e *Entry) checkSnapshot(volume, amount model.Unit, shares int64, versions ...string) {
	row := e.Record
	if row == nil {
		if len(e.Conflicts) == 0 {
			return
		}
		// 冲突日仅记录各行一致的出处和状态，不挑选行情值。
		row = &e.Conflicts[0]
		for _, other := range e.Conflicts[1:] {
			if other.Value.Version != row.Value.Version || other.Value.Status != row.Value.Status {
				return
			}
		}
	}
	if row.Value.Status == stock.Provisional {
		e.Status = stock.Provisional
	}
	if !slices.Contains(versions, row.Value.Version) {
		e.add("version", "unknown_version")
		return
	}
	e.Version = row.Value.Version
	if e.verify(e.Version, stock.Provisional, model.UnitCurrency, volume, amount, shares) {
		if _, err := e.Record.Value.Volume.Normalized.Number.Round(0, model.RoundExact); err != nil {
			e.add("volume", "fractional_share")
		}
		return
	}
	// 异常结果中的重复行也计入 Rows，汇总时不得只采信首行的出处和状态。
	for _, extra := range e.Duplicates {
		if extra.Value.Version != e.Version {
			e.Version = ""
		}
		if extra.Value.Status != e.Status {
			e.Status = ""
		}
	}
}

// 只解释 SH1 的三位小数价格在 XLSX 中可重现的 binary64 尾数。
// 在线值必须本来就在千分位上，文件值须能回到同一价位和同一位型。
// 再用该位型的精确有理数按文件实际小数位重建尾数，拒绝落在同一舍入区间内的任意改写。
func excelPrice(online, file model.Decimal) bool {
	const scale = 3
	rounded, err := file.Round(scale, model.RoundHalfEven)
	if err != nil || rounded.Cmp(online) != 0 {
		return false
	}
	closest, _ := online.Rat().Float64()
	stored, _ := file.Rat().Float64()
	// 若相邻位型已不能分辨千分位，即使位型相同也无法据此排除实差。
	if stored != closest || math.Nextafter(closest, math.Inf(1))-closest >= math.Pow10(-scale) {
		return false
	}
	replayed, err := model.FromRat(new(big.Rat).SetFloat64(closest), file.Scale(), model.RoundHalfEven)
	return err == nil && replayed == file
}

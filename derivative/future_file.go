package derivative

import (
	"context"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/admission"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/table"
)

// FutureDay 是一所、一品种的交易日。Date 取日表标明的交易日，不从文件日期推断。
type FutureDay struct {
	Venue   model.Venue
	Product string
	Date    model.Date
}

// Counting 保留来源声明的统计口径。空值表示未知，历史双边数据不自动折半。
type Counting string

const (
	SingleSided Counting = "单边"
	DoubleSided Counting = "双边"
)

// ErrCountingMissing 表示有手数或金额，但未说明相应的单边或双边口径。
var ErrCountingMissing = fmt.Errorf("missing counting basis: %w", model.ErrNotCovered)

// ErrReportExcerpt 表示输入明确只是一部分披露，不能据此确认其余范围已覆盖。
var ErrReportExcerpt = fmt.Errorf("report excerpt: %w", model.ErrNotCovered)

func (c Counting) valid() bool { return c == "" || c == SingleSided || c == DoubleSided }

// FutureReport 记录本版表的出处和实际可知时间。成交与持仓可以采用不同统计口径。
// 成交额随成交量口径。会员持买和持卖按各自方向列示。
type FutureReport struct {
	FutureDay
	Version       string
	Reference     string
	Published     model.Publication
	Excerpt       bool // 只摘录了部分合约、字段或会员明细时设为真。
	VolumeBasis   Counting
	PositionBasis Counting
}

// FutureFile 是一版自有表格。日表声明 PriceUnit，排名表改填 Ranking。
// 仅上期所和上期能源的结算前日表可设置 ReferenceOnly，参考价不能作为正式结算价。
// 表头由场所和表型确定，Options.Columns 留空。流由调用方关闭。
type FutureFile struct {
	FutureReport
	PriceUnit     string
	ReferenceOnly bool
	Ranking       *RankingScope
	Options       table.Options
	Reader        io.Reader
}

// FutureError 定位交易所、品种、版本和出错的行列。零行列表示全表或坐标未知。
// 业务字段的位置由已选表头确定，容器错误可进一步提取 *table.Error。
type FutureError struct {
	FutureDay
	Version     string
	Ranking     RankingScope
	Row, Column int
	Err         error
}

// Error 不回显文件名、会员或单元格内容。
func (e *FutureError) Error() string {
	return fmt.Sprintf("futures report row %d column %d", e.Row, e.Column)
}

// GoString 使调试格式同样省略文件原文。
func (e *FutureError) GoString() string { return e.Error() }

// Unwrap 保留读取、合约和统计口径的具体错误。
func (e *FutureError) Unwrap() error { return e.Err }

type reportKey struct {
	FutureDay
	ranking RankingScope
}

type futureSheet struct {
	FutureReport
	priceUnit     string
	referenceOnly bool
	rows          []table.Row
	err           error
}

// Futures 在内存中保存分别读取的表格版本。不同交易所、日期和排名分组独立查询。
type Futures struct {
	source  string
	catalog *Catalog
	files   map[reportKey][]futureSheet
}

func (d FutureDay) validate() error {
	if strings.TrimSpace(d.Product) == "" || d.Date.Validate() != nil {
		return model.ErrInvalidRequest
	}
	return model.ValidateMarketVenue(model.MarketCN, d.Venue)
}

func (d FutureDay) meta(source string) model.Provenance {
	return model.Provenance{Source: source, Method: model.MethodFile, Origin: model.OriginRaw, Precision: model.PrecisionDate,
		Coverage: model.Coverage{Market: model.MarketCN, Dates: &model.DateRange{Start: d.Date, End: d.Date}}}
}

func (d FutureDay) resolve(ctx context.Context, c *Catalog, code, month string, asOf time.Time) (Specification, error) {
	if code == "" {
		return Specification{}, model.ErrCodeNotFound
	}
	return c.Resolve(ctx, ContractQuery{Market: model.MarketCN, Venue: d.Venue, Asset: model.AssetFuture, Product: d.Product,
		Kind: Listed, Code: code, Month: month, Date: d.Date, AsOf: asOf})
}

func (r FutureReport) clone() FutureReport {
	r.Published = clonePublication(r.Published)
	return r
}

func (f FutureFile) columns() ([]table.Column, error) {
	if len(f.Options.Columns) > 0 || strings.TrimSpace(f.Version) == "" || strings.TrimSpace(f.Reference) == "" ||
		!f.VolumeBasis.valid() || !f.PositionBasis.valid() {
		return nil, model.ErrInvalidRequest
	}
	if f.Ranking != nil {
		if f.PriceUnit != "" || f.ReferenceOnly {
			return nil, model.ErrInvalidRequest
		}
		return rankingColumns(), nil
	}
	if strings.TrimSpace(f.PriceUnit) == "" {
		return nil, model.ErrInvalidUnit
	}
	return dailyColumns(f.Venue, f.ReferenceOnly)
}

// 自有数据不能占用内置来源标识，直接调用和客户端使用相同的边界。
func checkFutureSource(source string) error {
	for _, entry := range admission.Builtin().Entries() {
		if strings.EqualFold(source, entry.Source) {
			return model.ErrUnsupported
		}
	}
	return nil
}

// ReadFutures 从传入的各表单独读取一个版本。无法定位来源或分组时拒绝装入。
// 格式、输入流和数值错误随对应版本的 Daily 或 Members 返回，不影响其他表。
// 查询时按 AsOf 选整版，不将晚披露的更正拼进早期版本。
func ReadFutures(ctx context.Context, source string, catalog *Catalog, files ...FutureFile) (*Futures, error) {
	if catalog == nil || len(files) == 0 || files[0].meta(source).Validate() != nil {
		return nil, model.ErrInvalidRequest
	}
	if err := checkFutureSource(source); err != nil {
		return nil, err
	}
	book := &Futures{source: source, catalog: catalog, files: make(map[reportKey][]futureSheet)}
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := file.FutureDay.validate(); err != nil {
			return nil, err
		}
		key := reportKey{FutureDay: file.FutureDay}
		if file.Ranking != nil {
			if err := file.Ranking.validate(); err != nil {
				return nil, err
			}
			key.ranking = *file.Ranking
		}
		s := futureSheet{FutureReport: file.FutureReport.clone(), priceUnit: file.PriceUnit, referenceOnly: file.ReferenceOnly}
		if !supportedFuture(file.Venue) {
			s.err = model.ErrUnsupported
		} else if cols, err := file.columns(); err != nil {
			s.err = err
		} else {
			opts := file.Options
			opts.Columns = cols
			data, err := table.Read(file.Reader, opts)
			s.rows, s.err = data.Rows, err
		}
		if !slices.ContainsFunc(book.files[key], func(other futureSheet) bool { return reflect.DeepEqual(s, other) }) {
			book.files[key] = append(book.files[key], s)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return book, nil
}

func supportedFuture(venue model.Venue) bool {
	switch venue {
	case model.VenueSHFE, model.VenueINE, model.VenueCZCE, model.VenueCFFEX, model.VenueGFEX:
		return true
	}
	return false
}

// 对境内交易日，披露区间的起点不得早于上海当日零时。
func (r FutureReport) checkDate() error {
	p := r.Published
	var day model.Date
	var err error
	if p.At != nil {
		day, err = model.DateAt(p.At.Time(), "Asia/Shanghai")
	} else {
		var loc *time.Location
		loc, err = time.LoadLocation(p.Zone)
		if err == nil {
			var start time.Time
			start, err = time.ParseInLocation(time.DateOnly, string(p.Day), loc)
			if err == nil {
				day, err = model.DateAt(start, "Asia/Shanghai")
			}
		}
	}
	if err != nil || day < r.Date {
		return model.ErrInvalidTime
	}
	return nil
}

func (b *Futures) selectSheet(key reportKey, asOf time.Time) (futureSheet, error) {
	if !supportedFuture(key.Venue) {
		return futureSheet{}, model.ErrUnsupported
	}
	files := b.files[key]
	versions := make([]model.VersionTimes, len(files))
	for i, f := range files {
		versions[i] = model.VersionTimes{Published: f.Published, Effective: key.Date}
	}
	best, err := model.LatestKnown(versions, asOf)
	if err != nil {
		return futureSheet{}, err
	}
	if best < 0 {
		return futureSheet{}, model.ErrNotCovered
	}
	s := files[best]
	return s, s.checkDate()
}

func reportFailure[T any](out *model.Result[T], key reportKey, version, object string, row, column int, err error) {
	var at *table.Error
	if errors.As(err, &at) {
		row, column = at.Row, at.Column
	}
	detail := &FutureError{FutureDay: key.FutureDay, Version: version, Ranking: key.ranking, Row: row, Column: column, Err: err}
	fail(out, object, detail)
	f := &out.Failures[len(out.Failures)-1]
	switch {
	case errors.Is(err, model.ErrTransport):
		f.Err = model.NewError(model.ErrTransport, detail)
	case errors.Is(err, model.ErrParse):
		f.Err = model.NewError(model.ErrParse, detail)
	}
}

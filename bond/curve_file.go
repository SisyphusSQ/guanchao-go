package bond

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// CurveKind 区分国债和信用债曲线。
type CurveKind string

const (
	GovernmentCurve CurveKind = "government"
	CreditCurve     CurveKind = "credit"
)

// YieldType 区分即期、平价和到期收益率。
type YieldType string

const (
	SpotYield     YieldType = "spot"
	ParYield      YieldType = "par"
	MaturityYield YieldType = "ytm"
)

// CurveKey 是一条曲线的完整口径。Convention 应包括日数基础、复利频率、
// 年化与报价时段等可比条件。Rating 是来源的精确分类，国债留空。
type CurveKey struct {
	Market     model.Market
	Zone       string
	Publisher  string
	Family     string
	Kind       CurveKind
	Rating     string
	Currency   model.Currency
	YieldType  YieldType
	Convention string
}

func (k CurveKey) valid() bool {
	if (model.Coverage{Market: k.Market}).Validate() != nil || k.Currency.Validate() != nil {
		return false
	}
	if k.YieldType != SpotYield && k.YieldType != ParYield && k.YieldType != MaturityYield {
		return false
	}
	for _, s := range []string{k.Publisher, k.Family, k.Convention} {
		if s == "" || s != strings.TrimSpace(s) {
			return false
		}
	}
	if _, err := model.DateAt(time.Unix(0, 0), k.Zone); err != nil {
		return false
	}
	return k.Kind == GovernmentCurve && k.Rating == "" || k.Kind == CreditCurve && k.Rating != "" && k.Rating == strings.TrimSpace(k.Rating)
}

// Tenor 是非负整数期限和单位 D、M 或 Y，例如 7D、6M、10Y。
// 年和月按一年十二个月匹配，天数始终独立。
type Tenor string

type term struct {
	n    int
	days bool
}

func (v Tenor) parse() (term, error) {
	if len(v) < 2 || len(v) > 11 || v[0] < '0' || v[0] > '9' {
		return term{}, ErrTenor
	}
	n, err := strconv.ParseUint(string(v[:len(v)-1]), 10, 32)
	if err != nil {
		return term{}, ErrTenor
	}
	switch v[len(v)-1] {
	case 'Y':
		n *= 12
	case 'M':
	case 'D':
		// 与 model.Date 的完整公历跨度一致。
		if n <= 3652058 {
			return term{int(n), true}, nil
		}
		return term{}, ErrTenor
	default:
		return term{}, ErrTenor
	}
	if n > 9999*12 {
		return term{}, ErrTenor
	}
	return term{n: int(n)}, nil
}

var (
	// ErrTenor 表示期限格式或范围不支持。
	ErrTenor = errors.New("invalid curve tenor")
	// ErrCurveBasis 表示两条曲线的市场、币种、时区或计息报价基础不可比。
	ErrCurveBasis = errors.New("incompatible yield curves")
	// ErrCurveMissing 表示当天没有可见的指定曲线。
	ErrCurveMissing = errors.New("no visible curve for requested day")
	// ErrCurveStale 表示来源列出的观测日早于目标交易日。
	ErrCurveStale = errors.New("curve observation not updated")
	// ErrNodeMissing 表示所查版本未列该期限，或明确列出但未给数值。
	ErrNodeMissing = errors.New("missing curve node")
)

// CurveFile 对应一条指定口径的自有表。Options.Columns 由 ReadCurves 指定。
// Placeholders 可声明来源使用的缺失符号。读取后仍由调用方关闭 Reader。
type CurveFile struct {
	CurveKey
	Reader       io.Reader
	Options      table.Options
	Placeholders []string
}

// CurveNode 保留实际观测日、原期限、原字段、单位、缺数原因和源表行号。
type CurveNode struct {
	Observed model.Date
	Tenor    Tenor
	Raw      string
	Yield    model.Value
	Row      int
}

// Curves 逐日保存整条曲线的每一版。修订不会继承上一版的节点。
type Curves struct {
	source string
	rows   map[CurveKey]map[model.Date][]*curveSheet
}

type curveHeader struct {
	published, revised, reference string
}

type curveSheet struct {
	Edition
	header curveHeader
	nodes  map[term]CurveNode
}

func curvePublication(s, zone string) (model.Publication, error) {
	if d, err := model.ParseDate(s); err == nil {
		return model.Publication{Day: d, Zone: zone}, nil
	}
	at, err := model.ParseInstant(s)
	if err != nil {
		return model.Publication{}, err
	}
	return model.Publication{At: &at}, nil
}

func (h curveHeader) sheet(day model.Date, version, zone string) (*curveSheet, error) {
	if day.Validate() != nil {
		return nil, model.ErrInvalidTime
	}
	first, err := curvePublication(h.published, zone)
	if err != nil {
		return nil, err
	}
	span, err := first.DatesIn(zone)
	if err != nil {
		return nil, err
	}
	if span.Start < day {
		return nil, model.ErrInvalidTime
	}
	e := Edition{Effective: day, Version: version, Published: first, Reference: h.reference}
	if h.revised != "" {
		rev, err := curvePublication(h.revised, zone)
		if err != nil {
			return nil, err
		}
		e.Revised = &rev
	}
	if err := e.validate(); err != nil {
		return nil, err
	}
	return &curveSheet{Edition: e, header: h, nodes: make(map[term]CurveNode)}, nil
}

func (f CurveFile) add(days map[model.Date][]*curveSheet, index map[sheetID]*curveSheet, row table.Row) error {
	c := row.Cells
	k := sheetID{model.Date(c[0].Text), c[7].Text}
	observed := model.Date(c[1].Text)
	if observed.Validate() != nil || observed > k.day {
		return model.ErrInvalidTime
	}
	h := curveHeader{c[5].Text, c[6].Text, c[8].Text}
	sheet := index[k]
	if sheet == nil {
		var err error
		sheet, err = h.sheet(k.day, k.version, f.Zone)
		if err != nil {
			return err
		}
		days[k.day] = append(days[k.day], sheet)
		index[k] = sheet
	} else if h != sheet.header {
		return model.ErrVersionConflict
	}
	tenor := Tenor(c[2].Text)
	key, err := tenor.parse()
	if err != nil {
		return err
	}
	if _, ok := sheet.nodes[key]; ok {
		return model.ErrVersionConflict
	}
	unit := model.Unit(c[4].Text)
	if unit != model.UnitRatio && unit != model.UnitPercent && unit != model.UnitBasisPoint {
		return model.ErrInvalidUnit
	}
	yield, err := model.ParseValue(c[3].Raw, unit, "", f.Placeholders...)
	if err != nil {
		return err
	}
	sheet.nodes[key] = CurveNode{Observed: observed, Tenor: tenor, Raw: c[3].Raw, Yield: yield, Row: row.Number}
	return nil
}

type sheetID struct {
	day     model.Date
	version string
}

func (f CurveFile) read() (map[model.Date][]*curveSheet, error) {
	f.Options.Columns = []table.Column{
		{Name: "date", Kind: table.Date}, {Name: "observed", Kind: table.Date},
		{Name: "tenor", Kind: table.Text}, {Name: "yield"}, {Name: "unit", Kind: table.Text},
		{Name: "published", Kind: table.Text}, {Name: "revised", Kind: table.Text},
		{Name: "version", Kind: table.Text}, {Name: "reference", Kind: table.Text},
	}
	rows, err := table.Read(f.Reader, f.Options)
	if err != nil {
		return nil, err
	}
	if len(rows.Rows) == 0 {
		return nil, ErrCurveMissing
	}
	days := make(map[model.Date][]*curveSheet)
	index := make(map[sheetID]*curveSheet)
	for _, row := range rows.Rows {
		if err := f.add(days, index, row); err != nil {
			return nil, fmt.Errorf("curve row %d: %w", row.Number, model.NewError(model.ErrData, err))
		}
	}
	return days, nil
}

// ReadCurves 一次载入多张表，每个 CurveKey 一张。数据错误时整批返回错误，
// 不把残缺文件当作历史覆盖。只处理传入的流，不提供供应商拟合或自动下载。
func ReadCurves(source string, files ...CurveFile) (*Curves, error) {
	if err := checkSource(source); err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, model.ErrInvalidRequest
	}
	b := &Curves{source: source, rows: make(map[CurveKey]map[model.Date][]*curveSheet)}
	for i, f := range files {
		if !f.CurveKey.valid() || f.Reader == nil || len(f.Options.Columns) > 0 {
			return nil, model.ErrInvalidRequest
		}
		if b.rows[f.CurveKey] != nil {
			return nil, model.ErrVersionConflict
		}
		days, err := f.read()
		if err != nil {
			return nil, fmt.Errorf("curve file %d: %w", i+1, err)
		}
		b.rows[f.CurveKey] = days
	}
	return b, nil
}

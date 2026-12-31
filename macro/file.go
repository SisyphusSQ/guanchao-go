package macro

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// PMISource 标识国家统计局自行发布、经许可手动取得的 PMI 数据。
const PMISource = "s19"

// Sheet 将长表中的 series 标识映射到来源定义。标识仅在本次导入中有效，不能代替来源代码。
// Options 控制格式、编码、成员、工作表及资源上限。Columns 由本包按长表字段确定。
type Sheet struct {
	Options      table.Options
	Definitions  map[string]Definition
	Placeholders []string
}

// CheckPMI 应在打开统计局资料前调用，仅检查文件用途，不授权自动下载或再分发。
func CheckPMI(use admission.Use) error {
	_, err := admission.Builtin().Check(admission.Path{Source: PMISource, Mode: admission.File, Capability: "macro.pmi", Market: model.MarketCN, Granularity: "month"}, use)
	if err == nil {
		return nil
	}
	if errors.Is(err, admission.ErrConditions) {
		return model.NewError(model.ErrUnauthorized, err)
	}
	return model.NewError(model.ErrUnsupported, err)
}

// ReadPMI 只读取调用方按国家统计局本局 PMI 资料整理的月度长表。
// 数据发布者、列含义和使用权须由调用方核实。本函数不接收数据库页面或第三方转载。
func ReadPMI(ctx context.Context, use admission.Use, r io.Reader, sheet Sheet) (*Catalog, error) {
	if err := CheckPMI(use); err != nil {
		return nil, err
	}
	for _, d := range sheet.Definitions {
		if !d.Key.pmi() || d.Frequency != Monthly || d.Market != model.MarketCN || d.Zone != "Asia/Shanghai" || d.Publisher != "国家统计局" ||
			d.Basis != Current || d.Measure != Level || d.Unit != model.UnitPercent {
			return nil, model.ErrUnsupported
		}
	}
	return read(ctx, PMISource, r, sheet)
}

// Read 读取一个调用方有权处理的自备长表，注册为自有文件路径。
func Read(ctx context.Context, source string, r io.Reader, sheet Sheet) (*Catalog, error) {
	if strings.EqualFold(source, PMISource) {
		return nil, model.ErrUnsupported
	}
	return read(ctx, source, r, sheet)
}

func read(ctx context.Context, source string, r io.Reader, sheet Sheet) (*Catalog, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(sheet.Definitions) == 0 || len(sheet.Options.Columns) != 0 {
		return nil, model.ErrInvalidRequest
	}
	o := sheet.Options
	o.Columns = []table.Column{
		{Name: "series"}, {Name: "end", Kind: table.Date}, {Name: "published"}, {Name: "version"}, {Name: "replaces"},
		{Name: "value"}, {Name: "unit"}, {Name: "currency"}, {Name: "reference"},
	}
	data, err := table.Read(r, o)
	if err != nil {
		return nil, err
	}
	// 栏目只定义本文件允许使用的系列。按实际出现顺序建库，不把没有任何记录的映射当作覆盖。
	var list []Series
	positions := map[string]int{}
	for _, row := range data.Rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		key := row.Cells[0].Text
		d, ok := sheet.Definitions[key]
		if !ok || key == "" {
			return nil, fmt.Errorf("row %d: %w", row.Number, ErrUnknownSeries)
		}
		item, err := sheet.release(d, row)
		if err != nil {
			return nil, fmt.Errorf("row %d: %w", row.Number, err)
		}
		n, exists := positions[key]
		if !exists {
			n = len(list)
			positions[key] = n
			list = append(list, Series{Definition: d})
		}
		list[n].Releases = append(list[n].Releases, item)
	}
	if len(list) == 0 {
		return nil, model.ErrNotCovered
	}
	return build(source, model.MethodFile, list)
}

func (s Sheet) release(d Definition, row table.Row) (Release, error) {
	cells := row.Cells
	item := Release{End: model.Date(cells[1].Text), Version: cells[3].Text, Replaces: cells[4].Text, Reference: cells[8].Text}
	if model.Unit(cells[6].Text) != d.Unit || model.Currency(cells[7].Text) != d.Currency {
		return Release{}, model.ErrUnitMismatch
	}
	published := cells[2].Text
	if published != "" {
		if day, err := model.ParseDate(published); err == nil {
			item.Published = model.Publication{Day: day, Zone: d.Zone}
		} else {
			at, err := model.ParseInstant(published)
			if err != nil {
				return Release{}, err
			}
			item.Published.At = &at
		}
	}
	var err error
	item.Value, err = model.ParseValue(cells[5].Text, d.Unit, d.Currency, s.Placeholders...)
	return item, err
}

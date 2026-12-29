package credit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/admission"
	"github.com/SisyphusSQ/guanchao-go/macro"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/table"
)

// ErrLayout 表示列、行、预留空位或脚注与声明不符。
var ErrLayout = errors.New("credit sheet layout mismatch")

// Axis 定义项目或观察期末之一。Reserved 仅用于预先印出的空月份。
type Axis struct {
	Item     Item
	End      model.Date
	Reserved bool
}

// Column 给每一原始列指定项目或月份、统计含义及来源单位。
type Column struct {
	Axis
	Kind Kind
	Unit model.Unit
}

// Layout 是这一版表的完整映射。Label 为左上角表头，Note 为末行“注”的第二格。
type Layout struct {
	Label, Note  string
	Rows         map[string]Axis
	Columns      map[string]Column
	Placeholders []string
	Partition    Partition
}

// Position 指定被替换值的分项、统计含义和观察期末。
type Position struct {
	Item Item
	Kind Kind
	End  model.Date
}

// Sheet 表示同一版资料的一张矩形表。Method 为分类和统计范围说明。
// 新增月份或新设项目的首次发布不能指定 Replaces。
type Sheet struct {
	Reader                             io.Reader
	Options                            table.Options
	Layout                             Layout
	Publisher, Region, Edition, Method string
	Archive                            macro.Archive
	Version, Reference                 string
	Published                          model.Publication
	Replaces                           map[Position]string
}

func (a Axis) valid() bool {
	if a.End == "" {
		return !a.Reserved && a.Item.indicator() != ""
	}
	t, err := time.Parse(time.DateOnly, string(a.End))
	return a.Item == "" && err == nil && t.Year() > 0 && t.AddDate(0, 0, 1).Day() == 1
}

func (c Column) unit() (model.Unit, model.Currency, error) {
	switch c.Kind {
	case StockYoY:
		if c.Unit == model.UnitPercent || c.Unit == model.UnitRatio {
			return model.UnitPercent, "", nil
		}
	case Stock, Flow, Cumulative:
		switch c.Unit {
		case model.UnitCurrency, model.UnitTenThousand, model.UnitHundredMillion, model.UnitTrillion:
			return model.UnitCurrency, "CNY", nil
		}
	}
	return "", "", model.ErrUnitMismatch
}

func (l Layout) rows(t table.Result) ([]table.Row, error) {
	if l.Label == "" || len(l.Columns) == 0 || len(l.Rows) == 0 || len(t.Header) != len(l.Columns)+1 || t.Header[0] != l.Label {
		return nil, ErrLayout
	}
	columnsAreMonths := l.Columns[t.Header[1]].End != ""
	for i, h := range t.Header[1:] {
		c := l.Columns[h]
		if !c.Axis.valid() || (c.End != "") != columnsAreMonths {
			return nil, fmt.Errorf("column %d: %w", i+2, ErrLayout)
		}
		if _, _, err := c.unit(); err != nil {
			return nil, fmt.Errorf("column %d: %w", i+2, err)
		}
	}
	rows := t.Rows
	if l.Note != "" {
		if len(rows) == 0 {
			return nil, ErrLayout
		}
		note := rows[len(rows)-1]
		if note.Cells[0].Raw != "注" || note.Cells[1].Raw != l.Note || slices.ContainsFunc(note.Cells[2:], func(c table.Cell) bool { return !c.Blank }) {
			return nil, fmt.Errorf("note row %d: %w", note.Number, ErrLayout)
		}
		rows = rows[:len(rows)-1]
	}
	if len(rows) != len(l.Rows) {
		return nil, ErrLayout
	}
	seen := make(map[Axis]bool)
	for _, r := range rows {
		label := r.Cells[0].Raw
		a := l.Rows[label]
		if label == "" || label == "注" || !a.valid() || (a.End != "") == columnsAreMonths || seen[a] {
			return nil, fmt.Errorf("row %d: %w", r.Number, ErrLayout)
		}
		seen[a] = true
	}
	return rows, nil
}

func (p Partition) validate() error {
	if len(p.Parts) == 0 && p.Reference == "" {
		return nil
	}
	if len(p.Parts) == 0 || strings.TrimSpace(p.Reference) == "" {
		return ErrIncomparable
	}
	seen := map[Item]bool{}
	for _, item := range p.Parts {
		if item.indicator() != SocialTotal.indicator() || item == SocialTotal || seen[item] {
			return ErrIncomparable
		}
		seen[item] = true
	}
	if seen[GovernmentBonds] && seen[LocalSpecialBonds] {
		return ErrIncomparable
	}
	return nil
}

type builder struct {
	*Book
	series []macro.Series
	index  map[Key]int
}

// Read 逐表核对所有行列、脚注与版本链，出错不发布不完整的库。
// source 为自有来源标识，不接受内置数据源名称。
func Read(ctx context.Context, source string, input ...Sheet) (*Book, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for _, d := range admission.Builtin().Entries() {
		if strings.EqualFold(source, d.Source) {
			return nil, model.ErrUnsupported
		}
	}
	b := builder{Book: &Book{source: source, cells: map[cellID]origin{}}, index: map[Key]int{}}
	for i, s := range input {
		if err := b.read(ctx, s); err != nil {
			return nil, fmt.Errorf("sheet %d: %w", i+1, err)
		}
	}
	catalog, err := macro.NewCatalog(source, b.series)
	if err != nil {
		return nil, err
	}
	b.catalog = catalog
	return b.Book, nil
}

func (b *builder) read(ctx context.Context, s Sheet) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.Reader == nil || len(s.Options.Columns) != 0 || strings.TrimSpace(s.Version) == "" || strings.TrimSpace(s.Reference) == "" {
		return model.ErrInvalidRequest
	}
	latest := s.Published.Day
	if s.Published.At != nil {
		day, err := model.DateAt(s.Published.At.Time(), "Asia/Shanghai")
		if err != nil {
			return err
		}
		latest = day
	}
	t, err := table.Read(s.Reader, s.Options)
	if err != nil {
		return err
	}
	rows, err := s.Layout.rows(t)
	if err != nil {
		return err
	}
	part := s.Layout.Partition
	if err := part.validate(); err != nil {
		return err
	}
	part.Parts = slices.Clone(part.Parts)
	sheet := len(b.partitions)
	b.partitions = append(b.partitions, part)
	count, revisions := 0, 0
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		label := row.Cells[0].Raw
		a := s.Layout.Rows[label]
		for j, cell := range row.Cells[1:] {
			h := t.Header[j+1]
			c := s.Layout.Columns[h]
			if a.Reserved || c.Reserved {
				if !cell.Blank {
					return fmt.Errorf("reserved row %d column %d: %w", row.Number, cell.Column, ErrLayout)
				}
				continue
			}
			pos := Position{Item: a.Item, End: c.End, Kind: c.Kind}
			if a.End != "" {
				pos.Item, pos.End = c.Item, a.End
			}
			if latest != "" && latest < pos.End {
				return fmt.Errorf("row %d column %d: %w", row.Number, cell.Column, model.ErrInvalidTime)
			}
			original := Cell{Sheet: t.Sheet, Member: t.Member, Axis: t.Header[0], RowLabel: label, Header: h, Raw: cell.Raw,
				Note: s.Layout.Note, Row: row.Number, Column: cell.Column, Unit: c.Unit}
			if err := b.add(s, pos, c, origin{cell: original, sheet: sheet}); err != nil {
				return fmt.Errorf("row %d column %d: %w", row.Number, cell.Column, err)
			}
			if s.Replaces[pos] != "" {
				revisions++
			}
			count++
		}
	}
	if count == 0 {
		return ErrLayout
	}
	if revisions != len(s.Replaces) {
		return macro.ErrRevision
	}
	return nil
}

func (b *builder) add(s Sheet, pos Position, c Column, original origin) error {
	k := Key{Region: s.Region, Edition: s.Edition, Item: pos.Item, Kind: pos.Kind}
	id := cellID{k, pos.End, s.Version}
	if _, ok := b.cells[id]; ok {
		return model.ErrVersionConflict
	}
	unit, currency, _ := c.unit()
	raw, err := model.ParseValue(original.cell.Raw, c.Unit, currency, s.Layout.Placeholders...)
	if err != nil {
		return err
	}
	value, err := raw.Convert(unit, nil)
	if err != nil {
		return err
	}
	d := macro.Definition{Key: k.series(), Name: string(k.Item), Publisher: s.Publisher, Zone: "Asia/Shanghai",
		Base: "source_reported", Method: s.Method, Unit: unit, Currency: currency, Archive: s.Archive}
	i, ok := b.index[k]
	if !ok {
		d.Ends = model.DateRange{Start: pos.End, End: pos.End}
		i = len(b.series)
		b.index[k] = i
		b.series = append(b.series, macro.Series{Definition: d})
	} else {
		old := &b.series[i].Definition
		d.Ends = old.Ends
		if d != *old {
			return model.ErrVersionConflict
		}
		old.Ends.Start = min(old.Ends.Start, pos.End)
		old.Ends.End = max(old.Ends.End, pos.End)
	}
	b.series[i].Releases = append(b.series[i].Releases, macro.Release{End: pos.End, Published: s.Published, Version: s.Version,
		Replaces: s.Replaces[pos], Reference: s.Reference, Value: value.Normalized})
	b.cells[id] = original
	if k.Item == M2 {
		b.money = true
	} else {
		b.credit = true
	}
	return nil
}

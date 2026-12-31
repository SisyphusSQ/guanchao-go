// Package heat 读取自备的沪深北股票热度榜和题材元数据。名次变化只在本地计算，
// 来源标签不参与计算，也不证明成交、涨停或价格变动的原因。
package heat

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/sector"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

// Status 描述某一版在声明范围内的实际覆盖。
type Status string

const (
	Complete  Status = "complete"  // 已核全，允许显式空表。
	Partial   Status = "partial"   // 覆盖不明或只有摘录。
	Truncated Status = "truncated" // 已知缺页或缺行。
	Denied    Status = "denied"    // 无权读取，禁止提供行。
)

// Header 区分所指业务日、该版本实际公开时间与可选的索引补发时刻。
// Scope 说明样本范围。Total 是该范围的原报条数，不是股票池大小或最大名次。
type Header struct {
	Origin       content.Origin
	Day          model.Date
	Scope        string
	Status       Status
	Total        *int
	BackfilledAt *model.Instant
}

// Archive 是自备文件的顶层结构。两组资料可单独提供。
type Archive struct {
	Rankings []Snapshot
	Labels   []LabelSet
}

// Index 保存只读的自备档案和用户提供的历史目录。
type Index struct {
	source     string
	securities *security.Directory
	boards     *sector.Directory
	rankings   map[content.ID]Snapshot
	labels     map[security.ID][]LabelSet
}

// Read 读取一份 UTF-8 JSON 档案。securities 用于核对稳定身份。没有板块引用时 boards 可为 nil。
// 用户自行确认每版元数据的处理权限，不传正文、交易流水或凭据。
func Read(source string, input io.Reader, securities *security.Directory, boards *sector.Directory) (*Index, error) {
	if input == nil || securities == nil || metadata(source, nil).Validate() != nil {
		return nil, model.ErrInvalidRequest
	}
	raw, err := io.ReadAll(input)
	if err != nil {
		return nil, model.NewError(model.ErrTransport, err)
	}
	if !utf8.Valid(raw) {
		return nil, model.ErrParse
	}
	var a Archive
	if err := strictjson.Decode(raw, &a); err != nil {
		return nil, model.NewError(model.ErrParse, err)
	}
	if len(a.Rankings) == 0 && len(a.Labels) == 0 {
		return nil, model.ErrData
	}

	idx := &Index{source: source, securities: securities, boards: boards,
		rankings: make(map[content.ID]Snapshot), labels: make(map[security.ID][]LabelSet)}
	for i, s := range a.Rankings {
		if err := s.prepare(); err != nil {
			return nil, fmt.Errorf("ranking %d: %w", i+1, err)
		}
		if _, ok := idx.rankings[s.Origin.ID]; ok {
			return nil, model.NewError(model.ErrData, guanchao.ErrKeyConflict)
		}
		idx.rankings[s.Origin.ID] = s
	}
	type key struct {
		edition content.ID
		stock   security.ID
		day     model.Date
		kind    Kind
	}
	seen := make(map[key]bool)
	for i, set := range a.Labels {
		if err := set.prepare(); err != nil {
			return nil, fmt.Errorf("label set %d: %w", i+1, err)
		}
		k := key{set.Origin.ID, set.ID, set.Day, set.Kind}
		if seen[k] {
			return nil, model.NewError(model.ErrData, guanchao.ErrKeyConflict)
		}
		seen[k] = true
		idx.labels[set.ID] = append(idx.labels[set.ID], set)
	}
	return idx, nil
}

func metadata(source string, dates *model.DateRange) model.Provenance {
	return model.Provenance{Source: source, Method: model.MethodFile, Origin: model.OriginDerived,
		Coverage: model.Coverage{Market: model.MarketCN, Dates: dates}, Precision: model.PrecisionDate}
}

func (h *Header) prepare(count int, supplied bool) error {
	if h.Day.Validate() != nil || h.Origin.Validate() != nil || strings.TrimSpace(h.Scope) == "" {
		return model.ErrData
	}
	switch h.Status {
	case Denied:
		if count > 0 {
			return model.ErrUnauthorized
		}
		return nil
	case Complete, Partial, Truncated:
	default:
		return model.ErrData
	}
	if !supplied {
		return model.ErrData
	}
	if h.Total != nil {
		if count > *h.Total {
			return model.ErrData
		}
		if count < *h.Total {
			h.Status = Truncated
		}
	}
	if h.BackfilledAt != nil && earlier(model.Publication{At: h.BackfilledAt}, h.Origin.Published) {
		return model.ErrData
	}
	return nil
}

// earlier 仅在证据足以确认顺序时为真。同日披露的顺序另在比较时核验。
func earlier(a, b model.Publication) bool {
	i, err := model.LatestPublished([]model.VersionTimes{{Published: a}, {Published: b}})
	return err == nil && i == 1
}

func (h Header) available(asOf time.Time) error {
	if h.BackfilledAt != nil && h.BackfilledAt.Time().After(asOf) {
		return model.ErrNotCovered
	}
	ok, err := h.Origin.VisibleAt(asOf)
	if !ok && err == nil {
		return model.ErrNotCovered
	}
	if h.Status == Denied {
		return model.ErrUnauthorized
	}
	if err != nil {
		return model.NewError(model.ErrNotCovered, err)
	}
	return nil
}

func (s Status) gap() error {
	switch s {
	case Truncated:
		return model.NewError(model.ErrNotCovered, guanchao.ErrTruncated)
	case Partial:
		return model.ErrNotCovered
	}
	return nil
}

func copyOf[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func (h Header) clone() Header {
	h.Origin = h.Origin.Clone()
	h.Total = copyOf(h.Total)
	h.BackfilledAt = copyOf(h.BackfilledAt)
	return h
}

func (idx *Index) resolve(ctx context.Context, id security.ID, day model.Date, asOf time.Time) (*model.InstrumentID, error) {
	c, err := idx.securities.Resolve(ctx, security.Query{Market: model.MarketCN, Asset: model.AssetStock,
		ID: id, Day: day, AsOf: asOf})
	if err != nil {
		return nil, model.NewError(model.ErrNotCovered, err)
	}
	switch c.Instrument.Venue {
	case model.VenueXSHG, model.VenueXSHE, model.VenueBJSE:
		return &c.Instrument, nil
	default:
		return nil, model.ErrUnsupported
	}
}

func partial(causes []error) error {
	if err := errors.Join(causes...); err != nil {
		return model.NewError(model.ErrPartial, err)
	}
	return nil
}

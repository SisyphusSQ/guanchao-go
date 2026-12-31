package pcf

import (
	"context"
	"crypto/sha256"
	"errors"
	"io/fs"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/revision"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// ErrNotReceived 表示截至查询时刻，所选公开版本尚未取得。
var ErrNotReceived = errors.New("pcf: selected edition not received by cutoff")

// Edition 对应一个业务日的一个原件版本。Published 是该版公开时间，
// Collected 是本人取得该版的时间。Version 是非敏感档案标识，独立于文件格式版本。
// 更正版以 Replaces 标记被替换的同日原件。SHA256 是取得原件时记录的字节摘要。
type Edition struct {
	Version, Replaces string
	Published         model.Publication
	Collected         model.Instant
	SHA256            [sha256.Size]byte
}

func (e Edition) copy() Edition {
	if e.Published.At != nil {
		at := *e.Published.At
		e.Published.At = &at
	}
	return e
}

// ArchiveFile 将档案证据绑定到一个有权读取的相对路径。
// Bytes 可选，正数为取得时的字节数。字段格式、编码和根元素与 Query 相同。
type ArchiveFile struct {
	Edition
	Path     string `json:"-"`
	Bytes    int64
	ETF      model.InstrumentID
	Day      model.Date
	Format   Format
	Encoding table.Encoding
	SZRoot   string
}

func (f ArchiveFile) query() Query {
	return Query{ETF: f.ETF, Day: f.Day, Format: f.Format, Encoding: f.Encoding, SZRoot: f.SZRoot}
}

// ArchivedBasket 同时保留原件证据和当日清单。成分不代表基金全部持仓。
type ArchivedBasket struct {
	Edition
	Basket
}

type key struct {
	ETF model.InstrumentID
	Day model.Date
}

// Archive 仅保存清单索引。查询按业务日选中版本后才打开文件。
type Archive struct {
	source  string
	files   fs.FS
	entries map[key][]ArchiveFile
}

// NewArchive 从自备且已获权的文件元数据建立索引，不扫描文件或访问交易所。
// files 须是本人控制的只读文件系统，生命周期及并发安全由调用方负责。
func NewArchive(source string, files fs.FS, entries []ArchiveFile) (*Archive, error) {
	a := &Archive{source: source, files: files, entries: make(map[key][]ArchiveFile)}
	if files == nil || len(entries) == 0 || builtin.Reserved(source) || a.meta(entries[0].Day, entries[0].Day).Validate() != nil {
		return nil, model.ErrInvalidRequest
	}
	for _, f := range entries {
		if !fs.ValidPath(f.Path) || f.Path == "." || f.Bytes < 0 || f.SHA256 == [sha256.Size]byte{} ||
			strings.TrimSpace(f.Version) == "" || f.Version == f.Replaces || f.Collected.Time().IsZero() {
			return nil, model.ErrInvalidRequest
		}
		if err := f.query().validateFormat(); err != nil {
			return nil, err
		}
		visible, err := f.Published.VisibleAt(f.Collected.Time())
		// 当日取得日期级披露并不提供精确发布时间，仍按原始精度判断历史可见性。
		if err != nil && (!errors.Is(err, model.ErrTimeUncertain) || f.Published.Day == "" || f.Published.Zone == "") {
			return nil, err
		}
		if err == nil && !visible {
			return nil, model.ErrInvalidTime
		}
		f.Edition = f.Edition.copy()
		k := key{f.ETF, f.Day}
		a.entries[k] = append(a.entries[k], f)
	}
	return a, nil
}

func (a *Archive) meta(first, last model.Date) model.Provenance {
	return model.Provenance{Source: a.source, Method: model.MethodFile, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: model.MarketCN, Dates: &model.DateRange{Start: first, End: last}}}
}

func (a *Archive) selectFile(id model.InstrumentID, day model.Date, asOf time.Time) (ArchiveFile, error) {
	entries := a.entries[key{id, day}]
	order, err := revision.Order(entries, asOf, "", model.ErrVersionConflict, func(f ArchiveFile) (string, string, model.Publication) {
		return f.Version, f.Replaces, f.Published
	})
	if err != nil {
		return ArchiveFile{}, err
	}
	if len(order) == 0 {
		return ArchiveFile{}, model.ErrNotCovered
	}
	chosen := entries[order[len(order)-1]]
	if chosen.Collected.Time().After(asOf) {
		return ArchiveFile{}, model.NewError(model.ErrNotCovered, ErrNotReceived)
	}
	return chosen, nil
}

func (a *Archive) read(ctx context.Context, f ArchiveFile) (ArchivedBasket, error) {
	file, err := a.files.Open(f.Path)
	if err != nil {
		return ArchivedBasket{}, err
	}
	raw, readErr := readBytes(file)
	if err := errors.Join(readErr, file.Close()); err != nil {
		return ArchivedBasket{}, err
	}
	if f.Bytes > int64(len(raw)) {
		return ArchivedBasket{}, model.NewError(model.ErrData, guanchao.ErrTruncated)
	}
	if (f.Bytes > 0 && f.Bytes != int64(len(raw))) || sha256.Sum256(raw) != f.SHA256 {
		return ArchivedBasket{}, model.NewError(model.ErrData, guanchao.ErrSnapshotChanged)
	}
	b, err := parse(ctx, f.query(), raw)
	if err != nil {
		return ArchivedBasket{}, err
	}
	return ArchivedBasket{Edition: f.Edition.copy(), Basket: b}, nil
}

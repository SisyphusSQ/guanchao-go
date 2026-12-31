package flow

import (
	"context"
	"slices"
	"strconv"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func stockScope(venue model.Venue, dates model.DateRange, id model.InstrumentID) (guanchao.Scope, error) {
	if !validVenue(venue) || dates.Validate() != nil ||
		id != (model.InstrumentID{}) && (id.Validate() != nil || id.Asset != model.AssetStock || id.Venue != venue) {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return guanchao.Scope{Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Granularity: "day", Dates: &dates}, nil
}

func dayRange(d model.Date) model.DateRange { return model.DateRange{Start: d, End: d} }

// 仅核对已可见的披露。发布地的完整自然日可能跨越境内业务日的起点。
func checkDisclosureDate(p model.Publication, d model.Date) error {
	dates, err := p.DatesIn("Asia/Shanghai")
	if err != nil {
		return err
	}
	if dates.End < d {
		return model.ErrInvalidTime
	}
	if dates.Start < d {
		return model.ErrTimeUncertain
	}
	return nil
}

// readLocalPage 用下一条匹配记录的原始行号作游标，避免逐页重扫历史。
// 仅复制本页匹配行，完整性与覆盖范围由资料提供方补充。
func readLocalPage[T interface{ clone() T }](ctx context.Context, page *guanchao.Page[T], cursor string, size int, rows []T, match func(T) bool) error {
	return readIndexedPage(ctx, page, cursor, size, rows, nil, match)
}

// positions 为按原始次序排列的候选下标。nil 表示未建索引，游标始终是原始行号。
func readIndexedPage[T interface{ clone() T }](ctx context.Context, page *guanchao.Page[T], cursor string, size int, rows []T, positions []int, match func(T) bool) error {
	start, err := guanchao.PageNumber(cursor)
	if err != nil {
		return err
	}
	if start > 1 && start > len(rows) {
		return model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	page.Result.Completeness = model.Complete
	first, end := start-1, len(rows)
	if positions != nil {
		first, _ = slices.BinarySearch(positions, first)
		end = len(positions)
	}
	for pos := first; pos < end; pos++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		i := pos
		if positions != nil {
			i = positions[pos]
		}
		row := rows[i]
		if !match(row) {
			continue
		}
		if len(page.Result.Records) == size {
			page.Next = strconv.Itoa(i + 1)
			break
		}
		page.Result.Records = append(page.Result.Records, model.Record[T]{Value: row.clone()})
	}
	return nil
}

package flow

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/revision"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// QueryHolderCounts 保留户数的披露版本，仅在上季同口径有数时计算变化。
func QueryHolderCounts(ctx context.Context, c *guanchao.Client, sel guanchao.Selection, q HolderQuery) (HolderReport, error) {
	return queryHolders(ctx, c, sel, q, HolderCountsEndpoint())
}

// QueryHolderPositions 查询主要股东或独立机构持仓，不能从前列股东推导机构全体。
func QueryHolderPositions(ctx context.Context, c *guanchao.Client, sel guanchao.Selection, q HolderQuery) (HolderReport, error) {
	return queryHolders(ctx, c, sel, q, HolderPositionsEndpoint())
}

type holderPath = guanchao.Endpoint[HolderRequest, HolderEdition]

func queryHolders(ctx context.Context, c *guanchao.Client, sel guanchao.Selection, q HolderQuery, ep *holderPath) (HolderReport, error) {
	if c == nil || q.AsOf.IsZero() {
		return HolderReport{}, model.ErrInvalidRequest
	}
	out := HolderReport{Query: q}
	var err error
	out.Current, err = queryHolderPeriod(ctx, c, sel, q, ep)
	if err != nil {
		return out, err
	}

	// 每一季只和紧邻的上一季比较。年报和次年一季报可以同日发布。
	d, _ := time.Parse(time.DateOnly, string(q.Date))
	prior, err := model.ParseDate(time.Date(d.Year(), d.Month()-2, 0, 0, 0, 0, 0, time.UTC).Format(time.DateOnly))
	if err != nil {
		return out, model.ErrInvalidRequest
	}
	q.Date = prior
	out.Previous, err = queryHolderPeriod(ctx, c, sel, q, ep)
	if err != nil && out.Previous.Status != HolderUnavailable {
		return out, err
	}
	if out.Current.Selected == nil || out.Previous.Selected == nil {
		return out, nil
	}
	if q.Table == HolderCounts {
		err = out.compareCounts()
	} else {
		err = out.comparePositions()
	}
	return out, err
}

func queryHolderPeriod(ctx context.Context, c *guanchao.Client, sel guanchao.Selection, q HolderQuery, ep *holderPath) (HolderPeriod, error) {
	period := HolderPeriod{Date: q.Date, Status: HolderFailed}
	raw, err := guanchao.Query(ctx, c, ep, sel, q.HolderRequest)
	if err != nil {
		// 后页可能有更正，不能用已收部分选版。
		if raw.Completeness == model.NotCovered || raw.Completeness == "" && errors.Is(err, model.ErrNotCovered) {
			period.Status = HolderUnavailable
		}
		return period, err
	}
	if raw.Meta.Origin != model.OriginRaw {
		return period, model.ErrProtocol
	}
	var rows []model.Record[HolderEdition]
	seen := make(map[string]int)
	for _, r := range raw.Records {
		v := r.Value
		meta := raw.Meta
		if r.Meta != nil {
			meta = *r.Meta
		}
		if v.HolderRequest != q.HolderRequest || meta.Origin != model.OriginRaw || meta.Coverage.Dates == nil || !meta.Coverage.Dates.Contains(q.Date) {
			return period, model.ErrProtocol
		}
		if i, ok := seen[v.Version]; ok && reflect.DeepEqual(rows[i].Value, v) {
			continue
		}
		seen[v.Version] = len(rows)
		if meta.Collected != nil && meta.Collected.Time().After(q.AsOf) {
			meta.Collected = nil
		}
		r.Meta = &meta
		rows = append(rows, r)
	}
	order, err := revision.Order(rows, q.AsOf, "", ErrHolderConflict, func(r model.Record[HolderEdition]) (string, string, model.Publication) {
		return r.Value.Version, r.Value.Replaces, r.Value.Published
	})
	if errors.Is(err, model.ErrNotCovered) {
		period.Status = HolderUnavailable
		return period, err
	}
	if err != nil {
		return period, err
	}
	if len(order) == 0 {
		period.Status = HolderUnpublished
		return period, nil
	}
	period.MissingOriginal = rows[order[0]].Value.Replaces != ""
	for i, index := range order {
		row := rows[index]
		v := row.Value
		if !label.MatchString(v.Version) || v.Replaces != "" && !label.MatchString(v.Replaces) ||
			strings.TrimSpace(v.Reference) == "" {
			return period, model.ErrData
		}
		if err := checkDisclosureDate(v.Published, v.Date); err != nil {
			return period, model.NewError(model.ErrData, err)
		}
		if i < len(order)-1 {
			period.History = append(period.History, row)
			continue
		}
		if err := period.normalize(v); err != nil {
			return period, model.NewError(model.ErrData, err)
		}
		period.Selected = &row
		period.Status = HolderPublished
	}
	return period, nil
}

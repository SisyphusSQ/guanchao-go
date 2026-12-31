package pcf

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// HistoryQuery 的 Days 是由调用方按产品和当时适用日历核实的业务日，需严格递增。
// AsOf 为公开和本人取得的共同截止时刻。不会把文件中的估值日用作清单日。
type HistoryQuery struct {
	ETF  model.InstrumentID
	Days []model.Date
	AsOf time.Time
}

func (q HistoryQuery) describe() (guanchao.Scope, error) {
	if q.ETF.Validate() != nil || q.ETF.Market != model.MarketCN || q.ETF.Asset != model.AssetETF ||
		q.ETF.Venue != model.VenueXSHG && q.ETF.Venue != model.VenueXSHE || len(q.Days) == 0 || q.AsOf.IsZero() {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	for i, d := range q.Days {
		if d.Validate() != nil || i > 0 && d <= q.Days[i-1] {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
	}
	s := scope(q.ETF.Venue)
	s.Dates = &model.DateRange{Start: q.Days[0], End: q.Days[len(q.Days)-1]}
	return s, nil
}

var historyEndpoint = guanchao.NewEndpoint[HistoryQuery, ArchivedBasket]("etf.basket_history", HistoryQuery.describe)

// HistoryEndpoint 返回自备文件的按日、按版本查询端点。
func HistoryEndpoint() *guanchao.Endpoint[HistoryQuery, ArchivedBasket] {
	ep := *historyEndpoint
	return &ep
}

// RegisterFor 只为档案包含的市场和调用方已核实的文件使用环境注册。
// 此操作不授予原始披露方的下载、留存或服务器使用权。
func (a *Archive) RegisterFor(c *guanchao.Client, env guanchao.Environment) error {
	var scopes []guanchao.Scope
	seen := make(map[model.Venue]bool)
	for k := range a.entries {
		if venue := k.ETF.Venue; !seen[venue] {
			seen[venue] = true
			scopes = append(scopes, scope(venue))
		}
	}
	return guanchao.RegisterFor(c, historyEndpoint, a.source, model.MethodFile, scopes, archiveProvider{a}, env)
}

type archiveProvider struct{ a *Archive }

func (p archiveProvider) FetchPage(ctx context.Context, q HistoryQuery, cursor string) (guanchao.Page[ArchivedBasket], error) {
	if cursor != "" {
		return guanchao.Page[ArchivedBasket]{}, guanchao.ErrCursor
	}
	return guanchao.Page[ArchivedBasket]{Result: p.a.lookup(ctx, q)}, nil
}

// Lookup 按指定业务日返回截至 AsOf 的最新公开版本。该版未取得、缺件或校验失败均不回退。
// 遇到拒权、限流、额度耗尽或取消后不再打开后续文件。
func (a *Archive) Lookup(ctx context.Context, q HistoryQuery) (model.Result[ArchivedBasket], error) {
	if _, err := q.describe(); err != nil {
		return model.Result[ArchivedBasket]{}, err
	}
	out := a.lookup(ctx, q)
	return out, out.Err()
}

func (a *Archive) lookup(ctx context.Context, q HistoryQuery) model.Result[ArchivedBasket] {
	last := q.Days[len(q.Days)-1]
	out := model.Result[ArchivedBasket]{Meta: a.meta(q.Days[0], last), Completeness: model.Complete}
days:
	for _, day := range q.Days {
		meta := a.meta(day, day)
		var b ArchivedBasket
		err := ctx.Err()
		if err == nil {
			var file ArchiveFile
			file, err = a.selectFile(q.ETF, day, q.AsOf)
			if err == nil {
				b, err = a.read(ctx, file)
			}
		}
		if err == nil {
			meta.Collected = &b.Collected
			out.Records = append(out.Records, model.Record[ArchivedBasket]{Value: b, Meta: &meta})
			continue
		}
		failure := model.Failure{Instrument: &q.ETF, Coverage: meta.Coverage, Object: "file", Err: archiveError(err)}
		switch failure.Err.Kind {
		case model.ErrUnauthorized, model.ErrRateLimited, model.ErrQuota, model.ErrTimeout, model.ErrCanceled:
			failure.Coverage.Dates.End = last
			out.Failures = append(out.Failures, failure)
			break days
		}
		out.Failures = append(out.Failures, failure)
	}
	if len(out.Failures) > 0 {
		out.Completeness = model.Partial
		if len(out.Records) == 0 {
			out.Completeness = model.Failed
		}
	}
	return out
}

func archiveError(err error) *model.QueryError {
	kind := model.ErrData
	switch {
	case errors.Is(err, fs.ErrPermission), errors.Is(err, model.ErrUnauthorized):
		kind = model.ErrUnauthorized
	case errors.Is(err, model.ErrRateLimited):
		kind = model.ErrRateLimited
	case errors.Is(err, model.ErrQuota):
		kind = model.ErrQuota
	case errors.Is(err, io.ErrUnexpectedEOF):
		kind = model.ErrParse
		err = errors.Join(err, guanchao.ErrTruncated)
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, model.ErrTimeUncertain):
		kind = model.ErrNotCovered
	default:
		if kinds := model.ErrorKinds(err); len(kinds) > 0 {
			kind = kinds[0]
		}
	}
	return model.NewError(kind, err)
}

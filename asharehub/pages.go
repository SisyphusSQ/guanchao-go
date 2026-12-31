package asharehub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/quotereport"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ErrUnversionedPages 表示偏移分页没有跨页一致性凭证，不代表已经观测到改版。
var ErrUnversionedPages = errors.New("asharehub: pages have no snapshot identity")

// ErrParticipantCount 表示原报参与记录数与本次查询行数不符，具体原因待核。
var ErrParticipantCount = errors.New("asharehub: participant count mismatch")

// Position 记录原报证券、业务日、页内位置和该页接收时间。Row 从 1 开始。
type Position struct {
	ID          model.InstrumentID
	Day         model.Date
	Received    model.Instant
	Offset, Row int
}

func read(ctx context.Context, p Product, params url.Values) ([]json.RawMessage, model.Instant, error) {
	r, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodGet, URL: p.url() + "?" + params.Encode(), RequireAuth: true})
	if err != nil {
		if r.StatusCode == http.StatusUnprocessableEntity {
			err = model.NewError(model.ErrInvalidRequest, err)
		}
		return nil, model.Instant{}, err
	}
	at, err := quotereport.Received(r)
	if err != nil {
		return nil, model.Instant{}, err
	}
	var rows []json.RawMessage
	if json.Unmarshal(r.Body, &rows) != nil || rows == nil {
		return nil, at, model.ErrProtocol
	}
	return rows, at, nil
}

// 跨页只按来源排序键检查。不得用位置、名称或文本作为活动身份。
type decoder[T any] func(Position, json.RawMessage) (key string, value T, issue error)

func collect[T any](ctx context.Context, cursor string, p Product, q DayQuery, params url.Values, expected *int, decode decoder[T]) (guanchao.Page[T], error) {
	var page guanchao.Page[T]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	params.Set("symbol", q.symbol())
	params.Set("start_date", q.date())
	params.Set("end_date", q.date())
	params.Set("limit", strconv.Itoa(q.Limit))
	out := &page.Result
	cov := model.Coverage{Market: q.ID.Market, Dates: &model.DateRange{Start: q.Day, End: q.Day}}
	out.Meta = model.Provenance{Source: Source, Origin: model.OriginRaw, Method: model.MethodOnline, Coverage: cov, Precision: model.PrecisionDate}
	out.Completeness = model.Complete
	fail := func(object string, err error) {
		kind := model.ErrData
		if qe, ok := err.(*model.QueryError); ok {
			kind = qe.Kind
		} else if k := model.ErrorKinds(err); len(k) > 0 {
			kind = k[0]
		}
		out.Failures = append(out.Failures, model.Failure{Instrument: &q.ID, Coverage: cov, Object: object, Err: model.NewError(kind, err)})
	}
	offset := 0
	stop := func(err error) {
		if offset != 0 {
			err = errors.Join(err, guanchao.ErrTruncated)
		}
		fail(fmt.Sprintf("offset.%d", offset), err)
	}
	previous := ""
	for i := 0; ; i++ {
		if i == q.MaxPages {
			stop(model.NewError(model.ErrNotCovered, guanchao.ErrPageLimit))
			break
		}
		params.Set("offset", strconv.Itoa(offset))
		rows, at, err := read(ctx, p, params)
		if !at.Time().IsZero() {
			out.Meta.Collected = &at
		}
		if err != nil {
			stop(err)
			break
		}
		if len(rows) > q.Limit {
			stop(model.ErrProtocol)
			break
		}
		meta := out.Meta
		broken := false
		for j, raw := range rows {
			pos := Position{ID: q.ID, Day: q.Day, Received: at, Offset: offset, Row: j + 1}
			key, row, issue := decode(pos, raw)
			object := fmt.Sprintf("row.%d", offset+j+1)
			if issue != nil {
				fail(object, issue)
			}
			if key == "" {
				broken = true
				continue
			}
			if key <= previous {
				fail(object, model.NewError(model.ErrProtocol, guanchao.ErrSnapshotChanged))
				broken = true
				continue
			}
			previous = key
			out.Records = append(out.Records, model.Record[T]{Value: row, Meta: &meta})
		}
		offset += len(rows)
		if len(rows) < q.Limit {
			if p == SurveyParticipants && expected == nil && offset == 0 {
				fail("participant_count", model.ErrNotCovered)
			}
			if expected != nil && offset != *expected {
				err := ErrParticipantCount
				if offset < *expected {
					err = errors.Join(err, guanchao.ErrTruncated)
				}
				fail("participant_count", model.NewError(model.ErrData, err))
			}
			if i > 0 {
				fail("pages", model.NewError(model.ErrNotCovered, ErrUnversionedPages))
			}
			break
		}
		if broken {
			stop(model.ErrProtocol)
			break
		}
	}
	if len(out.Failures) > 0 {
		out.Completeness = model.Partial
		if len(out.Records) == 0 {
			out.Completeness = model.Failed
		}
	}
	return page, nil
}

type identity struct {
	Symbol string
	Date   string `json:"surv_date"`
	Event  string `json:"event_id"`
}

func (q DayQuery) accepts(raw json.RawMessage, id *identity, v any) bool {
	return strictjson.DecodeExtensible(raw, v) == nil && id.Symbol == q.symbol() && id.Date == q.date() && validKey(id.Event)
}

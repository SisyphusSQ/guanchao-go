package guanchao_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

type dayPage = guanchao.Page[dailySample]
type dayFetch func(context.Context, dailyRequest, string) (dayPage, error)

func (fn dayFetch) FetchPage(ctx context.Context, q dailyRequest, cursor string) (dayPage, error) {
	return fn(ctx, q, cursor)
}

func pagedClient(t *testing.T, fetch dayFetch) (*guanchao.Client, guanchao.Selection) {
	t.Helper()
	c := guanchao.NewClient()
	s := guanchao.Selection{Source: "pages", Method: model.MethodCustom}
	scope, err := dailyScope(sampleRequest())
	if err != nil {
		t.Fatal(err)
	}
	if err := guanchao.Register(c, sampleDaily, s.Source, s.Method, []guanchao.Scope{scope}, fetch); err != nil {
		t.Fatal(err)
	}
	return c, s
}

func TestQueryAndPageAgree(t *testing.T) {
	const token = "example-private-cursor"
	calls := 0
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c, s := pagedClient(t, func(got context.Context, q dailyRequest, cursor string) (dayPage, error) {
		if got != ctx || q != sampleRequest() {
			t.Fatal("provider did not receive caller context and request")
		}
		calls++
		page := samplePage(q, "pages", model.MethodCustom, model.DecimalFromInt(10))
		switch cursor {
		case "":
			page.Next = token
			page.Result.Records = nil
		case token:
			delay := time.Minute
			page.Result.Meta.Delay = &delay
		default:
			t.Fatalf("unexpected cursor")
		}
		return page, nil
	})
	first, err := guanchao.QueryPage(ctx, c, sampleDaily, s, sampleRequest(), "")
	if err != nil || first.Next != token || calls != 1 || !first.Result.Empty() {
		t.Fatalf("intermediate page: %v %v", first, err)
	}
	data, err := json.Marshal(first)
	if err != nil || strings.Contains(fmt.Sprintf("%s %+v %#v", data, first, first), token) {
		t.Fatal("cursor in public output")
	}
	last, err := guanchao.QueryPage(ctx, c, sampleDaily, s, sampleRequest(), first.Next)
	if err != nil || last.Next != "" || calls != 2 || len(last.Result.Records) != 1 {
		t.Fatalf("last page: %v %v", last, err)
	}
	all, err := guanchao.Query(ctx, c, sampleDaily, s, sampleRequest())
	if err != nil || calls != 4 || len(all.Records) != 1 || all.Records[0].Value != last.Result.Records[0].Value {
		t.Fatalf("aggregate: %v %v", all, err)
	}
	if meta := all.Records[0].Meta; meta == nil || meta.Delay == nil || *meta.Delay != time.Minute {
		t.Fatal("lost later page provenance")
	}
}

func TestInterruptedQueryPreservesRecords(t *testing.T) {
	for _, tc := range []struct {
		name  string
		calls int
		want  error
	}{
		{"cancel", 1, context.Canceled},
		{"cycle", 2, model.ErrProtocol},
		{"failure", 2, model.ErrUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			calls := 0
			c, s := pagedClient(t, func(_ context.Context, q dailyRequest, cursor string) (dayPage, error) {
				calls++
				if calls > tc.calls {
					t.Fatal("continued after interruption")
				}
				page := samplePage(q, "pages", model.MethodCustom, model.DecimalFromInt(9))
				page.Next = "again"
				if tc.name == "cancel" {
					cancel()
				}
				if tc.name == "failure" && cursor != "" {
					return dayPage{}, model.NewError(model.ErrUnauthorized, errors.New("private-response"))
				}
				return page, nil
			})
			batch, err := guanchao.Query(ctx, c, sampleDaily, s, sampleRequest())
			if !errors.Is(err, model.ErrPartial) || !errors.Is(err, tc.want) || strings.Contains(err.Error(), "private-response") ||
				calls != tc.calls || len(batch.Records) != 1 || len(batch.Failures) != 1 || !errors.Is(batch.Err(), tc.want) {
				t.Fatalf("interrupted: %v %v calls=%d", batch, err, calls)
			}
		})
	}
}

func TestQueryWithTotal(t *testing.T) {
	integer := func(n int) *int { return &n }
	for _, tc := range []struct {
		name        string
		first, last *int
		empty       bool
		want        *int
		fail        error
	}{
		{name: "unknown"},
		{name: "empty", last: integer(0), empty: true, want: integer(0)},
		{name: "overlap", first: integer(1), want: integer(1)},
		{name: "late", last: integer(2), want: integer(2)},
		{name: "short", first: integer(3), fail: guanchao.ErrTruncated},
		{name: "changed", first: integer(2), last: integer(1), fail: guanchao.ErrSnapshotChanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, sel := pagedClient(t, func(_ context.Context, q dailyRequest, cursor string) (dayPage, error) {
				page := samplePage(q, "pages", model.MethodCustom, model.DecimalFromInt(10))
				if tc.empty {
					page.Result.Records = nil
				}
				if cursor == "" {
					page.Next, page.Info.Total = "next", tc.first
				} else {
					page.Info.Total = tc.last
				}
				return page, nil
			})
			raw, total, err := guanchao.QueryWithTotal(context.Background(), c, sampleDaily, sel, sampleRequest())
			if !errors.Is(err, tc.fail) || (total == nil) != (tc.want == nil) {
				t.Fatalf("声明总数与成功状态不符: %v %v", total, err)
			}
			if total != nil && (*total != *tc.want || total == tc.first || total == tc.last) {
				t.Fatal("未保留来源总数副本")
			}
			if tc.name == "overlap" && len(raw.Records) != 2 {
				t.Fatal("通用取页不能提前按值去重")
			}
		})
	}
}

func TestQueryRejectsConflictingProvenance(t *testing.T) {
	for _, field := range []string{"source", "method", "market", "truncated", "record"} {
		t.Run(field, func(t *testing.T) {
			c, s := pagedClient(t, func(_ context.Context, q dailyRequest, _ string) (dayPage, error) {
				page := samplePage(q, "pages", model.MethodCustom, model.DecimalFromInt(10))
				meta := &page.Result.Meta
				switch field {
				case "source":
					meta.Source = "another"
				case "method":
					meta.Method = model.MethodFile
				case "market":
					meta.Coverage.Market = "ZZ"
				case "truncated":
					meta.Coverage.Dates.End = "2024-04-02"
				case "record":
					override := *meta
					override.Source = "another"
					page.Result.Records[0].Meta = &override
				}
				return page, nil
			})
			result, err := guanchao.Query(context.Background(), c, sampleDaily, s, sampleRequest())
			if !errors.Is(err, model.ErrProtocol) || len(result.Records) != 0 {
				t.Fatalf("accepted incompatible result: %v %v", result, err)
			}
		})
	}
}

func TestQueryPreservesOuterFailureKind(t *testing.T) {
	c, s := pagedClient(t, func(context.Context, dailyRequest, string) (dayPage, error) {
		return dayPage{}, fmt.Errorf("reader: %w", model.NewError(model.ErrProtocol, model.ErrData))
	})
	_, err := guanchao.Query(context.Background(), c, sampleDaily, s, sampleRequest())
	var detail *model.QueryError
	if !errors.As(err, &detail) || detail.Kind != model.ErrProtocol || !errors.Is(err, model.ErrData) {
		t.Fatalf("lost outer category or inner cause: %v", err)
	}
}

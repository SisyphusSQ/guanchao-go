package guanchao_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

type event struct {
	Day      model.Date
	ID       string
	Revision int
	Value    string
}

func eventKey(e event) string { return fmt.Sprintf("%s/%s/%d", e.Day, e.ID, e.Revision) }

type eventPage = guanchao.Page[event]
type eventPlan = guanchao.Pagination[dailyRequest, event]
type eventProvider func(context.Context, dailyRequest, string) (eventPage, error)

func (p eventProvider) FetchPage(ctx context.Context, q dailyRequest, cursor string) (eventPage, error) {
	return p(ctx, q, cursor)
}

var events = guanchao.NewEndpoint[dailyRequest, event]("fixture.events", dailyScope)
var eventSource = guanchao.Selection{Source: "events", Method: model.MethodCustom}

func eventClient(t testing.TB, p eventProvider, opts ...guanchao.Option) *guanchao.Client {
	t.Helper()
	c := guanchao.NewClient(opts...)
	scope, err := dailyScope(sampleRequest())
	if err != nil {
		t.Fatal(err)
	}
	if err := guanchao.Register(c, events, eventSource.Source, eventSource.Method, []guanchao.Scope{scope}, p); err != nil {
		t.Fatal(err)
	}
	return c
}

func eventResult(q dailyRequest, rows ...event) eventPage {
	page := eventPage{Result: model.Result[event]{
		Meta: model.Provenance{Source: eventSource.Source, Method: eventSource.Method,
			Coverage: model.Coverage{Market: q.ID.Market, Dates: &q.Dates}, Precision: model.PrecisionDate, Origin: model.OriginRaw},
		Completeness: model.Complete,
	}, Info: guanchao.PageInfo{Snapshot: secretMarker}}
	for _, r := range rows {
		page.Result.Records = append(page.Result.Records, model.Record[event]{Value: r})
	}
	return page
}

// 同日独立事件和修订各有身份。首尾页交叠，中间页为空，末页只有一条新记录。
func fixturePage(q dailyRequest, cursor string) (eventPage, error) {
	a := event{"2024-04-01", "A", 1, "a"}
	b := event{"2024-04-01", "B", 1, "b"}
	revision := event{"2024-04-01", "A", 2, "changed"}
	c := event{"2024-04-03", "C", 1, "c"}
	total := 4
	var page eventPage
	switch cursor {
	case "":
		page = eventResult(q, b, a, a)
		page.Next = secretMarker
	case secretMarker:
		page = eventResult(q)
		page.Next = "tail"
	case "tail":
		page = eventResult(q, revision, b)
		page.Next = "last"
	case "last":
		page = eventResult(q, c)
	default:
		return eventPage{}, guanchao.ErrCursor
	}
	page.Info.Total = &total
	return page, nil
}

func TestStreamResumeAtEveryBoundary(t *testing.T) {
	ctx := context.Background()
	plan := eventPlan{Key: eventKey, Version: "fixture-v1"}
	q := sampleRequest()
	full := eventClient(t, func(_ context.Context, q dailyRequest, cursor string) (eventPage, error) {
		return fixturePage(q, cursor)
	})
	batch, err := guanchao.QueryBatch(ctx, full, events, eventSource, []dailyRequest{q}, plan)
	if err != nil || len(batch) != 1 || len(batch[0].Result.Records) != 4 || batch[0].Result.Validate() != nil {
		t.Fatal("invalid full snapshot")
	}
	want := []string{"2024-04-01/A/1", "2024-04-01/A/2", "2024-04-01/B/1", "2024-04-03/C/1"}
	for i, r := range batch[0].Result.Records {
		if eventKey(r.Value) != want[i] {
			t.Fatal("unexpected order or lost independent event")
		}
	}
	for failAt := range 4 {
		t.Run(fmt.Sprintf("page-%d", failAt+1), func(t *testing.T) {
			calls := 0
			c := eventClient(t, func(_ context.Context, q dailyRequest, cursor string) (eventPage, error) {
				calls++
				if calls == failAt+1 {
					return eventPage{}, model.ErrTimeout
				}
				return fixturePage(q, cursor)
			})
			var keys []string
			var saved []byte
			consume := func(page model.Result[event], next guanchao.Checkpoint) error {
				data, err := next.MarshalBinary()
				if err != nil {
					return err
				}
				saved = data
				for _, r := range page.Records {
					keys = append(keys, eventKey(r.Value))
				}
				return nil
			}
			state, err := guanchao.Stream(ctx, c, events, eventSource, q, plan, guanchao.Checkpoint{}, consume)
			p := state.Checkpoint.Progress()
			if !errors.Is(err, model.ErrTimeout) || errors.Is(err, model.ErrPartial) != (failAt > 0) || p.Pages != failAt ||
				p.Done || p.Remaining == nil || *p.Remaining.Dates != q.Dates || p.Confirmed != nil || p.Records != len(keys) {
				t.Fatalf("incomplete boundary: %v %v", p, err)
			}
			assertRedacted(t, state.Checkpoint)
			var restored guanchao.Checkpoint
			if saved != nil {
				if err := restored.UnmarshalBinary(saved); err != nil {
					t.Fatal(err)
				}
			}
			state, err = guanchao.Stream(ctx, c, events, eventSource, q, plan, restored, consume)
			p = state.Checkpoint.Progress()
			slices.Sort(keys)
			if err != nil || !p.Done || p.Pages != 4 || p.Records != 4 || p.Remaining != nil || p.Confirmed == nil ||
				*p.Confirmed.Dates != q.Dates || calls != 5 || !slices.Equal(keys, want) {
				t.Fatalf("resume: %v err=%v calls=%d keys=%v", p, err, calls, keys)
			}
			if err := restored.UnmarshalBinary(saved); err != nil {
				t.Fatal(err)
			}
			if _, err := guanchao.Stream(ctx, c, events, eventSource, q, plan, restored, consume); err != nil || calls != 5 {
				t.Fatal("resuming a completed snapshot issued a read")
			}
		})
	}
}

func TestStreamConsumerCommitAndBinding(t *testing.T) {
	ctx := context.Background()
	q := sampleRequest()
	plan := eventPlan{Key: eventKey}
	calls := 0
	provider := eventProvider(func(_ context.Context, q dailyRequest, cursor string) (eventPage, error) {
		calls++
		return fixturePage(q, cursor)
	})
	c := eventClient(t, provider)
	other := guanchao.Selection{Source: "different", Method: model.MethodCustom}
	scope, _ := dailyScope(q)
	if err := guanchao.Register(c, events, other.Source, other.Method, []guanchao.Scope{scope}, provider); err != nil {
		t.Fatal(err)
	}
	refused := errors.New("consumer failed")
	var committed guanchao.Checkpoint
	state, err := guanchao.Stream(ctx, c, events, eventSource, q, plan, guanchao.Checkpoint{}, func(_ model.Result[event], next guanchao.Checkpoint) error {
		if next.Progress().Pages == 2 {
			return refused
		}
		committed = next
		return nil
	})
	if !errors.Is(err, refused) || !errors.Is(err, model.ErrPartial) || state.Checkpoint.Progress().Pages != 1 {
		t.Fatalf("lost commit: %v", err)
	}
	if _, err := committed.MarshalBinary(); err != nil {
		t.Fatal(err)
	}
	edited, _ := committed.MarshalBinary()
	edited[len(edited)-1] ^= 1
	if err := committed.UnmarshalBinary(edited); !errors.Is(err, guanchao.ErrCursor) {
		t.Fatal("accepted damaged checkpoint")
	}
	changed := q
	changed.ID.Code = "000002"
	for _, tc := range []struct {
		selection guanchao.Selection
		q         dailyRequest
		plan      eventPlan
	}{
		{other, q, plan}, {eventSource, changed, plan}, {eventSource, q, eventPlan{Key: eventKey, Version: "different"}},
	} {
		_, err := guanchao.Stream(ctx, c, events, tc.selection, tc.q, tc.plan, committed, func(model.Result[event], guanchao.Checkpoint) error { return nil })
		if !errors.Is(err, guanchao.ErrCursor) || calls != 2 {
			t.Fatal("mismatched continuation reached provider")
		}
	}
	rest, err := guanchao.Stream(ctx, c, events, eventSource, q, plan, committed, func(model.Result[event], guanchao.Checkpoint) error { return nil })
	if err != nil || !rest.Checkpoint.Progress().Done || calls != 5 || committed.Progress().Pages != 1 {
		t.Fatal("checkpoint did not retain original boundary")
	}
	data, err := json.Marshal(committed)
	if err != nil || strings.Contains(string(data), secretMarker) {
		t.Fatal("ordinary JSON leaked cursor")
	}
}

func TestStreamStopsBeforeUnconfirmedPage(t *testing.T) {
	q := sampleRequest()
	for _, tc := range []struct {
		name string
		want error
	}{
		{"expired", guanchao.ErrCursor},
		{"loop", guanchao.ErrCursor},
		{"rotated", guanchao.ErrRepeatedPage},
		{"conflict", guanchao.ErrKeyConflict},
		{"short", guanchao.ErrTruncated},
		{"missing next", guanchao.ErrTruncated},
		{"explicit truncation", guanchao.ErrTruncated},
		{"snapshot", guanchao.ErrSnapshotChanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			c := eventClient(t, func(_ context.Context, q dailyRequest, cursor string) (eventPage, error) {
				calls++
				if calls > 2 {
					t.Fatal("continued after unconfirmed page")
				}
				if cursor == "" {
					return fixturePage(q, cursor)
				}
				p := eventResult(q, event{q.Dates.End, "C", 1, "c"})
				switch tc.name {
				case "expired":
					return eventPage{}, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
				case "loop":
					p.Next = cursor
				case "rotated":
					p, _ = fixturePage(q, "")
					slices.Reverse(p.Result.Records)
					p.Next = "rotated"
				case "conflict":
					p = eventResult(q, event{q.Dates.Start, "A", 1, "different"})
				case "short": // 不返回下一页，唯一记录数仍小于供应商在第一页承诺的总数。
				case "missing next":
					p.Info.More = true
				case "explicit truncation":
					p.Info.Truncated = true
				case "snapshot":
					p.Info.Snapshot = "other"
				}
				return p, nil
			})
			consumed := 0
			state, err := guanchao.Stream(context.Background(), c, events, eventSource, q, eventPlan{Key: eventKey}, guanchao.Checkpoint{},
				func(model.Result[event], guanchao.Checkpoint) error { consumed++; return nil })
			progress := state.Checkpoint.Progress()
			if !errors.Is(err, tc.want) || !errors.Is(err, model.ErrPartial) || consumed != 1 || calls != 2 || progress.Done ||
				progress.Pages != 1 || progress.Records != 2 || progress.Remaining == nil || *progress.Remaining.Dates != q.Dates {
				t.Fatalf("unexpected boundary: %v, %v, calls=%d", progress, err, calls)
			}
			if tc.want == guanchao.ErrTruncated && (state.Pending == nil || state.Pending.Completeness != model.Partial ||
				len(state.Pending.Records) != 1 || !errors.Is(state.Pending.Err(), model.ErrNotCovered)) {
				t.Fatal("truncated page lost its records or failure")
			}
		})
	}
}

func TestPartialPageTruncation(t *testing.T) {
	q := sampleRequest()
	for _, tc := range []struct {
		name               string
		info               guanchao.PageInfo
		next               string
		already, truncated bool
	}{
		{"explicit", guanchao.PageInfo{Truncated: true}, "unused", false, true},
		{"missing cursor", guanchao.PageInfo{More: true}, "", false, true},
		{"numbered", guanchao.PageInfo{Number: 1, More: true}, "", false, false},
		{"cursor supplied", guanchao.PageInfo{More: true}, "next", false, false},
		{"reported twice", guanchao.PageInfo{Truncated: true}, "", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := eventResult(q, event{q.Dates.End, "A", 1, "a"})
			p.Info, p.Next = tc.info, tc.next
			p.Result.Completeness = model.Partial
			coverage := p.Result.Meta.Coverage
			backing := []model.Failure{
				{Coverage: coverage, Object: "restricted", Err: model.NewError(model.ErrUnauthorized, nil)},
				{Coverage: coverage, Object: "separate", Err: model.NewError(model.ErrQuota, nil)},
			}
			p.Result.Failures = backing[:1]
			if tc.already {
				p.Result.Failures = append(slices.Clone(p.Result.Failures), model.Failure{Coverage: coverage, Err: model.NewError(model.ErrNotCovered, guanchao.ErrTruncated)})
			}
			c := eventClient(t, func(context.Context, dailyRequest, string) (eventPage, error) {
				return p, model.ErrTransport
			})
			got, err := guanchao.QueryPage(context.Background(), c, events, eventSource, q, "")
			if !errors.Is(err, model.ErrUnauthorized) || !errors.Is(err, model.ErrTransport) || errors.Is(err, guanchao.ErrTruncated) != tc.truncated {
				t.Fatal(err)
			}
			if tc.truncated && (got.Next != "" || len(got.Result.Failures) != 2) || len(got.Result.Records) != 1 {
				t.Fatal(got)
			}
			if backing[1].Object != "separate" {
				t.Fatal("追加失败改写了来源持有的另一条记录")
			}
		})
	}
}

func TestPartialTruncationRecovery(t *testing.T) {
	ctx := context.Background()
	q := sampleRequest()
	plan := eventPlan{Key: eventKey}
	recovered := false
	c := eventClient(t, func(_ context.Context, q dailyRequest, cursor string) (eventPage, error) {
		if cursor == "" {
			p := eventResult(q, event{q.Dates.Start, "A", 1, "a"})
			p.Next = "second"
			return p, nil
		}
		if cursor != "second" {
			t.Fatal("不能跳过未确认页")
		}
		p := eventResult(q, event{q.Dates.End, "B", 1, "b"})
		if !recovered {
			p.Result.Completeness, p.Info.Truncated = model.Partial, true
			p.Result.Failures = []model.Failure{{Coverage: p.Result.Meta.Coverage, Object: "restricted", Err: model.NewError(model.ErrUnauthorized, nil)}}
		}
		return p, nil
	})
	check := func(err error) {
		t.Helper()
		if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrUnauthorized) || !errors.Is(err, guanchao.ErrTruncated) {
			t.Fatal(err)
		}
	}
	raw, err := guanchao.Query(ctx, c, events, eventSource, q)
	check(err)
	check(raw.Err())
	if len(raw.Records) != 2 {
		t.Fatal(raw)
	}
	items, err := guanchao.QueryBatch(ctx, c, events, eventSource, []dailyRequest{q}, plan)
	check(err)
	item := items[0]
	check(item.Result.Err())
	if len(item.Result.Records) != 1 || item.Pending == nil || len(item.Pending.Records) != 1 || item.Checkpoint.Progress().Pages != 1 {
		t.Fatal(item)
	}
	check(item.Pending.Err())
	recovered = true
	var delivered []string
	done, err := guanchao.Stream(ctx, c, events, eventSource, q, plan, item.Checkpoint, func(r model.Result[event], _ guanchao.Checkpoint) error {
		for _, row := range r.Records {
			delivered = append(delivered, row.Value.ID)
		}
		return nil
	})
	if err != nil || !done.Checkpoint.Progress().Done || !slices.Equal(delivered, []string{"B"}) {
		t.Fatal(done, delivered, err)
	}
}

func TestBatchPreservesSeparateRequestsAndFailures(t *testing.T) {
	q := sampleRequest()
	denied, broken := q, q
	denied.ID.Code, broken.ID.Code = "000002", "000003"
	c := eventClient(t, func(_ context.Context, q dailyRequest, cursor string) (eventPage, error) {
		if q.ID == denied.ID {
			return eventPage{}, model.ErrUnauthorized
		}
		if q.ID == broken.ID && cursor != "" {
			return eventPage{}, model.ErrTransport
		}
		return fixturePage(q, cursor)
	})
	items, err := guanchao.QueryBatch(context.Background(), c, events, eventSource, []dailyRequest{broken, denied, q}, eventPlan{Key: eventKey})
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrUnauthorized) || !errors.Is(err, model.ErrTransport) || len(items) != 3 {
		t.Fatal("missing per-item failures")
	}
	for i, item := range items {
		if err := item.Result.Validate(); err != nil {
			t.Fatalf("invalid item %d: %v", i, err)
		}
	}
	if items[0].Request != broken || items[0].Result.Completeness != model.Partial || len(items[0].Result.Records) != 2 ||
		!errors.Is(items[0].Err, model.ErrTransport) || *items[0].Result.Failures[0].Coverage.Dates != q.Dates ||
		items[1].Request != denied || items[1].Result.Completeness != model.Failed || !errors.Is(items[1].Result.Err(), model.ErrUnauthorized) ||
		items[2].Request != q || items[2].Err != nil || !items[2].Checkpoint.Progress().Done || len(items[2].Result.Records) != 4 {
		t.Fatal("batch merged requests or omitted an affected range")
	}
}

func TestNumberedDateWindowsResume(t *testing.T) {
	q := sampleRequest()
	plan := eventPlan{Key: eventKey, Days: 2, Window: func(q dailyRequest, d model.DateRange) dailyRequest { q.Dates = d; return q }}
	var observed []model.DateRange
	c := eventClient(t, func(_ context.Context, q dailyRequest, cursor string) (eventPage, error) {
		n, err := guanchao.PageNumber(cursor)
		if err != nil {
			return eventPage{}, err
		}
		observed = append(observed, q.Dates)
		if len(observed) == 3 {
			return eventPage{}, model.ErrTimeout
		}
		p := eventResult(q, event{q.Dates.Start, fmt.Sprint(n), 1, "x"})
		p.Info.Number = n
		p.Info.More = n == 1
		return p, nil
	})
	consume := func(model.Result[event], guanchao.Checkpoint) error { return nil }
	first, err := guanchao.Stream(context.Background(), c, events, eventSource, q, plan, guanchao.Checkpoint{}, consume)
	a := model.DateRange{Start: q.Dates.Start, End: "2024-04-02"}
	b := model.DateRange{Start: q.Dates.End, End: q.Dates.End}
	p := first.Checkpoint.Progress()
	if !errors.Is(err, model.ErrTimeout) || !errors.Is(err, model.ErrPartial) || p.Pages != 2 || p.Confirmed == nil || p.Remaining == nil ||
		*p.Confirmed.Dates != a || *p.Remaining.Dates != b {
		t.Fatal("wrong confirmed windows")
	}
	p.Remaining.Dates.Start = "2024-04-01"
	data, err := first.Checkpoint.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	var restored guanchao.Checkpoint
	if err := restored.UnmarshalBinary(data); err != nil {
		t.Fatal(err)
	}
	last, err := guanchao.Stream(context.Background(), c, events, eventSource, q, plan, restored, consume)
	p = last.Checkpoint.Progress()
	if err != nil || !p.Done || p.Records != 4 || p.Pages != 4 || !slices.Equal(observed, []model.DateRange{a, a, b, b, b}) {
		t.Fatalf("resume windows: %v, %v, %v", err, p, observed)
	}
}

func TestStockDailyEndpointWindowConsumption(t *testing.T) {
	q := stock.DailyRequest{ID: sampleRequest().ID, Dates: sampleRequest().Dates}
	value := func(n int64, unit model.Unit, currency model.Currency) model.Value {
		d := model.DecimalFromInt(n)
		return model.Value{Number: &d, Unit: unit, Currency: currency}
	}
	price := value(10, model.UnitCurrency, model.CurrencyCNY)
	row := stock.DailyInput{ID: q.ID, Date: q.Dates.End, Basis: stock.Unadjusted, Status: stock.Final,
		Open: price, High: price, Low: price, Close: price, Volume: value(10, model.UnitShare, ""), Amount: value(100, model.UnitCurrency, model.CurrencyCNY)}
	source, err := stock.NewDailySource("fixture", stock.DailySeries{ID: q.ID, Dates: q.Dates, Rows: []stock.DailyInput{row}})
	if err != nil {
		t.Fatal(err)
	}
	client := guanchao.NewClient()
	if err := source.Register(client); err != nil {
		t.Fatal(err)
	}
	selection := guanchao.Selection{Source: "fixture", Method: model.MethodCustom}
	plan := guanchao.Pagination[stock.DailyRequest, stock.DailyInput]{
		Key:  func(row stock.DailyInput) string { return string(row.Date) },
		Days: 2, Window: func(q stock.DailyRequest, d model.DateRange) stock.DailyRequest { q.Dates = d; return q },
	}
	items, err := guanchao.QueryBatch(context.Background(), client, stock.DailyEndpoint(), selection, []stock.DailyRequest{q}, plan)
	if err != nil || items[0].Checkpoint.Progress().Pages != 2 || len(items[0].Result.Records) != 1 || items[0].Result.Validate() != nil {
		t.Fatalf("daily windows: %v, %v", items, err)
	}
	rowMeta := items[0].Result.Records[0].Meta
	if rowMeta == nil || rowMeta.Coverage.Dates.Start != q.Dates.End || *items[0].Result.Meta.Coverage.Dates != q.Dates {
		t.Fatal("batch or record coverage lost")
	}
}

func TestBatchPendingRecordsAreSeparateFromConfirmed(t *testing.T) {
	q := sampleRequest()
	plan := eventPlan{Key: eventKey}
	fail := true
	c := eventClient(t, func(_ context.Context, q dailyRequest, cursor string) (eventPage, error) {
		p, err := fixturePage(q, cursor)
		if cursor == "tail" && fail {
			fail = false
			p.Info.Truncated = true
		}
		return p, err
	})
	items, err := guanchao.QueryBatch(context.Background(), c, events, eventSource, []dailyRequest{q}, plan)
	item := items[0]
	if !errors.Is(err, guanchao.ErrTruncated) || !errors.Is(item.Result.Err(), model.ErrPartial) ||
		len(item.Result.Records) != 2 || item.Pending == nil || len(item.Pending.Records) != 1 || item.Checkpoint.Progress().Pages != 2 {
		t.Fatalf("uncommitted records mixed with confirmed pages: %v %v", item, err)
	}
	records := slices.Clone(item.Result.Records)
	final, err := guanchao.Stream(context.Background(), c, events, eventSource, q, plan, item.Checkpoint, func(page model.Result[event], _ guanchao.Checkpoint) error {
		records = append(records, page.Records...)
		return nil
	})
	if err != nil || !final.Checkpoint.Progress().Done || len(records) != 4 {
		t.Fatal("resuming a truncated page lost or repeated data")
	}
}

func TestWindowCursorBindsActualSubrequest(t *testing.T) {
	q := sampleRequest()
	calls := 0
	c := eventClient(t, func(_ context.Context, q dailyRequest, cursor string) (eventPage, error) {
		calls++
		if calls == 2 {
			return eventPage{}, model.ErrTransport
		}
		return fixturePage(q, cursor)
	})
	plan := eventPlan{Key: eventKey, Days: 2, Window: func(q dailyRequest, d model.DateRange) dailyRequest { q.Dates = d; return q }}
	consume := func(model.Result[event], guanchao.Checkpoint) error { return nil }
	state, err := guanchao.Stream(context.Background(), c, events, eventSource, q, plan, guanchao.Checkpoint{}, consume)
	if !errors.Is(err, model.ErrTransport) {
		t.Fatal("missing test interruption")
	}
	plan.Window = func(q dailyRequest, d model.DateRange) dailyRequest { q.ID.Code = "000002"; q.Dates = d; return q }
	if _, err := guanchao.Stream(context.Background(), c, events, eventSource, q, plan, state.Checkpoint, consume); !errors.Is(err, guanchao.ErrCursor) || calls != 2 {
		t.Fatal("reused cursor after the actual window query changed")
	}
}

func TestQueryHandlesNumberingAndDeclaredShortfall(t *testing.T) {
	c := eventClient(t, func(_ context.Context, q dailyRequest, cursor string) (eventPage, error) {
		n, err := guanchao.PageNumber(cursor)
		if err != nil {
			return eventPage{}, err
		}
		p := eventResult(q, event{q.Dates.Start, fmt.Sprint(n), 1, "a"})
		total := 3
		p.Info.Number = n
		p.Info.More = n == 1
		p.Info.Total = &total
		return p, nil
	})
	result, err := guanchao.Query(context.Background(), c, events, eventSource, sampleRequest())
	if !errors.Is(err, guanchao.ErrTruncated) || !errors.Is(err, model.ErrPartial) || len(result.Records) != 2 {
		t.Fatal("raw query accepted a missing final page")
	}
}

func TestPageLimitAndResume(t *testing.T) {
	ctx, q := context.Background(), sampleRequest()
	calls := 0
	c := eventClient(t, func(_ context.Context, q dailyRequest, cursor string) (eventPage, error) {
		calls++
		return fixturePage(q, cursor)
	}, guanchao.WithPageLimit(2))
	raw, err := guanchao.Query(ctx, c, events, eventSource, q)
	if calls != 2 || !errors.Is(err, guanchao.ErrPageLimit) || !errors.Is(err, model.ErrPartial) ||
		raw.Validate() != nil || len(raw.Records) != 3 || len(raw.Failures) != 1 || *raw.Failures[0].Coverage.Dates != q.Dates {
		t.Fatal("未按取页预算保留原始页或待查范围", calls, err)
	}
	plan := eventPlan{Key: eventKey}
	items, err := guanchao.QueryBatch(ctx, c, events, eventSource, []dailyRequest{q, q}, plan)
	if calls != 6 || !errors.Is(err, guanchao.ErrPageLimit) || len(items) != 2 {
		t.Fatal(calls, err)
	}
	for _, item := range items {
		p := item.Checkpoint.Progress()
		if !errors.Is(item.Err, model.ErrNotCovered) || !errors.Is(item.Err, model.ErrPartial) || item.Result.Validate() != nil ||
			p.Pages != 2 || p.Done || p.Records != 2 || p.Remaining == nil || *p.Remaining.Dates != q.Dates {
			t.Fatal("批量预算或确认边界有误", p, item.Err)
		}
	}
	count := len(items[0].Result.Records)
	state, err := guanchao.Stream(ctx, c, events, eventSource, q, plan, items[0].Checkpoint, func(page model.Result[event], _ guanchao.Checkpoint) error {
		count += len(page.Records)
		return nil
	})
	p := state.Checkpoint.Progress()
	if err != nil || !p.Done || p.Pages != 4 || p.Records != 4 || calls != 8 || count != 4 {
		t.Fatal(p, calls, count, err)
	}
	t.Logf("原始查询 2 页，批次两项各 2 页，首项续取后确认 %d 页 %d 条，合计 %d 次取页", p.Pages, p.Records, calls)
}

func TestPageLimitBoundsEmptyPages(t *testing.T) {
	q := sampleRequest()
	calls := 0
	c := eventClient(t, func(_ context.Context, q dailyRequest, _ string) (eventPage, error) {
		calls++
		if calls > 32 {
			t.Fatal("空页持续换游标仍在获取")
		}
		page := eventResult(q)
		page.Next = fmt.Sprint(calls)
		return page, nil
	}, guanchao.WithPageLimit(32))
	state, err := guanchao.Stream(context.Background(), c, events, eventSource, q, eventPlan{Key: eventKey}, guanchao.Checkpoint{},
		func(model.Result[event], guanchao.Checkpoint) error { return nil })
	p := state.Checkpoint.Progress()
	if !errors.Is(err, guanchao.ErrPageLimit) || calls != 32 || p.Done || p.Pages != 32 || p.Records != 0 || p.Remaining == nil {
		t.Fatal(p, calls, err)
	}
	data, err := state.Checkpoint.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("空页轮换游标，确认 %d 页 %d 条，续点 %d 字节，剩余 %s 至 %s", p.Pages, p.Records, len(data), p.Remaining.Dates.Start, p.Remaining.Dates.End)
}

func TestPageLimitSpansWindows(t *testing.T) {
	ctx, q := context.Background(), sampleRequest()
	calls := 0
	c := eventClient(t, func(_ context.Context, q dailyRequest, _ string) (eventPage, error) {
		calls++
		return eventResult(q, event{Day: q.Dates.Start, ID: "asset"}), nil
	}, guanchao.WithPageLimit(2))
	plan := eventPlan{Key: eventKey, Days: 1, Window: func(q dailyRequest, d model.DateRange) dailyRequest { q.Dates = d; return q }}
	consume := func(model.Result[event], guanchao.Checkpoint) error { return nil }
	s, err := guanchao.Stream(ctx, c, events, eventSource, q, plan, guanchao.Checkpoint{}, consume)
	p := s.Checkpoint.Progress()
	if !errors.Is(err, guanchao.ErrPageLimit) || calls != 2 || p.Confirmed == nil || p.Confirmed.Dates.End != "2024-04-02" ||
		p.Remaining == nil || p.Remaining.Dates.Start != q.Dates.End {
		t.Fatal(p, calls, err)
	}
	s, err = guanchao.Stream(ctx, c, events, eventSource, q, plan, s.Checkpoint, consume)
	if err != nil || !s.Checkpoint.Progress().Done || calls != 3 {
		t.Fatal(s.Checkpoint, calls, err)
	}
}

func TestOnlineBatchStopsAtSourceRestriction(t *testing.T) {
	q := sampleRequest()
	for _, tc := range []struct {
		kind      model.ErrorKind
		failAt    int
		wantCalls int
	}{
		{model.ErrUnauthorized, 1, 1},
		{model.ErrRateLimited, 2, 2},
		{model.ErrQuota, 2, 2},
		{model.ErrNotCovered, 2, 3},
	} {
		t.Run(tc.kind.Error(), func(t *testing.T) {
			s := guanchao.Selection{Source: "feed", Method: model.MethodOnline}
			c := guanchao.NewClient()
			calls := 0
			registerRead(t, c, s, func(context.Context) error {
				calls++
				if calls == tc.failAt {
					return errors.Join(model.ErrProtocol, tc.kind)
				}
				return nil
			})
			plan := guanchao.Pagination[dailyRequest, dailySample]{Key: func(v dailySample) string { return v.ID.Code }}
			items, err := guanchao.QueryBatch(t.Context(), c, sampleDaily, s, []dailyRequest{q, q, q}, plan)
			if len(items) != 3 || calls != tc.wantCalls || !errors.Is(err, tc.kind) || errors.Is(err, model.ErrPartial) != (tc.failAt > 1) {
				t.Fatalf("发送 %d 次，返回 %d 项，汇总 %v", calls, len(items), err)
			}
			if tc.failAt > 1 && (items[0].Err != nil || !items[0].Checkpoint.Progress().Done || len(items[0].Result.Records) != 1) {
				t.Fatal("首项成功记录或续点丢失")
			}
			if tc.wantCalls == 3 && items[2].Err != nil {
				t.Fatal("未覆盖一项不应阻断后续查询")
			}
			for _, item := range items[tc.wantCalls:] {
				if item.Request != q || !errors.Is(item.Err, guanchao.ErrBatchStopped) || !errors.Is(item.Err, tc.kind) ||
					item.Checkpoint.Progress().Source != "" || item.Pending != nil || item.Result.Completeness != "" {
					t.Fatal("未发送项须保留请求及停止原因，不能生成来源结果或续点", item)
				}
			}
		})
	}
}

func TestOnlineBatchCancellationAndDenial(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s := guanchao.Selection{Source: "feed", Method: model.MethodOnline}
	c := guanchao.NewClient()
	calls := 0
	registerRead(t, c, s, func(context.Context) error {
		calls++
		cancel()
		return model.ErrUnauthorized
	})
	plan := guanchao.Pagination[dailyRequest, dailySample]{Key: func(v dailySample) string { return v.ID.Code }}
	items, err := guanchao.QueryBatch(ctx, c, sampleDaily, s, []dailyRequest{sampleRequest(), sampleRequest()}, plan)
	if calls != 1 || len(items) != 2 || !errors.Is(items[1].Err, guanchao.ErrBatchStopped) {
		t.Fatal("已取消且拒权，未停止在线批次", calls, err)
	}
	for _, got := range []error{err, items[1].Err} {
		if !errors.Is(got, model.ErrUnauthorized) || !errors.Is(got, context.Canceled) || !errors.Is(got, model.ErrCanceled) || errors.Is(got, model.ErrPartial) {
			t.Fatal("没有成功项，汇总和未派发项均应保留拒权和取消", got)
		}
	}
}

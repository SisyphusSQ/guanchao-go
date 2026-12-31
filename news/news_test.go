package news_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/news"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

func instant(s string) *model.Instant {
	at, err := model.ParseInstant("2025-07-" + s + "+08:00")
	if err != nil {
		panic(err)
	}
	return &at
}

func article(code, at string) news.Entry {
	return news.Entry{Origin: content.Origin{
		ID: content.ID{Namespace: "desk", Value: code, Version: "1"}, URL: "https://example.invalid/desk/" + code,
		Publisher: "示例发布者", Published: model.Publication{At: instant(at)},
	}, Title: "同标题", Action: news.Release}
}

func archive(rows ...news.Entry) news.Archive {
	return news.Archive{
		Feed:    news.Feed{Kind: news.Flash, Source: "desk", Channel: "行情", Language: "zh"},
		Times:   model.TimeRange{Start: instant("01T00:00:00").Time(), End: instant("03T00:00:00").Time()},
		Through: instant("04T00:00:00").Time(), Status: news.Complete, Rows: rows,
	}
}

func request(a news.Archive) news.Query {
	return news.Query{Feed: a.Feed, Times: a.Times, AsOf: a.Through, PageSize: 1}
}

func read(t *testing.T, d *security.Directory, archives ...news.Archive) *news.Index {
	t.Helper()
	raw, err := json.Marshal(archives)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := news.Read("own", bytes.NewReader(raw), d)
	if err != nil {
		t.Fatal(err)
	}
	return idx
}

var selection = guanchao.Selection{Source: "own", Method: model.MethodFile}

func client(t *testing.T, idx *news.Index) *guanchao.Client {
	t.Helper()
	c := guanchao.NewClient()
	for _, register := range []func(*guanchao.Client) error{idx.RegisterStock, idx.RegisterFlash, idx.RegisterProgram} {
		if err := register(c); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

func TestChangesAgainstSnapshot(t *testing.T) {
	ctx := context.Background()
	one, two := article("A", "01T23:59:59"), article("B", "01T23:59:59")
	initial := archive(two, one, two)
	idx := read(t, nil, initial)
	q := request(initial)
	midnight := instant("02T00:00:00").Time()
	q.AsOf, q.Times.End = midnight, midnight
	received := map[string]news.Item{}
	var cp news.Checkpoint
	consume := func(idx *news.Index) int {
		t.Helper()
		var n int
		for {
			page, err := idx.Changes(ctx, q, cp)
			if err != nil || page.Result.Completeness != model.Complete || len(page.Result.Records) > q.PageSize {
				t.Fatal(page, err)
			}
			for _, row := range page.Result.Records {
				k := row.Value.Key()
				if _, ok := received[k]; ok {
					t.Fatal("重复交付", k)
				}
				received[k] = row.Value
				n++
			}
			raw, err := page.Checkpoint.MarshalBinary()
			if err != nil || bytes.Contains(raw, []byte("example.invalid")) || bytes.Contains(raw, []byte(one.Title)) {
				t.Fatal("续点泄露原文入口或标题", err)
			}
			cp, err = news.ParseCheckpoint(raw)
			if err != nil {
				t.Fatal(err)
			}
			if !page.More {
				return n
			}
		}
	}
	if n := consume(idx); n != 2 {
		t.Fatal(n)
	}
	late := article("C", "01T09:00:00")
	late.BackfilledAt = instant("02T01:10:00")
	next := article("D", "02T00:00:00")
	correct := article("A", "02T01:00:00")
	correct.Action, correct.Previous, correct.Origin.ID.Version, correct.FirstPublished = news.Correction, one.Origin.ID, "2", one.Origin.Published
	withdraw := article("A", "02T02:00:00")
	withdraw.Action, withdraw.Previous, withdraw.Origin.ID.Version, withdraw.FirstPublished = news.Withdrawal, correct.Origin.ID, "3", one.Origin.Published
	final := archive(next, withdraw, correct, one, two, late, one, late)
	all := read(t, nil, final)
	r, err := all.Lookup(ctx, q)
	if err != nil || len(r.Records) != 2 {
		t.Fatal("提前看到了补发或次日条目", r, err)
	}
	q = request(final)
	if n := consume(all); n != 4 {
		t.Fatal(n)
	}
	if n := consume(all); n != 0 {
		t.Fatal("没有新增却重复交付", n)
	}
	out, err := guanchao.Query(ctx, client(t, all), news.FlashEndpoint(), selection, q)
	if err != nil || len(out.Records) != 6 || len(out.Records) != len(received) {
		t.Fatal(out, err)
	}
	for _, row := range out.Records {
		if !reflect.DeepEqual(row.Value, received[row.Value.Key()]) {
			t.Fatal("与整批快照不一致", row.Value.Key())
		}
	}
	if out.Records[0].Value.Action != news.Withdrawal || out.Records[0].Value.Previous != correct.Origin.ID ||
		out.Records[1].Value.Action != news.Correction || out.Records[5].Value.Origin.ID != late.Origin.ID {
		t.Fatal(out)
	}
}

func TestRejectedChanges(t *testing.T) {
	ctx := context.Background()
	a, b := article("A", "01T08:00:00"), article("B", "02T08:00:00")
	s := archive(a, b)
	q := request(s)
	idx := read(t, nil, s)
	first, err := idx.Changes(ctx, q, news.Checkpoint{})
	if err != nil || !first.More {
		t.Fatal(err)
	}
	if _, err = read(t, nil, archive(a)).Changes(ctx, q, first.Checkpoint); !errors.Is(err, guanchao.ErrSnapshotChanged) {
		t.Fatal(err)
	}
	last, err := idx.Changes(ctx, q, first.Checkpoint)
	if err != nil || last.More {
		t.Fatal(err)
	}
	cp := last.Checkpoint
	changed := q
	changed.Feed.Language = "en"
	if _, err = idx.Changes(ctx, changed, cp); !errors.Is(err, guanchao.ErrCursor) {
		t.Fatal(err)
	}
	rewrite := a
	rewrite.Title = "静默修改"
	for _, tc := range []struct {
		a     news.Archive
		cause error
	}{
		{archive(rewrite, b), guanchao.ErrKeyConflict}, {archive(b), guanchao.ErrSnapshotChanged},
	} {
		got, err := read(t, nil, tc.a).Changes(ctx, q, cp)
		if !errors.Is(err, tc.cause) || !reflect.DeepEqual(cp, got.Checkpoint) {
			t.Fatal(got, err)
		}
	}
	s.Status = news.Interrupted
	got, err := read(t, nil, s).Changes(ctx, q, cp)
	if !errors.Is(err, model.ErrTransport) || !reflect.DeepEqual(cp, got.Checkpoint) || len(got.Result.Records) != 0 {
		t.Fatal(got, err)
	}
	raw, _ := cp.MarshalBinary()
	raw[len(raw)-1] ^= 1
	if _, err = news.ParseCheckpoint(raw); !errors.Is(err, guanchao.ErrCursor) {
		t.Fatal(err)
	}
}

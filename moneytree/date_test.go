package moneytree_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/moneytree"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func TestOneSnapshotAcrossInstruments(t *testing.T) {
	// 同日并发查询。其它市场可在文件中出现，但不能进入本次结果。
	rec := providertest.NewRecorder(time.Time{}, issue(first), csv(row+other+strings.Replace(row, "000008.SZ", "920001.BJ", 1)))
	c := client(t, moneytree.Config{Transport: rec, ByDate: true})
	ctx := context.Background()
	var wg sync.WaitGroup
	for i := range 24 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			q := request
			q.Dates.End = q.Dates.Start
			want := "13.0200"
			if i%2 == 1 {
				q.ID = sh
				want = "22"
			}
			out, err := stock.QueryDaily(ctx, c, selection, q)
			if err != nil || len(out.Result.Records) != 1 {
				t.Error("snapshot", err)
				return
			}
			r := out.Result.Records[0]
			if r.Value.ID != q.ID || r.Value.Version != moneytree.DateVersion || r.Value.Close.Source.Number.String() != want ||
				r.Meta == nil || r.Meta.Collected == nil || *r.Meta.Coverage.Dates != q.Dates {
				t.Error("date identity or provenance")
				return
			}
			// 返回值可以由调用方修改，不得污染其他查询。
			*r.Meta.Collected = model.Instant{}
			*r.Value.Close.Source.Number = model.Decimal{}
		}()
	}
	wg.Wait()
	if len(rec.Calls()) != 2 {
		t.Fatal("did not reuse snapshot")
	}
}

func TestDatePages(t *testing.T) {
	ctx := context.Background()
	q := request
	q.Expected = []model.Date{q.Dates.End, q.Dates.Start}
	rec := providertest.NewRecorder(time.Time{}, issue(first), csv(row), issue(last), csv(next))
	c := client(t, moneytree.Config{Transport: rec, ByDate: true})
	page, err := guanchao.QueryPage(ctx, c, stock.DailyEndpoint(), selection, q, "")
	if err != nil || page.Next == "" || len(page.Result.Records) != 1 || page.Result.Records[0].Value.Date != q.Dates.Start || len(rec.Calls()) != 2 {
		t.Fatal("first file", err)
	}
	end, err := guanchao.QueryPage(ctx, c, stock.DailyEndpoint(), selection, q, page.Next)
	if err != nil || end.Next != "" || len(end.Result.Records) != 1 || end.Result.Records[0].Value.Date != q.Dates.End || len(rec.Calls()) != 4 || q.Expected[0] != q.Dates.End {
		t.Fatal("second file", err)
	}

	for _, tc := range []struct {
		name       string
		firstCSV   string
		replies    []providertest.Reply
		want       error
		rows, gaps int
		maxPages   uint
	}{
		{"descending", row, []providertest.Reply{issue(last), csv(next)}, nil, 2, 0, 0},
		{"missing-first-symbol", other, []providertest.Reply{issue(last), csv(next)}, stock.ErrMissingDay, 1, 1, 0},
		{"first-bad-field", strings.Replace(row, "3.01940", "", 1), nil, moneytree.ErrMissingAmount, 0, 1, 0},
		{"second-bad-field", row, []providertest.Reply{issue(last), csv(strings.Replace(next, ",14,", ",bad,", 1))}, model.ErrInvalidDecimal, 1, 0, 0},
		{"bad-day", next, nil, guanchao.ErrTruncated, 0, 0, 0},
		{"conflict", row + strings.Replace(row, "13.0200", "13.0100", 1), []providertest.Reply{issue(last), csv(next)}, stock.ErrConflict, 1, 0, 0},
		{"second-failed", row, []providertest.Reply{issue(last), {Status: 429}}, model.ErrRateLimited, 1, 1, 0},
		{"one-page-budget", row, nil, guanchao.ErrPageLimit, 1, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := providertest.NewRecorder(time.Time{}, append([]providertest.Reply{issue(first), csv(tc.firstCSV)}, tc.replies...)...)
			c := client(t, moneytree.Config{Transport: rec, ByDate: true}, guanchao.WithPageLimit(tc.maxPages))
			q.Order = stock.Descending
			got, err := stock.QueryDaily(ctx, c, selection, q)
			if !errors.Is(err, tc.want) || len(got.Result.Records) != tc.rows || len(got.Gaps) != tc.gaps || len(rec.Calls()) != 2+len(tc.replies) {
				t.Fatal("date pages", err)
			}
			if tc.rows == 2 && got.Result.Records[0].Value.Date != q.Dates.End {
				t.Fatal("wrong order")
			}
			if tc.name == "first-bad-field" && (got.Gaps[0] != q.Dates.End || got.Result.Completeness != model.Failed ||
				!errors.Is(err, guanchao.ErrTruncated) || !errors.Is(err, stock.ErrMissingDay)) {
				t.Fatal("only the unread page should be missing")
			}
			if tc.name == "second-failed" {
				var loc *moneytree.Location
				if !errors.Is(err, model.ErrPartial) || !errors.As(err, &loc) || loc.Page != 2 || loc.Field != "download" ||
					got.Result.Failures[0].Coverage.Dates.Start != q.Dates.End {
					t.Fatal("incomplete diagnosis")
				}
			}
		})
	}
}

func TestAccessBeforeIO(t *testing.T) {
	r := providertest.NewRecorder(time.Time{})
	conf := moneytree.Config{Transport: r}
	if _, err := moneytree.NewClient(conf); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal("missing CNY confirmation")
	}
	bShare := sh
	bShare.Code = "900005"
	conf.ConfirmedCNY = []model.InstrumentID{bShare}
	if _, err := moneytree.NewClient(conf); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal("non A share")
	}
	conf.ConfirmedCNY = []model.InstrumentID{sz}
	c, err := moneytree.NewClient(conf)
	if err != nil {
		t.Fatal(err)
	}
	conf.ConfirmedCNY[0] = sh
	ctx := context.Background()
	q := request
	denied := selection
	denied.Use = ""
	if _, err := stock.QueryDaily(ctx, c, denied, q); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal("missing use", err)
	}
	q.ID = sh
	if _, err := stock.QueryDaily(ctx, c, selection, q); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal("unconfirmed", err)
	}
	if _, err := guanchao.QueryPage(ctx, c, stock.DailyEndpoint(), selection, request, "2"); !errors.Is(err, guanchao.ErrCursor) {
		t.Fatal("origin cannot be paged", err)
	}
	c = client(t, moneytree.Config{Transport: r, ByDate: true})
	if _, err := stock.QueryDaily(ctx, c, selection, request); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal("missing days", err)
	}
	q = request
	q.Expected = []model.Date{q.Dates.Start, q.Dates.End}
	if _, err := guanchao.QueryPage(ctx, c, stock.DailyEndpoint(), selection, q, "3"); !errors.Is(err, guanchao.ErrCursor) {
		t.Fatal("bad date page", err)
	}
	q.Dates.End = "9999-12-31"
	if _, err := stock.QueryDaily(ctx, c, selection, q); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal("future", err)
	}
	if len(r.Calls()) != 0 {
		t.Fatal("unexpected request")
	}
}

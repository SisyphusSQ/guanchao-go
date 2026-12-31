package ashareminute

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/parquet-go/parquet-go"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

type syntheticRow struct {
	Symbol    string  `parquet:"symbol"`
	Exchange  string  `parquet:"exchange"`
	Timestamp int64   `parquet:"timestamp,timestamp(microsecond:local)"`
	Open      float64 `parquet:"open"`
	High      float64 `parquet:"high"`
	Low       float64 `parquet:"low"`
	Close     float64 `parquet:"close"`
	Volume    int64   `parquet:"volume"`
	Turnover  float64 `parquet:"turnover"`
}

func synthetic() []syntheticRow {
	var rows []syntheticRow
	start := time.Date(2024, 1, 2, 9, 30, 0, 0, time.UTC)
	for i := 0; i <= 240; i++ {
		t := start.Add(time.Duration(i) * time.Minute)
		v := int64(1)
		switch {
		case i == 0:
			v = 1000
		case i > 120:
			t = t.Add(90 * time.Minute)
			v = 3
		}
		price := float64(float32(8.01))
		rows = append(rows, syntheticRow{"000001", "SZ", t.UnixMicro(), price, price, price, price, v, float64(v) * 8.01})
	}
	return rows
}

func input(t *testing.T, rows []syntheticRow) (Request, []byte) {
	t.Helper()
	var buf bytes.Buffer
	if err := parquet.Write(&buf, rows); err != nil {
		t.Fatal(err)
	}
	dates := model.DateRange{Start: "2024-01-02", End: "2024-01-02"}
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000001"}
	published, err := model.ParseInstant("2024-01-01T10:00:00+08:00")
	if err != nil {
		t.Fatal(err)
	}
	at := func(h, m int) time.Time { return time.Date(2024, 1, 2, h, m, 0, 0, utc8) }
	cal, err := calendar.New(calendar.Info{Market: id.Market, Venue: id.Venue, Zone: "Asia/Shanghai", Source: "synthetic", Method: model.MethodCustom, Origin: model.OriginRaw, Dates: dates},
		[]calendar.Day{{Date: dates.Start, Published: model.Publication{At: &published}, Status: calendar.Open,
			Sessions: []calendar.Session{
				{Kind: "bars", Period: model.TimeRange{Start: at(9, 30), End: at(11, 30)}},
				{Kind: "bars", Period: model.TimeRange{Start: at(13, 0), End: at(15, 0)}},
			}}})
	if err != nil {
		t.Fatal(err)
	}
	return Request{ID: id, Dates: dates, Calendar: cal, Use: admission.PersonalResearch, SHA256: fmt.Sprintf("%x", sha256.Sum256(buf.Bytes()))}, buf.Bytes()
}

type mock func(*http.Request) (*http.Response, error)

func (f mock) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func response(status int, body []byte) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(body)), ContentLength: int64(len(body)), Header: http.Header{}}
}

func TestSnapshotAndSessions(t *testing.T) {
	r, data := input(t, synthetic())
	digest := r.SHA256
	r.SHA256 = ""
	c := NewClient(admission.Builtin())
	calls := 0
	const cdn = "https://us.aws.cdn.hf.co/object?ticket=private"
	c.transport = mock(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != "GET" || len(req.Header) > 0 {
			t.Fatal("unexpected method or header")
		}
		switch req.URL.String() {
		case prefix + "SZ/000001.parquet":
			res := response(302, nil)
			res.Header.Set("X-Repo-Commit", Revision)
			res.Header.Set("X-Linked-Etag", strconv.Quote(digest))
			res.Header.Set("Location", cdn)
			res.Header.Set("Set-Cookie", "unused=dummy")
			return res, nil
		case cdn:
			return response(200, data), nil
		default:
			t.Fatal("unrecognized destination")
			return nil, nil
		}
	})
	ctx := context.Background()
	s, err := c.Open(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.At0930) != 1 || s.At0930[0].Input.Volume.Number.String() != "1000" || len(s.Missing0930) != 0 {
		t.Fatal("separate observation")
	}
	raw, err := s.QueryBars(ctx, r.Dates)
	if err != nil || len(raw.Result.Records) != 240 || raw.Result.Meta.Origin != model.OriginRaw || raw.Result.Meta.Method != model.MethodOnline || raw.Result.Meta.Source != Source {
		t.Fatal("raw", err)
	}
	morning := raw.Result.Records[119].Value
	afternoon := raw.Result.Records[120].Value
	if morning.At.String() != "2024-01-02T11:30:00+08:00" || afternoon.At.String() != "2024-01-02T13:01:00+08:00" || morning.Label != stock.EndLabel {
		t.Fatal("timestamp")
	}
	if morning.Open.Source.Number.String() != strconv.FormatFloat(float64(float32(8.01)), 'f', -1, 64) {
		t.Fatal("changed source price")
	}
	ag, err := s.Aggregate(ctx, r.Dates, stock.Minute60)
	if err != nil || len(ag.Result.Records) != 4 || ag.Result.Meta.Origin != model.OriginDerived || ag.Input.Source != Source {
		t.Fatal("aggregate", err)
	}
	for i, vol := range []string{"60", "60", "180", "180"} {
		b := ag.Result.Records[i].Value
		if b.Volume.Normalized.Number.String() != vol || b.Incomplete || b.Count != 60 || b.Status != stock.Provisional {
			t.Fatal("incorrect session volume or status", i)
		}
	}
	if _, err = s.Aggregate(ctx, r.Dates, stock.Week); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatal("unexpected refetch")
	}
}

func TestMissingMinutes(t *testing.T) {
	rows := synthetic()
	// 不提供独立的 09:30，并缺少 11:30。13:01 仍应归在下午第一段。
	rows = append(rows[1:120], rows[121:]...)
	r, data := input(t, rows)
	c := NewClient(admission.Builtin())
	c.transport = mock(func(*http.Request) (*http.Response, error) { return response(200, data), nil })
	ctx := context.Background()
	s, err := c.Open(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.At0930) != 0 || len(s.Missing0930) != 1 || s.Missing0930[0] != r.Dates.Start {
		t.Fatal("unknown observation lost")
	}
	ag, err := s.Aggregate(ctx, r.Dates, stock.Minute5)
	if !errors.Is(err, stock.ErrBarGap) || ag.Result.Completeness != model.Partial || len(ag.Gaps) != 1 || len(ag.Result.Records) != 48 {
		t.Fatal("gap", err)
	}
	a, b := ag.Result.Records[23].Value, ag.Result.Records[24].Value
	if !a.Incomplete || a.Count != 4 || a.Volume.Normalized.Number.String() != "4" || b.Incomplete || b.Volume.Normalized.Number.String() != "15" {
		t.Fatal("gap crossed lunch")
	}
}

func TestReuseForSubrange(t *testing.T) {
	r, data := input(t, synthetic())
	// 扩大自编日历，在第二日提供整日停牌依据。查询首日时不带入第二日标记。
	ctx := context.Background()
	days, err := r.Calendar.TradingDays(ctx, r.Dates, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	first := days.Records[0].Value
	second := first
	second.Date = "2024-01-03"
	second.Sessions = append([]calendar.Session(nil), first.Sessions...)
	for i := range second.Sessions {
		p := &second.Sessions[i].Period
		p.Start, p.End = p.Start.AddDate(0, 0, 1), p.End.AddDate(0, 0, 1)
	}
	window := r.Dates
	r.Dates.End = second.Date
	r.Halted = map[model.Date]string{second.Date: "synthetic-halt"}
	info := r.Calendar.Info()
	info.Dates = r.Dates
	r.Calendar, err = calendar.New(info, []calendar.Day{first, second})
	if err != nil {
		t.Fatal(err)
	}
	c := NewClient(admission.Builtin())
	c.transport = mock(func(*http.Request) (*http.Response, error) { return response(200, data), nil })
	s, err := c.Open(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	delete(r.Halted, second.Date)
	for _, dates := range []model.DateRange{window, r.Dates} {
		result, err := s.QueryBars(ctx, dates)
		if err != nil || len(result.Result.Records) != 240 || *result.Input.Coverage.Dates != dates {
			t.Fatal("wrong coverage", err)
		}
	}
	window.Start = "2024-01-01"
	if _, err := s.QueryBars(ctx, window); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal(err)
	}
}

func TestAdmissionBeforeDownload(t *testing.T) {
	r, _ := input(t, synthetic())
	c := NewClient(admission.Builtin())
	c.transport = mock(func(*http.Request) (*http.Response, error) { t.Fatal("unexpected network access"); return nil, nil })
	ctx := context.Background()
	invalid := r
	invalid.Use = ""
	if _, err := c.Open(ctx, invalid); !errors.Is(err, admission.ErrConditions) {
		t.Fatal(err)
	}
	invalid = r
	invalid.SHA256 = "ab"
	if _, err := c.Open(ctx, invalid); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
	invalid = r
	invalid.ID.Code = "../600519"
	if _, err := c.Open(ctx, invalid); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
	c.catalog = admission.Catalog{}
	if _, err := c.Open(ctx, r); !errors.Is(err, admission.ErrUnregistered) {
		t.Fatal(err)
	}
}

func TestDirectObjectDigest(t *testing.T) {
	body := []byte("single object")
	sum := sha256.Sum256(body)
	match := strconv.Quote(fmt.Sprintf("%x", sum))
	other := strconv.Quote(strings.Repeat("0", 64))
	for _, tc := range []struct {
		name, linked, etag string
		pin                []byte
		wantConflict       bool
	}{
		{"direct ETag", "", match, nil, false},
		{"conflicting pin", "", other, sum[:], true},
		{"conflicting headers", match, other, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := NewClient(admission.Builtin())
			c.transport = mock(func(*http.Request) (*http.Response, error) {
				res := response(http.StatusOK, body)
				res.Header.Set("X-Repo-Commit", Revision)
				res.Header.Set("ETag", tc.etag)
				if tc.linked != "" {
					res.Header.Set("X-Linked-Etag", tc.linked)
				}
				return res, nil
			})
			got, err := c.download(context.Background(), "SZ/000001", tc.pin)
			if tc.wantConflict {
				if !errors.Is(err, ErrChecksum) || got != nil {
					t.Fatal("conflicting object declarations", err)
				}
			} else if err != nil || !bytes.Equal(got, body) {
				t.Fatal("verified direct object", err)
			}
		})
	}
}

func TestUnverifiedObjectStopsBeforeCDN(t *testing.T) {
	r, _ := input(t, synthetic())
	for _, tc := range []struct{ name, revision, digest, pin string }{
		{"no revision", "", r.SHA256, ""},
		{"wrong revision", "main", r.SHA256, r.SHA256},
		{"no object digest", Revision, "", ""},
		{"weak digest", Revision, "W/" + strconv.Quote(r.SHA256), ""},
		{"pin mismatch", Revision, r.SHA256, strings.Repeat("0", 64)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := NewClient(admission.Builtin())
			c.transport = mock(func(req *http.Request) (*http.Response, error) {
				if req.URL.Host != "huggingface.co" {
					t.Fatal("unexpected CDN request")
				}
				res := response(302, nil)
				res.Header.Set("Location", "https://us.aws.cdn.hf.co/object")
				res.Header.Set("ETag", r.SHA256)
				if tc.revision != "" {
					res.Header.Set("X-Repo-Commit", tc.revision)
				}
				if tc.digest != "" {
					res.Header.Set("X-Linked-Etag", tc.digest)
				}
				return res, nil
			})
			q := r
			q.SHA256 = tc.pin
			if s, err := c.Open(context.Background(), q); s != nil || !errors.Is(err, ErrChecksum) {
				t.Fatal("unverified object", err)
			}
		})
	}
}

func TestRestrictedDownload(t *testing.T) {
	for _, tc := range []struct {
		name     string
		status   int
		location string
		want     error
	}{
		{"refused", 403, "", model.ErrUnauthorized},
		{"rate limit", 429, "", model.ErrRateLimited},
		{"wrong hash", 200, "", ErrChecksum},
		{"too large", 200, "", guanchao.ErrHTTPResponseTooLarge},
		{"foreign domain", 302, "https://us.aws.cdn.hf.co.invalid/key?t=private", model.ErrProtocol},
		{"userinfo", 302, "https://user@us.aws.cdn.hf.co/key?t=private", model.ErrProtocol},
		{"another redirect", 302, "https://us.gcp.cdn.hf.co/key?t=private", model.ErrProtocol},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := NewClient(admission.Builtin())
			calls := 0
			c.transport = mock(func(*http.Request) (*http.Response, error) {
				calls++
				res := response(tc.status, []byte("private"))
				if tc.name == "too large" {
					res.ContentLength = maxBytes + 1
				}
				res.Header.Set("Location", tc.location)
				return res, nil
			})
			data, err := c.download(context.Background(), "SZ/000001", make([]byte, sha256.Size))
			wantCalls := 1
			if tc.name == "another redirect" {
				wantCalls = 2
			}
			if !errors.Is(err, tc.want) || strings.Contains(err.Error(), "private") || data != nil || calls != wantCalls {
				t.Fatal("download contract", err, calls)
			}
		})
	}
}

func TestInvalidFile(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func([]syntheticRow)
		want   error
	}{
		{"security", func(rows []syntheticRow) { rows[2].Symbol = "600519" }, model.ErrProtocol},
		{"recess", func(rows []syntheticRow) { rows[121].Timestamp -= time.Minute.Microseconds() }, stock.ErrBarAlignment},
		{"two observations", func(rows []syntheticRow) { rows[1] = rows[0] }, stock.ErrBarConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := synthetic()
			tc.mutate(rows)
			r, data := input(t, rows)
			c := NewClient(admission.Builtin())
			c.transport = mock(func(*http.Request) (*http.Response, error) { return response(200, data), nil })
			if s, err := c.Open(context.Background(), r); s != nil || !errors.Is(err, tc.want) {
				t.Fatal(err)
			}
		})
	}
}

package moneytree_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/moneytree"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// 字段和数值均为合成样本，签发与下载只走内存传输。
const (
	signer = "https://money-tree.eyunzhu.com/v1/sign?path="
	cdn    = "https://money-tree-data.eyunzhu.com"
	file   = "/daily_kline/origin/000008.SZ.csv"
	first  = "/daily_kline/date/20000131.csv"
	last   = "/daily_kline/date/20000201.csv"
	header = "symbol,trade_date,open,high,low,close,pre_close,change,pct_chg,vol,amount\n"
	row    = "000008.SZ,20000131,13.100,14,12,13.0200,,,,2.19,3.01940\n"
	next   = "000008.SZ,20000201,13,14,11,13.0000000000000001,13,0,0,0,0\n"
	other  = "600003.SH,20000131,21,23,21,22,,,,3,6.55\n"
)

var (
	sz        = model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000008"}
	sh        = model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: "600003"}
	selection = guanchao.Selection{Source: moneytree.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	request   = stock.DailyRequest{ID: sz, Dates: model.DateRange{Start: "2000-01-31", End: "2000-02-01"}}
)

func reply(media, body string) providertest.Reply {
	return providertest.Reply{Status: 200, Header: http.Header{"Content-Type": {media + "; charset=utf-8"}}, Body: body}
}

func target(path string) string {
	return cdn + path + "?sign=" + strings.Repeat("a", 32) + "&t=1700000000"
}

func issue(path string) providertest.Reply {
	return reply("application/json", fmt.Sprintf(`{"code":0,"data":{"url":%q,"expires_at":%d,"expires_in":600,"cached":true}}`, target(path), time.Now().Unix()+600))
}

func csv(lines string) providertest.Reply { return reply("text/csv", header+lines) }

func client(t *testing.T, config moneytree.Config, opts ...guanchao.Option) *guanchao.Client {
	t.Helper()
	config.ConfirmedCNY = []model.InstrumentID{sz, sh}
	c, err := moneytree.NewClient(config, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestContract(t *testing.T) {
	s := providertest.Suite[stock.DailyRequest, stock.DailyInput]{
		Endpoint: stock.DailyEndpoint(), Selection: selection,
		Setup: func(r *providertest.Recorder) (*guanchao.Client, error) {
			return moneytree.NewClient(moneytree.Config{Transport: r, ConfirmedCNY: []model.InstrumentID{sz}})
		},
	}
	type tc = providertest.Case[stock.DailyRequest, stock.DailyInput]
	tests := []tc{
		{Name: "file", Request: request, Replies: []providertest.Reply{issue(file), csv(row + next)}, WantState: model.Complete, WantRows: 2},
		{Name: "outside", Request: request, Replies: []providertest.Reply{issue(file), csv(strings.Replace(row, "20000131", "20000101", 1))}, WantState: model.Complete},
		{Name: "wrong-symbol", Request: request, Replies: []providertest.Reply{issue(file), csv(other)}, WantState: model.Failed, WantError: model.ErrProtocol},
		{Name: "invalid-date", Request: request, Replies: []providertest.Reply{issue(file), csv(strings.Replace(row, "20000131", "20000231", 1))}, WantState: model.Failed, WantError: model.ErrProtocol},
		{Name: "extra-column", Request: request, Replies: []providertest.Reply{issue(file), reply("text/csv", "note,"+header+"x,"+row)}, WantState: model.Complete, WantRows: 1},
		{Name: "removed-column", Request: request, Replies: []providertest.Reply{issue(file), reply("text/csv", strings.Replace(header, ",close,", ",new_value,", 1))}, WantState: model.Failed, WantError: model.ErrProtocol},
		{Name: "adjusted-header", Request: request, Replies: []providertest.Reply{issue(file), reply("text/csv", strings.TrimSpace(header)+",adjust\n")}, WantState: model.Failed, WantError: model.ErrProtocol},
		{Name: "truncated", Request: request, Replies: []providertest.Reply{issue(file), csv(row + "000008.SZ,20000201,2")}, WantState: model.Failed, WantError: model.ErrParse},
		{Name: "bad-high", Request: request, Replies: []providertest.Reply{issue(file), csv(strings.Replace(row, ",14,", ",12,", 1) + next)}, WantState: model.Partial, WantRows: 1, WantError: model.ErrData},
		{Name: "no-amount", Request: request, Replies: []providertest.Reply{issue(file), csv(strings.Replace(row, "3.01940", "", 1) + next)}, WantState: model.Partial, WantRows: 1, WantError: moneytree.ErrMissingAmount,
			Inspect: func(got model.Result[stock.DailyInput], err error) error {
				var loc *moneytree.Location
				if !errors.As(err, &loc) || loc.Page != 1 || loc.Row != 2 || loc.Field != "amount" || *got.Failures[0].Coverage.Dates != (model.DateRange{Start: request.Dates.Start, End: request.Dates.Start}) {
					return errors.New("missing location")
				}
				return nil
			}},
		{Name: "no-permission", Request: request, Replies: []providertest.Reply{{Status: 403, Body: `{"code":40303}`}}, WantState: model.Failed, WantError: model.ErrUnauthorized},
		{Name: "limited", Request: request, Replies: []providertest.Reply{{Status: 429}}, WantState: model.Failed, WantError: model.ErrRateLimited},
		{Name: "business-limit", Request: request, Replies: []providertest.Reply{reply("application/json", `{"code":42901}`)}, WantState: model.Failed, WantError: model.ErrRateLimited},
		{Name: "missing-file", Request: request, Replies: []providertest.Reply{issue(file), {Status: 404}}, WantState: model.Failed, WantError: model.ErrNotCovered},
		{Name: "download-limit", Request: request, Replies: []providertest.Reply{issue(file), {Status: 429}}, WantState: model.Failed, WantError: model.ErrRateLimited},
	}
	if err := s.Run(context.Background(), tests...); err != nil {
		t.Fatal(err)
	}
}

func TestInvalidDailyRowsAreNotGaps(t *testing.T) {
	q := request
	q.Expected = []model.Date{q.Dates.Start, q.Dates.End}
	noAmount := strings.Replace(row, "3.01940", "", 1)
	badHigh := strings.Replace(next, ",14,", ",12,", 1)
	for _, tc := range []struct {
		name, rows string
		state      model.Completeness
	}{
		{"one-bad-row", noAmount + next, model.Partial},
		{"all-bad-rows", noAmount + badHigh, model.Failed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := providertest.NewRecorder(time.Time{}, issue(file), csv(tc.rows))
			c := client(t, moneytree.Config{Transport: rec})
			out, err := stock.QueryDaily(context.Background(), c, selection, q)
			if !out.ExpectedChecked || len(out.Gaps) != 0 || errors.Is(err, stock.ErrMissingDay) ||
				!errors.Is(err, stock.ErrInvalidDailyRow) || !errors.Is(err, moneytree.ErrMissingAmount) ||
				out.Result.Completeness != tc.state || len(out.Result.Records)+len(out.Result.Failures) != 2 {
				t.Fatalf("bad daily row classified as missing: %v", err)
			}
			var loc *moneytree.Location
			if !errors.As(err, &loc) || loc.Row != 2 || loc.Field != "amount" {
				t.Fatal("lost amount location")
			}
			if tc.state == model.Failed {
				var field *stock.FieldError
				if !errors.As(err, &field) || field.Field != "high" || !errors.Is(err, model.ErrInvalidValue) {
					t.Fatal("lost price validation error")
				}
			}
		})
	}

	// 明确预期空集时，即使唯一一行缺少金额，也要报告日期不在预期内。
	q.Dates.End = q.Dates.Start
	q.Expected = []model.Date{}
	rec := providertest.NewRecorder(time.Time{}, issue(file), csv(noAmount))
	out, err := stock.QueryDaily(context.Background(), client(t, moneytree.Config{Transport: rec}), selection, q)
	if !errors.Is(err, stock.ErrUnexpectedDay) || !errors.Is(err, moneytree.ErrMissingAmount) ||
		!out.ExpectedChecked || out.Result.Completeness != model.Failed || len(out.Gaps) != 0 {
		t.Fatalf("unexpected failed row: %v", err)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestOrigin(t *testing.T) {
	// 区间外已有历史价格矛盾，不能把区间内的正确数据改写或丢弃。
	historic := strings.Replace(strings.Replace(row, "20000131", "19990101", 1), ",14,", ",11,", 1)
	r := providertest.NewRecorder(time.Time{}, issue(file), csv(historic+next+row+row))
	var obs []moneytree.Observation
	c := client(t, moneytree.Config{
		Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
			want := signer + file
			if len(r.Calls()) == 1 {
				want = target(file)
			}
			if req.URL.String() != want || req.Method != "GET" || req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" {
				t.Fatal("unexpected route or credential")
			}
			return r.RoundTrip(req)
		}),
		Observe: func(v moneytree.Observation) { obs = append(obs, v) },
	})
	q := request
	q.Expected = []model.Date{q.Dates.Start, q.Dates.End}
	out, err := stock.QueryDaily(context.Background(), c, selection, q)
	if err != nil || len(out.Result.Records) != 2 || len(out.Duplicates) != 1 || !out.ExpectedChecked || len(r.Calls()) != 2 {
		t.Fatal("origin coverage", err)
	}
	a, b := out.Result.Records[0], out.Result.Records[1].Value
	if a.Meta == nil || a.Meta.Source != moneytree.Source || a.Meta.Method != model.MethodOnline || a.Meta.Origin != model.OriginRaw ||
		a.Meta.Collected == nil || *a.Meta.Coverage.Dates != q.Dates || a.Value.Status != stock.Provisional || a.Value.Basis != stock.Unadjusted ||
		a.Value.Version != moneytree.OriginVersion || a.Value.Date != q.Dates.Start || b.Date != q.Dates.End {
		t.Fatal("provenance or order")
	}
	vol, amount := a.Value.Volume, a.Value.Amount
	if a.Value.Close.Source.Number.String() != "13.0200" || b.Close.Normalized.Number.String() != "13.0000000000000001" ||
		vol.Source.Unit != model.UnitLot || vol.Spec.Multiplier.String() != "100" || vol.Normalized.Unit != model.UnitShare || vol.Normalized.Number.String() != "219" ||
		amount.Source.Unit != model.UnitThousand || amount.Source.Number.String() != "3.01940" || amount.Normalized.Currency != model.CurrencyCNY ||
		amount.Normalized.Number.String() != "3019.40" || b.Amount.Source.Number.Sign() != 0 {
		t.Fatal("scale, zero or units")
	}
	if len(obs) != 3 || obs[0].Row != 3 || obs[1].Page != 1 || obs[1].Volume != "2.19" || obs[1].Amount != "3.01940" || obs[1].Date != a.Value.Date {
		t.Fatal("observation")
	}
	encoded, err := json.Marshal(obs[1])
	if err != nil || string(encoded) != "{}" || strings.Contains(fmt.Sprintf("%#v", obs[1]), "3.01940") {
		t.Fatal("exposed observation")
	}
}

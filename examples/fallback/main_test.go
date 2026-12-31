package main

import (
	"context"
	"crypto/x509"
	"errors"
	"net/http"
	"slices"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
)

type reply = providertest.Reply

var (
	first   = reply{Status: 200, Body: `{"delay":"1m","rows":[{"date":"2024-04-01","close":"12.30","unit":"currency"}],"next":"second"}`}
	second  = reply{Status: 200, Body: `{"delay":"5m","rows":[{"date":"2024-04-01","close":"12.30","unit":"currency"},{"date":"2024-04-02","close":"12.50","unit":"currency"}]}`}
	limited = reply{Status: 429, Header: http.Header{"Retry-After": {"2"}}}
	empty   = reply{Status: 200, Body: `{"rows":[]}`}
	denied  = reply{Status: 403}
	reset   = reply{Err: syscall.ECONNRESET}
)

func TestProviderContract(t *testing.T) {
	suite := providertest.Suite[request, guanchao.Observation]{
		Endpoint: daily, Selection: primary.selection(),
		Setup: func(r *providertest.Recorder) (*guanchao.Client, error) {
			return client("demo", input{primary, r})
		},
	}
	type scenario = providertest.Case[request, guanchao.Observation]
	err := suite.Run(context.Background(),
		scenario{Name: "empty", Request: sample, Replies: []reply{empty}, WantState: model.Complete},
		scenario{Name: "renamed", Request: sample, Replies: []reply{{Status: 200, Body: `{"rows":[{"date":"2024-04-01","last":"12.30","unit":"currency"}]}`}}, WantError: model.ErrData},
		scenario{Name: "repeated-cursor", Request: sample, Replies: []reply{first, first}, WantState: model.Partial, WantRows: 1, WantError: guanchao.ErrCursor},
		scenario{Name: "denied", Request: sample, Replies: []reply{denied}, WantError: model.ErrUnauthorized},
		scenario{Name: "limited", Request: sample, Replies: []reply{limited, limited}, WantError: model.ErrRateLimited},
	)
	if err != nil {
		t.Fatal(err)
	}
}

func TestClientWorkflow(t *testing.T) {
	start := time.Unix(0, 0)
	main := providertest.NewRecorder(start, limited, first, second, second, denied, reset, reset)
	other := providertest.NewRecorder(start, second)
	c, err := client("demo", input{primary, main}, input{standby, other})
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Capabilities(string(primary))) != 1 || guanchao.Check(c, daily, primary.selection(), sample) != nil ||
		len(main.Calls()) != 0 || len(other.Calls()) != 0 {
		t.Fatal("能力检查不应请求数据")
	}

	plan := guanchao.Pagination[request, guanchao.Observation]{Key: func(o guanchao.Observation) string {
		id, _ := o.ID.MarshalText()
		return string(id) + "/" + string(o.Date) + "/" + o.Field
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var dates []model.Date
	var saved []byte
	commit := func(page model.Result[guanchao.Observation], pos guanchao.Checkpoint) error {
		data, err := pos.MarshalBinary()
		if err != nil {
			return err
		}
		for _, r := range page.Records {
			dates = append(dates, r.Value.Date)
		}
		saved = data
		cancel()
		return nil
	}
	stop, err := guanchao.Stream(ctx, c, daily, primary.selection(), sample, plan, guanchao.Checkpoint{}, commit)
	calls := main.Calls()
	if !errors.Is(err, context.Canceled) || !errors.Is(err, model.ErrPartial) || stop.Checkpoint.Progress().Pages != 1 ||
		len(calls) != 2 || calls[1].At.Sub(calls[0].At) != 2*time.Second {
		t.Fatalf("退避或取消错误 %v %v", calls, err)
	}
	var from guanchao.Checkpoint
	if err := from.UnmarshalBinary(saved); err != nil {
		t.Fatal(err)
	}
	ctx = context.Background()
	done, err := guanchao.Stream(ctx, c, daily, primary.selection(), sample, plan, from, commit)
	if err != nil || !done.Checkpoint.Progress().Done || !slices.Equal(dates, []model.Date{sample.Dates.Start, sample.Dates.End}) || len(main.Calls()) != 3 {
		t.Fatalf("续取缺失或重复 %v %v", dates, err)
	}
	another := sample
	another.ID.Code = "000002"
	items, err := guanchao.QueryBatch(ctx, c, daily, primary.selection(), []request{sample, another}, plan)
	if !errors.Is(err, model.ErrPartial) || len(items) != 2 || len(items[0].Result.Records) != 2 ||
		!errors.Is(items[1].Err, model.ErrUnauthorized) || len(other.Calls()) != 0 {
		t.Fatalf("批量失败 %v %v", items, err)
	}

	result, err := guanchao.QueryWithFallback(ctx, c, daily, primary.selection(), sample, policy())
	var detail *guanchao.HTTPError
	if err != nil || result.Result.Meta.Source != string(standby) || len(result.Attempts) != 2 ||
		!errors.As(result.Attempts[0].Err, &detail) || !detail.Retryable || detail.Attempts != 2 ||
		detail.Exhausted != guanchao.HTTPAttemptBudget || len(main.Calls()) != 7 || len(other.Calls()) != 1 {
		t.Fatalf("切换错误 %v %v", result.Attempts, err)
	}
	report, err := guanchao.Compare(guanchao.ComparisonInput{Contract: contract(), Result: items[0].Result},
		guanchao.ComparisonInput{Contract: contract(), Result: result.Result, Attempts: result.Attempts})
	if err != nil || report.Matched != 2 || len(report.Right.Attempts) != 2 {
		t.Fatalf("核对结果 %v %v", report, err)
	}
	t.Logf("主源请求 %d 次，备用源 %d 次，限流等待 %v，恢复日期 %v，核对 %d 行", len(main.Calls()), len(other.Calls()), calls[1].At.Sub(calls[0].At), dates, report.Matched)
}

func TestConcurrentAccounts(t *testing.T) {
	var group sync.WaitGroup
	start := make(chan struct{})
	for account, replies := range map[string][]reply{"reader": {limited, second}, "guest": {denied}} {
		recorder := providertest.NewRecorder(time.Unix(0, 0), replies...)
		c, err := client(account, input{primary, recorder})
		if err != nil {
			t.Fatal(err)
		}
		group.Add(1)
		go func() {
			defer group.Done()
			<-start
			got, err := guanchao.Query(context.Background(), c, daily, primary.selection(), sample)
			if account == "reader" && (err != nil || len(got.Records) != 2 || len(recorder.Calls()) != 2) {
				t.Errorf("读取账号 %v", err)
			}
			if account == "guest" && (!errors.Is(err, model.ErrUnauthorized) || len(recorder.Calls()) != 1 ||
				!recorder.Now().Equal(time.Unix(0, 0))) {
				t.Errorf("拒权账号 %v", err)
			}
		}()
	}
	close(start)
	group.Wait()
}

func TestNoFallbackAfterRefusal(t *testing.T) {
	for name, replies := range map[string][]reply{
		"denied": {denied}, "limited": {limited, limited}, "permanent": {{Err: errors.New("permanent transport failure")}},
		"certificate-timeout": {{Err: errors.Join(x509.UnknownAuthorityError{}, context.DeadlineExceeded)}},
		"denied-timeout":      {{Err: errors.Join(model.ErrUnauthorized, context.DeadlineExceeded)}},
		"quota-reset":         {{Err: errors.Join(model.ErrQuota, syscall.ECONNRESET)}},
		"canceled":            {{Err: context.Canceled}},
	} {
		t.Run(name, func(t *testing.T) {
			main := providertest.NewRecorder(time.Unix(0, 0), replies...)
			other := providertest.NewRecorder(time.Unix(0, 0), second)
			c, err := client("demo", input{primary, main}, input{standby, other})
			if err != nil {
				t.Fatal(err)
			}
			p := policy()
			p.On = append(p.On, model.ErrUnauthorized, model.ErrRateLimited)
			got, err := guanchao.QueryWithFallback(context.Background(), c, daily, primary.selection(), sample, p)
			if err == nil || len(main.Calls()) != len(replies) || len(other.Calls()) != 0 || got.Stopped != guanchao.RejectTrigger {
				t.Fatalf("意外切换 %v %v", got.Attempts, err)
			}
		})
	}
}

func TestFallbackStopsAfterFirstPage(t *testing.T) {
	start := time.Unix(0, 0)
	for cause, replies := range map[model.ErrorKind][]reply{
		model.ErrTransport:    {first, reset, reset},
		model.ErrUnauthorized: {first, denied},
	} {
		main := providertest.NewRecorder(start, replies...)
		other := providertest.NewRecorder(start, second)
		c, err := client("demo", input{primary, main}, input{standby, other})
		if err != nil {
			t.Fatal(err)
		}
		// 首页延迟已超限，续页失败仍须保留原始原因和部分结果。
		p := policy()
		zero := time.Duration(0)
		p.Required.Delay = &zero
		got, err := guanchao.QueryWithFallback(t.Context(), c, daily, primary.selection(), sample, p)
		if !errors.Is(err, model.ErrPartial) || !errors.Is(err, cause) || errors.Is(err, model.ErrData) ||
			got.Result.Meta.Source != string(primary) || len(got.Result.Records) != 1 ||
			len(main.Calls()) != len(replies) || len(other.Calls()) != 0 || got.Stopped != guanchao.RejectTrigger {
			t.Fatalf("续页中断后错误丢失或意外换源 %v %v", got, err)
		}
	}
}

func TestFallbackActualDelay(t *testing.T) {
	late := reply{Status: 200, Body: `{"delay":"6m","rows":[{"date":"2024-04-02","close":"12.50","unit":"currency"}]}`}
	emptyNext := reply{Status: 200, Body: `{"delay":"1m","rows":[],"next":"second"}`}
	lateEmpty := reply{Status: 200, Body: `{"delay":"6m","rows":[]}`}
	unknownNext := reply{Status: 200, Body: `{"rows":[],"next":"second"}`}
	for name, replies := range map[string][]reply{
		"later-page": {first, late}, "unknown-empty": {empty},
		"empty-then-unknown": {emptyNext, empty}, "empty-then-late": {emptyNext, lateEmpty},
		"rows-then-unknown": {first, empty}, "unknown-then-rows": {unknownNext, second},
	} {
		t.Run(name, func(t *testing.T) {
			start := time.Unix(0, 0)
			main := providertest.NewRecorder(start, reset, reset)
			backup := providertest.NewRecorder(start, replies...)
			unused := providertest.NewRecorder(start, second)
			c, err := client("demo", input{primary, main}, input{standby, backup}, input{control, unused})
			if err != nil {
				t.Fatal(err)
			}
			p := policy()
			p.Candidates = append(p.Candidates, guanchao.FallbackCandidate{Selection: control.selection(), Authorized: true})
			got, err := guanchao.QueryWithFallback(t.Context(), c, daily, primary.selection(), sample, p)
			if !errors.Is(err, model.ErrTransport) || !errors.Is(err, model.ErrData) || got.Stopped != guanchao.RejectDelay ||
				got.Result.Meta.Source != string(standby) || got.Result.Completeness != model.Complete ||
				len(got.Attempts) != 2 || !errors.Is(got.Attempts[1].Err, model.ErrData) || len(unused.Calls()) != 0 {
				t.Fatalf("时效不符应保留主源失败和备用源证据并停止 %v %v", got, err)
			}
		})
	}
	// 合法空页可以有后续，全部页均在时限内时允许完整空集。
	main := providertest.NewRecorder(time.Unix(0, 0), emptyNext, reply{Status: 200, Body: `{"delay":"5m","rows":[]}`})
	c, err := client("demo", input{primary, main})
	if err != nil {
		t.Fatal(err)
	}
	got, err := guanchao.QueryWithFallback(t.Context(), c, daily, primary.selection(), sample, policy())
	if err != nil || got.Result.Completeness != model.Complete || len(got.Result.Records) != 0 || len(main.Calls()) != 2 {
		t.Fatalf("错误拒绝合法空页 %v %v", got, err)
	}
}

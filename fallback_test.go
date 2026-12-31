package guanchao_test

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func closeContract() guanchao.SourceContract {
	asOf, _ := model.ParseInstant("2024-04-03T16:00:00+08:00")
	return guanchao.SourceContract{
		Definition: "close.v1", Basis: "unadjusted", AsOf: &asOf,
		Fields: map[string]guanchao.FieldUnit{"close": {Unit: model.UnitCurrency, Currency: model.CurrencyCNY}},
	}
}

type syntheticDaily struct {
	source   string
	requests *[]string
	contract guanchao.SourceContract
	err      error
	partial  bool
	rowMeta  *model.Provenance
}

func (p syntheticDaily) SourceContract(q dailyRequest) (guanchao.SourceContract, error) {
	if q != sampleRequest() {
		return guanchao.SourceContract{}, model.ErrInvalidRequest
	}
	return p.contract, nil
}

func (p syntheticDaily) FetchPage(_ context.Context, q dailyRequest, _ string) (guanchao.Page[dailySample], error) {
	*p.requests = append(*p.requests, p.source)
	page := samplePage(q, p.source, model.MethodCustom, model.DecimalFromInt(12))
	page.Result.Meta.Delay = p.contract.Delay
	page.Result.Records[0].Meta = p.rowMeta
	if p.err != nil {
		page.Result.Failures = []model.Failure{{Instrument: &q.ID, Coverage: page.Result.Meta.Coverage, Err: model.NewError(model.ErrTimeout, p.err)}}
		page.Result.Completeness = model.Failed
		page.Result.Records = nil
		if p.partial {
			page.Result.Completeness = model.Partial
			page.Result.Records = []model.Record[dailySample]{{Value: dailySample{ID: q.ID, Close: model.DecimalFromInt(9)}}}
		}
	}
	return page, nil
}

func selection(source string) guanchao.Selection {
	return guanchao.Selection{Source: source, Method: model.MethodCustom}
}

func fallbackPolicy(names ...string) guanchao.FallbackPolicy {
	policy := guanchao.FallbackPolicy{On: []model.ErrorKind{model.ErrTimeout, model.ErrTransport}, Required: closeContract()}
	for _, name := range names {
		policy.Candidates = append(policy.Candidates, guanchao.FallbackCandidate{Selection: selection(name), Authorized: true})
	}
	return policy
}

func registerDaily(t *testing.T, client *guanchao.Client, scope guanchao.Scope, p syntheticDaily) {
	t.Helper()
	if err := guanchao.Register(client, sampleDaily, p.source, model.MethodCustom, []guanchao.Scope{scope}, p); err != nil {
		t.Fatal(err)
	}
}

func TestFallbackOrderAndEvidence(t *testing.T) {
	client := guanchao.NewClient()
	q := sampleRequest()
	scope, _ := dailyScope(q)
	var calls []string
	raw := errors.New("https://private.invalid/?secret=hidden")
	for _, name := range []string{"chosen", "primary", "other", "second"} {
		p := syntheticDaily{source: name, requests: &calls, contract: closeContract()}
		switch name {
		case "primary", "second":
			p.err = raw
		case "chosen":
			utc, _ := model.ParseInstant("2024-04-03T08:00:00Z")
			p.contract.AsOf = &utc
		}
		registerDaily(t, client, scope, p)
	}

	for _, policy := range []guanchao.FallbackPolicy{{}, {Candidates: fallbackPolicy("chosen").Candidates}} {
		calls = nil
		got, err := guanchao.QueryWithFallback(context.Background(), client, sampleDaily, selection("primary"), q, policy)
		if !errors.Is(err, raw) || !slices.Equal(calls, []string{"primary"}) || got.Result.Completeness != model.Failed {
			t.Fatalf("固定来源 %v %v", calls, err)
		}
	}
	calls = nil
	policy := fallbackPolicy("second", "primary", "chosen", "other")
	got, err := guanchao.QueryWithFallback(context.Background(), client, sampleDaily, selection("primary"), q, policy)
	if err != nil || !slices.Equal(calls, []string{"primary", "second", "chosen"}) || len(got.Attempts) != 4 {
		t.Fatalf("实际请求 %v, err=%v", calls, err)
	}
	t.Logf("实际请求顺序 %v", calls)
	if got.Result.Meta.Source != "chosen" || *got.Result.Meta.Coverage.Dates != q.Dates ||
		got.Result.Completeness != model.Complete || len(got.Result.Records) != 1 ||
		got.Attempts[2].Rejected != guanchao.RejectDuplicate || got.Attempts[3].Trigger != model.ErrTimeout {
		t.Fatalf("最终来源或切换证据 %v", got)
	}
	for _, a := range got.Attempts[:2] {
		if !errors.Is(a.Err, raw) || !errors.Is(a.Err, model.ErrTimeout) || len(a.Failures) != 1 ||
			*a.Failures[0].Instrument != q.ID || *a.Coverage.Dates != q.Dates {
			t.Fatalf("主源或候选的失败丢失 %v", a)
		}
	}
	b, err := json.Marshal(got)
	if err != nil || strings.Contains(string(b)+fmt.Sprintf("%#v", got), "hidden") {
		t.Fatalf("错误原因未经脱敏或序列化失败 %v", err)
	}
}

func TestFallbackRejectionsKeepOriginalFailure(t *testing.T) {
	q := sampleRequest()
	scope, _ := dailyScope(q)
	var calls []string
	client := guanchao.NewClient()
	for _, name := range []string{"primary", "no-permission", "newer", "latest", "adjusted", "different", "currency", "unit", "unknown", "short", "minute", "overseas"} {
		sc := scope
		p := syntheticDaily{source: name, requests: &calls, contract: closeContract()}
		switch name {
		case "primary":
			p.err = context.DeadlineExceeded
		case "newer":
			newer, _ := model.ParseInstant("2024-04-03T16:00:01+08:00")
			p.contract.AsOf = &newer
		case "latest":
			p.contract.AsOf = nil
		case "adjusted":
			p.contract.Basis = "forward"
		case "different":
			p.contract.Definition = "close.v2"
		case "currency":
			p.contract.Fields["close"] = guanchao.FieldUnit{Unit: model.UnitCurrency, Currency: model.CurrencyUSD}
		case "unit":
			p.contract.Fields["close"] = guanchao.FieldUnit{Unit: model.UnitCent, Currency: model.CurrencyCNY}
		case "unknown":
			p.contract.Basis = ""
		case "short":
			sc.Dates = &model.DateRange{Start: q.Dates.Start, End: q.Dates.Start}
		case "minute":
			sc.Granularity = "minute"
		case "overseas":
			sc.Market, sc.Venue = "US", "XNAS"
		}
		registerDaily(t, client, sc, p)
	}
	policy := fallbackPolicy("no-permission", "newer", "latest", "adjusted", "different", "currency", "unit", "unknown", "short", "minute", "overseas", "s14")
	policy.Candidates[0].Authorized = false
	policy.Candidates[len(policy.Candidates)-1].Selection.Method = model.MethodOnline
	got, err := guanchao.QueryWithFallback(context.Background(), client, sampleDaily, selection("primary"), q, policy)
	want := []guanchao.Rejection{
		guanchao.RejectPermission, guanchao.RejectAsOf, guanchao.RejectAsOf, guanchao.RejectBasis,
		guanchao.RejectDefinition, guanchao.RejectFields, guanchao.RejectFields, guanchao.RejectContract,
		guanchao.RejectCapability, guanchao.RejectCapability, guanchao.RejectCapability, guanchao.RejectCapability,
	}
	if !errors.Is(err, context.DeadlineExceeded) || !slices.Equal(calls, []string{"primary"}) ||
		len(got.Attempts) != len(want)+1 || got.Result.Meta.Source != "primary" {
		t.Fatalf("拒选后实际请求 %v，原始失败 %v", calls, err)
	}
	for i, a := range got.Attempts[1:] {
		if a.Rejected != want[i] {
			t.Errorf("%s 原因 %v，应为 %v", a.Source, a.Rejected, want[i])
		}
	}
	if !errors.Is(got.Attempts[9].Err, model.ErrNotCovered) || !errors.Is(got.Attempts[len(want)].Err, admission.ErrSuspended) {
		t.Fatal("未保留范围或内置准入的具体原因")
	}
	t.Logf("拒选 %d 项，实际请求 %v", len(want), calls)
}

func TestFallbackForbiddenTrigger(t *testing.T) {
	scope, _ := dailyScope(sampleRequest())
	for _, tc := range []struct {
		name    string
		cause   error
		partial bool
	}{
		{"denied", model.ErrUnauthorized, false},
		{"rate", model.ErrRateLimited, false},
		{"quota", model.ErrQuota, false},
		{"canceled", context.Canceled, false},
		{"partial", model.ErrTimeout, true},
		{"invalid", model.ErrParse, false},
		{"permanent", model.ErrTransport, false},
		{"certificate", x509.UnknownAuthorityError{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			client := guanchao.NewClient()
			registerDaily(t, client, scope, syntheticDaily{source: "primary", requests: &calls, contract: closeContract(), err: tc.cause, partial: tc.partial})
			registerDaily(t, client, scope, syntheticDaily{source: "other", requests: &calls, contract: closeContract()})
			policy := fallbackPolicy("other")
			policy.On = append(policy.On, model.ErrUnauthorized, model.ErrRateLimited, model.ErrQuota)
			got, err := guanchao.QueryWithFallback(context.Background(), client, sampleDaily, selection("primary"), sampleRequest(), policy)
			if !errors.Is(err, tc.cause) || !slices.Equal(calls, []string{"primary"}) || got.Stopped != guanchao.RejectTrigger {
				t.Fatalf("实际请求 %v，错误 %v", calls, err)
			}
			if tc.partial && (!errors.Is(err, model.ErrPartial) || len(got.Result.Records) != 1) {
				t.Fatal("已取得的部分记录丢失")
			}
		})
	}
}

func TestFallbackScheduledDelay(t *testing.T) {
	q := sampleRequest()
	scope, _ := dailyScope(q)
	const required = guanchao.Server | guanchao.Scheduled
	client := guanchao.NewClient(guanchao.WithEnvironment(required))
	var calls []string
	zero, slow := time.Duration(0), 15*time.Minute
	for _, name := range []string{"primary", "manual", "server", "delayed", "unknown", "eligible"} {
		env := required
		p := syntheticDaily{source: name, requests: &calls, contract: closeContract()}
		p.contract.Delay = &zero
		switch name {
		case "primary":
			p.err = model.ErrTimeout
		case "manual":
			env = guanchao.Local
		case "server":
			env = guanchao.Server
		case "delayed":
			p.contract.Delay = &slow
		case "unknown":
			p.contract.Delay = nil
		}
		if err := guanchao.RegisterFor(client, sampleDaily, name, model.MethodCustom, []guanchao.Scope{scope}, p, env); err != nil {
			t.Fatal(err)
		}
	}
	policy := fallbackPolicy("manual", "server", "delayed", "unknown", "eligible")
	policy.Required.Delay = &zero
	got, err := guanchao.QueryWithFallback(t.Context(), client, sampleDaily, selection("primary"), q, policy)
	if err != nil || !slices.Equal(calls, []string{"primary", "eligible"}) || len(got.Attempts) != 6 ||
		got.Result.Meta.Source != "eligible" || !errors.Is(got.Attempts[0].Err, model.ErrTimeout) {
		t.Fatalf("实际请求 %v，错误 %v", calls, err)
	}
	for _, a := range got.Attempts[1:3] {
		if a.Rejected != guanchao.RejectCapability || !errors.Is(a.Err, model.ErrUnsupported) {
			t.Errorf("环境不匹配未拒选 %v", a)
		}
	}
	for _, a := range got.Attempts[3:5] {
		if a.Rejected != guanchao.RejectDelay {
			t.Errorf("未经确认的时效 %v", a)
		}
	}
	t.Logf("个人服务器定时，要求已知无延迟，实际请求 %v", calls)
}

func TestFallbackDelayOverrides(t *testing.T) {
	q := sampleRequest()
	scope, _ := dailyScope(q)
	var calls []string
	row := samplePage(q, "primary", model.MethodCustom, model.DecimalFromInt(12)).Result.Meta
	zero := time.Duration(0)
	p := syntheticDaily{source: "primary", requests: &calls, contract: closeContract(), rowMeta: &row}
	p.contract.Delay = &zero
	client := guanchao.NewClient()
	registerDaily(t, client, scope, p)
	policy := fallbackPolicy("unused")
	policy.Required.Delay = &zero
	got, err := guanchao.QueryWithFallback(t.Context(), client, sampleDaily, selection("primary"), q, policy)
	if !errors.Is(err, model.ErrData) || got.Stopped != guanchao.RejectDelay || len(got.Attempts) != 1 ||
		len(got.Result.Records) != 1 || got.Result.Records[0].Meta.Delay != nil {
		t.Fatalf("独立出处缺少延迟，不能继承批次零延迟 %v %v", got, err)
	}
	policy.Required.Delay = nil
	if _, err := guanchao.QueryWithFallback(t.Context(), client, sampleDaily, selection("primary"), q, policy); err != nil {
		t.Fatalf("未设时效约束 %v", err)
	}
}

// 用同一个显式超时主源逐项到达内置备用路径的准入检查，不读取任何交易数据。
type timeoutProvider struct{}

func (timeoutProvider) SourceContract(guanchao.Scope) (guanchao.SourceContract, error) {
	return closeContract(), nil
}

func (timeoutProvider) FetchPage(context.Context, guanchao.Scope, string) (guanchao.Page[struct{}], error) {
	return guanchao.Page[struct{}]{}, model.ErrTimeout
}

func TestFallbackBuiltinAdmission(t *testing.T) {
	var checked int
	for _, d := range admission.Builtin().Entries() {
		if d.Role != admission.Backup || d.Status == admission.Approved {
			continue
		}
		scope := guanchao.Scope{Market: d.Market, Venue: d.Venue, Asset: d.Asset, Granularity: d.Granularity}
		ep := guanchao.NewEndpoint[guanchao.Scope, struct{}](d.Capability, func(q guanchao.Scope) (guanchao.Scope, error) { return q, nil })
		c := guanchao.NewClient()
		if err := guanchao.Register(c, ep, "primary", model.MethodCustom, []guanchao.Scope{scope}, timeoutProvider{}); err != nil {
			t.Fatal(err)
		}
		policy := fallbackPolicy(d.Source)
		policy.Candidates[0].Selection.Method = model.Method(d.Mode)
		got, err := guanchao.QueryWithFallback(context.Background(), c, ep, selection("primary"), scope, policy)
		blocked := map[admission.Status]error{admission.Pending: admission.ErrPending, admission.Revoked: admission.ErrRevoked, admission.Suspended: admission.ErrSuspended}[d.Status]
		if !errors.Is(err, model.ErrTimeout) || len(got.Attempts) != 2 ||
			got.Attempts[1].Rejected != guanchao.RejectCapability || !errors.Is(got.Attempts[1].Err, blocked) {
			t.Errorf("未按准入拒绝 %v %v", d.Path, got.Attempts)
		}
		checked++
	}
	t.Logf("内置备用受限路径 %d 条", checked)
}

func TestFallbackStopsOnPrimaryMismatchOrStandbyDenial(t *testing.T) {
	q := sampleRequest()
	scope, _ := dailyScope(q)
	var calls []string
	client := guanchao.NewClient()
	for _, name := range []string{"primary", "denied", "unused"} {
		p := syntheticDaily{source: name, contract: closeContract(), requests: &calls}
		switch name {
		case "primary":
			p.err = context.DeadlineExceeded
		case "denied":
			p.err = model.ErrUnauthorized
		}
		registerDaily(t, client, scope, p)
	}
	policy := fallbackPolicy("denied", "unused")
	policy.Required.AsOf = nil
	got, err := guanchao.QueryWithFallback(context.Background(), client, sampleDaily, selection("primary"), q, policy)
	if !errors.Is(err, context.DeadlineExceeded) || !slices.Equal(calls, []string{"primary"}) || got.Stopped != guanchao.RejectAsOf {
		t.Fatalf("请求和主源时点不同仍切换 %v %v", calls, err)
	}
	calls = nil
	policy.Required = closeContract()
	got, err = guanchao.QueryWithFallback(context.Background(), client, sampleDaily, selection("primary"), q, policy)
	if !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, model.ErrUnauthorized) ||
		!slices.Equal(calls, []string{"primary", "denied"}) || got.Stopped != guanchao.RejectTrigger {
		t.Fatalf("候选拒权后实际请求 %v，错误 %v", calls, err)
	}
}

package security_test

import (
	"errors"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

func TestHistorySeparateEnvironments(t *testing.T) {
	h := history(t, lifecycle())
	sel := guanchao.Selection{Source: "sample-history", Method: model.MethodCustom}
	const env = guanchao.Server | guanchao.Scheduled
	for _, tc := range []struct {
		name          string
		listing, risk guanchao.Environment
	}{
		{"listing", env, guanchao.Server},
		{"risk", guanchao.Scheduled, env},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := security.HistoryQuery{Scope: sz, ID: "one", Day: "2024-02-06", AsOf: cutoff}
			c := guanchao.NewClient(guanchao.WithEnvironment(env))
			if err := h.RegisterListingFor(c, tc.listing); err != nil {
				t.Fatal(err)
			}
			if err := h.RegisterRiskFor(c, tc.risk); err != nil {
				t.Fatal(err)
			}
			allowed, denied := security.ListingEndpoint(), security.RiskEndpoint()
			if tc.risk == env {
				allowed, denied = denied, allowed
			}
			if r, err := guanchao.Query(t.Context(), c, denied, sel, q); !errors.Is(err, model.ErrUnsupported) || len(r.Records) != 0 {
				t.Fatal("不能合并同一来源下不同端点的使用环境", err)
			}
			r, err := guanchao.Query(t.Context(), c, allowed, sel, q)
			if err != nil || len(r.Records) != 1 {
				t.Fatal(err)
			}
			v := r.Records[0].Value
			if tc.risk == env {
				if v.Risk == nil || v.Risk.Value != security.BothWarnings || v.Listing != nil || v.ShortName != nil {
					t.Fatal("风险查询超出声明或返回错误", v)
				}
			} else if v.Listing == nil || v.Listing.Value != security.Listed || v.Risk != nil {
				t.Fatal("上市阶段查询超出声明或返回错误", v)
			}
			q.AsOf = moment(t, "2024-02-20T23:00:00").Time()
			if r, err := guanchao.Query(t.Context(), c, allowed, sel, q); !errors.Is(err, model.ErrTimeUncertain) || len(r.Records) != 0 {
				t.Fatal("已获许可仍须按公布时间过滤", err)
			}
		})
	}
}

func TestSecurityRegistrationEnvironments(t *testing.T) {
	d := directory(t, []security.Snapshot{sample(sz, "A", "000077")}, sz)
	h := history(t, lifecycle())
	halt := halts(t, period("pause", security.Halt{Status: security.Halted, Reason: "事项核实"}, "2024-03-01", "2024-03-01"))
	u := pool(t, halt)
	span, events := schedule(t)
	ipo, err := security.NewIPOCalendar("issues", []security.IPOCoverage{span}, events)
	if err != nil {
		t.Fatal(err)
	}

	const env = guanchao.Server | guanchao.Scheduled
	local := guanchao.NewClient(guanchao.WithEnvironment(env))
	for _, register := range []func(*guanchao.Client) error{d.Register, h.RegisterListing, h.RegisterRisk, halt.Register, u.Register, ipo.Register} {
		if err := register(local); err != nil {
			t.Fatal(err)
		}
	}
	directories := guanchao.Selection{Source: "demo", Method: model.MethodCustom}
	histories := guanchao.Selection{Source: "sample-history", Method: model.MethodCustom}
	stops := guanchao.Selection{Source: "events", Method: model.MethodCustom}
	pools := guanchao.Selection{Source: "pool", Method: model.MethodCompute}
	offers := guanchao.Selection{Source: "issues", Method: model.MethodCustom}
	for _, sel := range []guanchao.Selection{directories, histories, stops, pools, offers} {
		routes := local.Discover(sel)
		if len(routes) == 0 {
			t.Fatal("缺少本机声明", sel)
		}
		for _, offer := range routes {
			if offer.Environments != guanchao.Local || !errors.Is(offer.Err, model.ErrUnsupported) {
				t.Fatal("缺省注册只允许本机", offer)
			}
		}
	}

	c := guanchao.NewClient(guanchao.WithEnvironment(env))
	for _, register := range []func(*guanchao.Client, guanchao.Environment) error{d.RegisterFor, halt.RegisterFor, u.RegisterFor, ipo.RegisterFor} {
		if err := register(c, env); err != nil {
			t.Fatal(err)
		}
	}
	candidate, err := guanchao.Query(t.Context(), c, security.DirectoryEndpoint(), directories, security.Query{Market: "CN", Day: "2024-02-29", AsOf: cutoff, Code: "000077"})
	if err != nil || len(candidate.Records) != 1 || candidate.Records[0].Value.ID != "A" {
		t.Fatal("历史名录", err)
	}
	at := moment(t, "2024-03-01T10:00:00").Time()
	asOf := moment(t, "2024-03-04T10:00:00").Time()
	day := model.Date("2024-03-01")
	stop, err := guanchao.Query(t.Context(), c, security.HaltEndpoint(), stops, security.HaltQuery{Scope: sz, ID: "A", Dates: model.DateRange{Start: day, End: day}, At: at, AsOf: asOf})
	if err != nil || len(stop.Records) != 1 || stop.Records[0].Value.Status != security.Halted {
		t.Fatal("时点停牌", err)
	}
	members, err := guanchao.Query(t.Context(), c, security.UniverseEndpoint(), pools, security.UniverseQuery{Market: "CN", Day: day, At: at, AsOf: asOf})
	if !errors.Is(err, model.ErrPartial) || len(members.Records) != 1 || members.Records[0].Value.Tradable.Status != security.Excluded || len(members.Failures) == 0 {
		t.Fatal("部分股票池保留停牌排除项与缺失场所", err)
	}
	issues, err := guanchao.Query(t.Context(), c, security.IPOEndpoint(), offers, security.IPOQuery{Market: "CN", Venue: sz.Venue, Dates: span.Dates, ID: "B", AsOf: asOf})
	if err != nil || len(issues.Records) == 0 {
		t.Fatal("发行资料", err)
	}
}

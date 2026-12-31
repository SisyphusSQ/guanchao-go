package fund_test

import (
	"errors"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/fund"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestHoldingRegistrationEnvironments(t *testing.T) {
	report := portfolio(t)
	h, err := fund.NewHoldings("forms", []fund.HoldingReport{report})
	if err != nil {
		t.Fatal(err)
	}
	q := holdingQuery(report)
	want, err := h.Lookup(t.Context(), q)
	if !errors.Is(err, model.ErrPartial) || len(want.Records) != 1 {
		t.Fatal(err)
	}
	env := guanchao.Server | guanchao.Scheduled
	sel := guanchao.Selection{Source: "forms", Method: model.MethodCustom}
	for _, tc := range []struct {
		name     string
		register func(*guanchao.Client) error
	}{
		{"local", h.Register},
		{"serverOnly", func(c *guanchao.Client) error { return h.RegisterFor(c, guanchao.Server) }},
		{"scheduledOnly", func(c *guanchao.Client) error { return h.RegisterFor(c, guanchao.Scheduled) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := guanchao.NewClient(guanchao.WithEnvironment(env))
			if err := tc.register(c); err != nil {
				t.Fatal(err)
			}
			r, err := guanchao.Query(t.Context(), c, fund.HoldingsEndpoint(), sel, q)
			if !errors.Is(err, model.ErrUnsupported) || len(r.Records) != 0 {
				t.Fatal("声明未覆盖两个环境", err)
			}
		})
	}

	c := guanchao.NewClient(guanchao.WithEnvironment(env))
	if err := h.RegisterFor(c, env); err != nil {
		t.Fatal(err)
	}
	got, err := guanchao.Query(t.Context(), c, fund.HoldingsEndpoint(), sel, q)
	if !errors.Is(err, model.ErrPartial) || len(got.Records) != 1 || len(got.Failures) != len(want.Failures) {
		t.Fatal("保留部分持仓和缺口", err)
	}
	w, g := want.Records[0].Value, got.Records[0].Value
	if g.Version != w.Version || len(g.Positions) != len(w.Positions) || g.Positions[0].Raw != w.Positions[0].Raw {
		t.Fatal("同一份报告的版本或持仓不符")
	}
}

func TestDirectoryNAVRankSeparateEnvironments(t *testing.T) {
	d, rows, rq := navFixture(t)
	n := navBook(t, d, rows)
	env := guanchao.Server | guanchao.Scheduled
	dir := guanchao.Selection{Source: "demo-funds", Method: model.MethodCustom}
	nav := guanchao.Selection{Source: "my-nav", Method: model.MethodCustom}
	rank := guanchao.Selection{Source: "my-nav", Method: model.MethodCompute}
	dq := fund.Query{Market: "CN", Day: rq.Days[0], AsOf: rq.AsOf}
	nq := fund.NAVQuery{Key: rq.Samples[0], Days: rq.Days, AsOf: rq.AsOf}

	local := guanchao.NewClient(guanchao.WithEnvironment(env))
	for _, register := range []func(*guanchao.Client) error{d.Register, n.RegisterNAV, n.RegisterRank} {
		if err := register(local); err != nil {
			t.Fatal(err)
		}
	}
	for _, err := range []error{
		guanchao.Check(local, fund.DirectoryEndpoint(), dir, dq),
		guanchao.Check(local, fund.NAVEndpoint(), nav, nq),
		guanchao.Check(local, fund.RankEndpoint(), rank, rq),
	} {
		if !errors.Is(err, model.ErrUnsupported) {
			t.Fatal("默认仅本机", err)
		}
	}

	c := guanchao.NewClient(guanchao.WithEnvironment(env))
	if err := n.RegisterRankFor(c, env); err != nil {
		t.Fatal(err)
	}
	r, err := guanchao.Query(t.Context(), c, fund.RankEndpoint(), rank, rq)
	if !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || len(r.Records[0].Value.Ranked) != 3 {
		t.Fatal("获准排行仍保留缺失样本", err)
	}
	if !errors.Is(guanchao.Check(c, fund.NAVEndpoint(), nav, nq), model.ErrUnsupported) ||
		!errors.Is(guanchao.Check(c, fund.DirectoryEndpoint(), dir, dq), model.ErrUnsupported) {
		t.Fatal("注册排行不能附带开放净值或目录")
	}
	if err := d.RegisterFor(c, env); err != nil {
		t.Fatal(err)
	}
	if err := n.RegisterNAVFor(c, env); err != nil {
		t.Fatal(err)
	}
	list, err := guanchao.Query(t.Context(), c, fund.DirectoryEndpoint(), dir, dq)
	if err != nil || len(list.Records) == 0 {
		t.Fatal("读取基金目录", err)
	}
	values, err := guanchao.Query(t.Context(), c, fund.NAVEndpoint(), nav, nq)
	if err != nil || len(values.Records) != len(nq.Days) {
		t.Fatal("读取净值", err)
	}
}

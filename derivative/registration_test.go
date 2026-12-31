package derivative_test

import (
	"errors"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/derivative"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const archiveUse = guanchao.Server | guanchao.Scheduled | guanchao.Offline

func denied[Q, T any](t *testing.T, c *guanchao.Client, ep *guanchao.Endpoint[Q, T], sel guanchao.Selection, q Q) {
	t.Helper()
	r, err := guanchao.Query(t.Context(), c, ep, sel, q)
	if !errors.Is(err, model.ErrUnsupported) || len(r.Records) != 0 {
		t.Fatalf("不应读取 %+v，得到 %d 行, %v", q, len(r.Records), err)
	}
}

func TestCatalogEnvironments(t *testing.T) {
	future := fixture(model.VenueSHFE, "T2409", "2024-09")
	option := future
	option.ID.Asset, option.Underlying = model.AssetOption, &future.ID
	opening := calendar.Session{Kind: calendar.OpeningAuction, Period: span(t, "2024-06-14T20:55:00", "2024-06-14T21:00:00")}
	night := calendar.Session{Kind: derivative.Night, Period: span(t, "2024-06-14T21:00:00", "2024-06-15T02:30:00")}
	data := metalData(t)
	for _, v := range []derivative.Contract{future, option} {
		data.Contracts = append(data.Contracts, v)
		data.Rules = append(data.Rules, terms(v))
		data.Schedules = append(data.Schedules, schedule(v, day("2024-06-17", calendar.Open, opening, night)))
	}
	b := catalog(t, data)
	contract, session := derivative.ContractEndpoint(), derivative.SessionEndpoint()
	q := query(t, future)
	tick := derivative.SessionQuery{Key: future.Key, AsOf: q.AsOf, At: instant(t, "2024-06-14T20:59:59+08:00")}
	opt := tick
	opt.Key = option.Key
	// 旧入口在本机仍包含期权。仅改客户端用途不会扩权。
	for _, env := range []guanchao.Environment{guanchao.Local, archiveUse} {
		c := guanchao.NewClient(guanchao.WithEnvironment(env))
		if err := b.RegisterContracts(c); err != nil {
			t.Fatal(err)
		}
		if err := b.RegisterSessions(c); err != nil {
			t.Fatal(err)
		}
		if env == guanchao.Local {
			if err := guanchao.Check(c, contract, source, query(t, option)); err != nil {
				t.Fatal(err)
			}
			if err := guanchao.Check(c, session, source, opt); err != nil {
				t.Fatal(err)
			}
		} else {
			denied(t, c, contract, source, q)
			denied(t, c, session, source, tick)
		}
	}
	c := guanchao.NewClient(guanchao.WithEnvironment(archiveUse))
	for _, asset := range []model.AssetClass{"", model.AssetOption} {
		if err := b.RegisterContractsFor(c, asset, archiveUse); !errors.Is(err, model.ErrInvalidRequest) {
			t.Fatal(err)
		}
		if err := b.RegisterSessionsFor(c, asset, archiveUse); !errors.Is(err, model.ErrInvalidRequest) {
			t.Fatal(err)
		}
	}
	if err := b.RegisterContractsFor(c, model.AssetFuture, archiveUse); err != nil {
		t.Fatal(err)
	}
	if err := b.RegisterContractsFor(c, model.AssetMetal, guanchao.Server|guanchao.Offline); err != nil {
		t.Fatal(err)
	}
	specs, err := guanchao.Query(t.Context(), c, contract, source, q)
	if err != nil || len(specs.Records) != 1 || specs.Records[0].Value.Key != future.Key {
		t.Fatal(specs, err)
	}
	denied(t, c, contract, source, query(t, option))
	denied(t, c, contract, source, query(t, data.Contracts[0]))
	denied(t, c, session, source, tick)
	if err := b.RegisterSessionsFor(c, model.AssetFuture, archiveUse); err != nil {
		t.Fatal(err)
	}
	denied(t, c, session, source, opt)
	for _, kind := range []calendar.SessionKind{calendar.OpeningAuction, derivative.Night} {
		r, err := guanchao.Query(t.Context(), c, session, source, tick)
		if err != nil || len(r.Records) != 1 || r.Records[0].Value.Period.Kind != kind || r.Records[0].Value.Time.TradingDay != q.Date {
			t.Fatal(r, err)
		}
		tick.At = instant(t, "2024-06-14T21:00:00+08:00")
	}
}

func TestQuoteEnvironments(t *testing.T) {
	cat, tick := tapeFixture(t)
	snapshots, err := derivative.NewFutureSnapshots("ticks", cat, []derivative.FutureTick{tick})
	if err != nil {
		t.Fatal(err)
	}
	custom := guanchao.Selection{Source: "ticks", Method: model.MethodCustom}
	sq := derivative.SnapshotQuery{Key: tick.Key, AsOf: tick.Available.Time()}
	daily := futureFile(model.VenueSHFE, shfeHeader+"2409,96,98,110,96,106,104,1234,19.23,850,-22")
	ranking := derivative.RankingScope{Level: derivative.ByContract, Code: tick.Key.ID.Code, Month: tick.Key.Month, Group: "期货公司会员"}
	a := fixture(tick.Key.ID.Venue, tick.Key.ID.Code, tick.Key.Month)
	futures := book(t, derivative.Data{Contracts: []derivative.Contract{a}, Rules: []derivative.Rule{terms(a)}}, daily, rankingFile(a.ID.Venue, ranking, memberRows))
	dq := derivative.DailyQuery{FutureDay: daily.FutureDay, Code: a.ID.Code, Month: a.Month, AsOf: query(t, a).AsOf}
	metals := readMetal(t, metalData(t), metalFile(t, derivative.MetalDaily, spotRow))
	files := guanchao.Selection{Source: "own-metal", Method: model.MethodFile}
	mq := metalRequest(t, "Au99.99", derivative.Spot)
	dayEP, snapshotEP, metalEP := derivative.FutureDailyEndpoint(), derivative.FutureSnapshotEndpoint(), derivative.MetalHistoryEndpoint()
	old := guanchao.NewClient(guanchao.WithEnvironment(archiveUse))
	for _, register := range []func(*guanchao.Client) error{futures.RegisterDaily, snapshots.RegisterSnapshots, metals.RegisterHistory} {
		if err := register(old); err != nil {
			t.Fatal(err)
		}
	}
	denied(t, old, dayEP, futuresSource, dq)
	denied(t, old, snapshotEP, custom, sq)
	denied(t, old, metalEP, files, mq)
	c := guanchao.NewClient(guanchao.WithEnvironment(archiveUse))
	if err := futures.RegisterDailyFor(c, archiveUse); err != nil {
		t.Fatal(err)
	}
	if err := futures.RegisterMembers(c); err != nil {
		t.Fatal(err)
	}
	denied(t, c, derivative.FutureMembersEndpoint(), futuresSource, derivative.MembersQuery{FutureDay: dq.FutureDay, AsOf: dq.AsOf, Scope: ranking})
	denied(t, c, snapshotEP, custom, sq)
	if err := snapshots.RegisterSnapshotsFor(c, archiveUse); err != nil {
		t.Fatal(err)
	}
	if err := metals.RegisterHistoryFor(c, archiveUse); err != nil {
		t.Fatal(err)
	}
	d, err := guanchao.Query(t.Context(), c, dayEP, futuresSource, dq)
	if err != nil || len(d.Records) != 1 || d.Records[0].Value.Close.String() != "106" || d.Records[0].Value.Settlement.String() != "104" {
		t.Fatal(d, err)
	}
	s, err := guanchao.Query(t.Context(), c, snapshotEP, custom, sq)
	if err != nil || len(s.Records) != 1 || s.Records[0].Value.Tick.Last.String() != "90" || s.Records[0].Value.Session.Time.TradingDay != dq.Date {
		t.Fatal(s, err)
	}
	m, err := guanchao.Query(t.Context(), c, metalEP, files, mq)
	if err != nil || len(m.Records) != 1 || m.Records[0].Value.Spec.ID.Code != mq.Code {
		t.Fatal(m, err)
	}
	mq.Session = derivative.MetalNight
	denied(t, c, metalEP, files, mq)
}

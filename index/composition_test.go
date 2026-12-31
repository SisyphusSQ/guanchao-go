package index_test

import (
	"context"
	"errors"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/index"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

func raw(code string) index.SecurityCode {
	return index.SecurityCode{Market: "CN", Venue: "XSHG", Asset: "stock", Code: code}
}

func fixture(t *testing.T) (index.Series, index.CompositionRequest) {
	t.Helper()
	s := sample()
	s.Daily, s.Valuations = nil, nil
	sc := security.Scope{Market: "CN", Venue: "XSHG", Asset: model.AssetStock}
	stock := func(id, code string, start, end model.Date) security.Entry {
		return security.Entry{ID: security.ID(id), Instrument: model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: "stock", Code: code}, Dates: model.DateRange{Start: start, End: end}}
	}
	dir, err := security.NewDirectory("example-symbols", []security.Snapshot{{
		Scope: sc, Dates: s.Info.Effective, Complete: true, Published: s.Info.Evidence.Published,
		Entries: []security.Entry{stock("a", "000001", first, "2025-06-08"), stock("a", "000009", second, second),
			stock("b", "000002", first, second), stock("c", "000003", first, second), stock("d", "000004", first, second)},
	}}, sc)
	if err != nil {
		t.Fatal(err)
	}
	q := index.CompositionRequest{Key: s.Info.Key, Day: first, AsOf: asOf, Securities: dir}
	s.Members = []index.MemberFile{
		{FileInfo: index.FileInfo{Complete: true, Evidence: s.Info.Evidence}, Kind: index.FullList, Window: index.Window{Dates: s.Info.Effective},
			Rows: []index.MemberRow{{Security: raw("000001")}, {Security: raw("000002")}}},
		{FileInfo: index.FileInfo{Complete: true, Evidence: evidence("delta", "2025-06-06T09:00:00Z")}, Kind: index.Changes, Temporary: true,
			Window: index.Window{Dates: model.DateRange{Start: second, End: second}},
			Rows:   []index.MemberRow{{Security: raw("000002"), Action: index.Remove}, {Security: raw("000003"), Action: index.Add}}},
	}
	s.Weights = []index.WeightFile{
		{FileInfo: index.FileInfo{Complete: true, Evidence: evidence("w1", "2025-06-06T10:00:00Z")}, Day: first,
			Rows: []index.WeightRow{{Security: raw("000001"), Weight: number("15.00", model.UnitPercent, "")}, {Security: raw("000002"), Weight: number("0.27", model.UnitRatio, "")}}},
	}
	return s, q
}

func TestAdjustmentAndWeights(t *testing.T) {
	s, q := fixture(t)
	s.Weights[0].Denominator = "总样本调整市值"
	d := read(t, s)
	ctx := context.Background()
	before, err := d.Members(ctx, q)
	if err != nil || len(before.Records[0].Value.Applied) != 1 || before.Records[0].Value.Members[1].ID != "b" {
		t.Fatal("公告未到生效日即改变名单", err)
	}
	weights, err := d.Weights(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	a, b := weights.Records[0].Value.Weights[0], weights.Records[0].Value.Weights[1]
	if weights.Records[0].Value.Denominator != s.Weights[0].Denominator || a.Value.Source.Number.String() != "15.00" || a.Value.Normalized.Number.String() != "0.1500" || b.Value.Normalized.Number.String() != "0.27" {
		t.Fatal("未保持原始权重或发生重标")
	}
	*a.Value.Source.Number = model.Decimal{}
	q.Day = second
	r, err := d.History(ctx, index.HistoryRequest{CompositionRequest: q, WeightDay: first})
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, index.MissingMember) || !errors.Is(err, index.MissingWeight) {
		t.Fatal(err)
	}
	v := r.Records[0].Value
	if v.WeightDenominator != s.Weights[0].Denominator || v.MemberDay != second || v.WeightDay != first || len(v.Applied) != 2 || !v.Applied[1].Temporary || len(v.Positions) != 2 ||
		v.Positions[0].Member.Instrument.Code != "000009" || v.Positions[0].Weight.Instrument.Code != "000001" ||
		v.Positions[0].Weight.Value.Source.Number.String() != "15.00" || v.Positions[1].Member.ID != "c" || v.Positions[1].Weight != nil ||
		len(v.ExtraWeights) != 1 || v.ExtraWeights[0].ID != "b" {
		t.Fatal("未按稳定身份返回两日已知记录")
	}
	if _, err := d.Weights(ctx, q); !errors.Is(err, index.ErrSnapshotOnly) || !errors.Is(err, model.ErrNotCovered) {
		t.Fatal(err)
	}
	v2, err := d.History(ctx, index.HistoryRequest{CompositionRequest: q, WeightDay: second})
	if !errors.Is(err, index.ErrSnapshotOnly) || v2.Records[0].Value.WeightInfo != nil || len(v2.Records[0].Value.Positions) != 2 {
		t.Fatal("缺权重不应丢弃成分或借用前日", err)
	}
}

func TestMemberCutoffAndSnapshot(t *testing.T) {
	s, q := fixture(t)
	ctx := context.Background()
	q.Day = second
	q.AsOf = instant("2025-06-06T08:59:59Z").Time()
	r, err := read(t, s).Members(ctx, q)
	if err != nil || r.Records[0].Value.Members[1].ID != "b" {
		t.Fatal("尚未公告", err)
	}
	q.AsOf = instant("2025-06-06T09:00:00Z").Time()
	r, err = read(t, s).Members(ctx, q)
	if err != nil || r.Records[0].Value.Members[1].ID != "c" {
		t.Fatal("精确公开时点", err)
	}
	s.Members[1].Evidence.Published = model.Publication{Day: first, Zone: "Asia/Shanghai"}
	if _, err := read(t, s).Members(ctx, q); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal("日内时点未确定", err)
	}
	s.Members = s.Members[:1]
	s.Members[0].Window = index.Window{Dates: model.DateRange{Start: second, End: second}, Snapshot: true}
	q.Day = first
	if _, err := read(t, s).Members(ctx, q); !errors.Is(err, index.ErrSnapshotOnly) {
		t.Fatal("快照填入历史", err)
	}
}

func TestPartialComposition(t *testing.T) {
	s, q := fixture(t)
	ctx := context.Background()
	declared := 9
	s.Weights[0].Declared = &declared
	s.Weights[0].Rows = append(s.Weights[0].Rows,
		index.WeightRow{Security: raw("000001"), Weight: number("0.15", model.UnitRatio, "")},
		index.WeightRow{Security: raw("X"), Weight: number("0.2", model.UnitRatio, "")},
		index.WeightRow{Security: raw("000003"), Weight: number("5", model.UnitBasisPoint, "")},
		index.WeightRow{Security: raw("000004")})
	r, err := read(t, s).Weights(ctx, q)
	for _, target := range []error{model.ErrPartial, index.CountMismatch, index.DuplicateSecurity, index.UnknownSecurity, index.InvalidWeight, index.MissingWeight} {
		if !errors.Is(err, target) {
			t.Fatalf("未定位 %v, got %v", target, err)
		}
	}
	w := r.Records[0].Value
	if len(w.Weights) != 1 || w.Weights[0].ID != "b" || w.Rows != 6 || *w.Declared != 9 {
		t.Fatal("冲突项未隔离")
	}
	s.Members[1].Complete = false
	q.Day = second
	m, err := read(t, s).Members(ctx, q)
	if !errors.Is(err, index.IncompleteFile) || !errors.Is(err, index.UncertainBase) || len(m.Records[0].Value.Members) != 1 || m.Records[0].Value.Members[0].ID != "c" {
		t.Fatal("截断变更不能继承未确认成员", err)
	}
	s.Members[1].Complete = true
	s.Members[1].Rows[0].Security = raw("unknown")
	_, err = read(t, s).Members(ctx, q)
	if !errors.Is(err, index.UnknownSecurity) || !errors.Is(err, index.UncertainBase) {
		t.Fatal(err)
	}
}

func TestCompositionClient(t *testing.T) {
	s, q := fixture(t)
	ctx := context.Background()
	c := guanchao.NewClient()
	d := read(t, s)
	for _, register := range []func(*guanchao.Client) error{d.RegisterMembers, d.RegisterWeights, d.RegisterHistory} {
		if err := register(c); err != nil {
			t.Fatal(err)
		}
	}
	use := guanchao.Selection{Source: "own-index", Method: model.MethodFile}
	if _, err := guanchao.Query(ctx, c, index.MembersEndpoint(), use, q); err != nil {
		t.Fatal(err)
	}
	if _, err := guanchao.Query(ctx, c, index.WeightsEndpoint(), use, q); err != nil {
		t.Fatal(err)
	}
	use.Method = model.MethodCompute
	q.Day = second
	r, err := guanchao.Query(ctx, c, index.HistoryEndpoint(), use, index.HistoryRequest{CompositionRequest: q, WeightDay: first})
	if !errors.Is(err, model.ErrPartial) || r.Meta.Origin != model.OriginDerived || r.Meta.Coverage.Dates.Start != first || r.Meta.Coverage.Dates.End != second {
		t.Fatal(err)
	}
}

func TestVersionedListAndWeight(t *testing.T) {
	s, q := fixture(t)
	ctx := context.Background()
	q.Day = second
	correction := s.Members[1]
	correction.Evidence = evidence("fix", "2025-06-09T12:00:00Z")
	correction.Rows = []index.MemberRow{{Security: raw("000002"), Action: index.Remove}, {Security: raw("000004"), Action: index.Add}}
	s.Members = append([]index.MemberFile{correction}, s.Members...)
	correctedWeight := s.Weights[0]
	correctedWeight.Evidence = correction.Evidence
	correctedWeight.Rows = []index.WeightRow{{Security: raw("000001"), Weight: number("0", model.UnitRatio, "")}}
	s.Weights = append(s.Weights, correctedWeight)
	d := read(t, s)
	for _, tc := range []struct {
		when   string
		member security.ID
		weight string
	}{
		{"2025-06-09T11:59:59Z", "c", "0.1500"}, {"2025-06-09T12:00:00Z", "d", "0"},
	} {
		q.AsOf = instant(tc.when).Time()
		r, err := d.History(ctx, index.HistoryRequest{CompositionRequest: q, WeightDay: first})
		if !errors.Is(err, index.MissingWeight) {
			t.Fatal(err)
		}
		v := r.Records[0].Value
		if v.Positions[1].Member.ID != tc.member || v.Positions[0].Weight.Value.Normalized.Number.String() != tc.weight ||
			v.Applied[1].Changes[0].Action != index.Remove {
			t.Fatal("未按公告时刻选择完整版本")
		}
		v.Applied[1].Changes[0].Action = index.Add
		m, err := d.Members(ctx, q)
		if err != nil || m.Records[0].Value.Applied[1].Changes[0].Action != index.Remove {
			t.Fatal("外部修改破坏文件", err)
		}
	}
	s.Weights[0].Evidence = s.Info.Evidence
	if _, err := decode(t, s); !errors.Is(err, index.ErrInvalidSeries) {
		t.Fatal("权重实测值提前出现", err)
	}
}

func TestIncompleteMemberFile(t *testing.T) {
	s, q := fixture(t)
	ctx := context.Background()
	s.Members[0].Rows = append(s.Members[0].Rows, index.MemberRow{Security: raw("000001")}, index.MemberRow{Security: raw("???")})
	m, err := read(t, s).Members(ctx, q)
	if !errors.Is(err, index.DuplicateSecurity) || !errors.Is(err, index.UnknownSecurity) || len(m.Records[0].Value.Members) != 1 ||
		m.Records[0].Value.Members[0].ID != "b" {
		t.Fatal("重复成员应隔离，未知原码须可定位", err)
	}
	s.Members = s.Members[1:]
	q.Day = second
	m, err = read(t, s).Members(ctx, q)
	if !errors.Is(err, model.ErrNotCovered) || m.Completeness != model.NotCovered {
		t.Fatal("不能用增量冒充完整名单", err)
	}
}

func TestClientSnapshotBoundary(t *testing.T) {
	s, q := fixture(t)
	c := guanchao.NewClient()
	if err := read(t, s).RegisterWeights(c); err != nil {
		t.Fatal(err)
	}
	q.Day = second
	sel := guanchao.Selection{Source: "own-index", Method: model.MethodFile}
	r, err := guanchao.Query(context.Background(), c, index.WeightsEndpoint(), sel, q)
	if r.Completeness != model.NotCovered || !errors.Is(err, index.ErrSnapshotOnly) || !errors.Is(err, model.ErrNotCovered) {
		t.Fatal("快照原因丢失", err)
	}
}

func TestExpiredReplacementDoesNotRestoreOldList(t *testing.T) {
	s, q := fixture(t)
	q.Day = second
	replacement := s.Members[0]
	replacement.Evidence = evidence("replacement", "2025-06-06T16:00:00Z")
	replacement.Window = index.Window{Dates: model.DateRange{Start: "2025-06-07", End: "2025-06-08"}}
	s.Members = append(s.Members[:1], replacement)
	r, err := read(t, s).Members(context.Background(), q)
	if !errors.Is(err, model.ErrNotCovered) || r.Completeness != model.NotCovered || len(r.Records) > 0 {
		t.Fatal("不能复用已被替代的更老名单", err)
	}
}

func TestServerMembershipDoesNotGrantWeights(t *testing.T) {
	series, q := fixture(t)
	d := read(t, series)
	const env = guanchao.Server | guanchao.Scheduled | guanchao.Offline
	c := guanchao.NewClient(guanchao.WithEnvironment(env))
	if err := d.RegisterMembersFor(c, env); err != nil {
		t.Fatal(err)
	}
	if err := d.RegisterWeights(c); err != nil {
		t.Fatal(err)
	}
	if err := d.RegisterHistoryFor(c, guanchao.Server|guanchao.Offline); err != nil {
		t.Fatal(err)
	}
	sel := guanchao.Selection{Source: "own-index", Method: model.MethodFile}
	got, err := guanchao.Query(t.Context(), c, index.MembersEndpoint(), sel, q)
	if err != nil || len(got.Records) != 1 {
		t.Fatal(err, got)
	}
	if err := guanchao.Check(c, index.WeightsEndpoint(), sel, q); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
	sel.Method = model.MethodCompute
	req := index.HistoryRequest{CompositionRequest: q, WeightDay: q.Day}
	if err := guanchao.Check(c, index.HistoryEndpoint(), sel, req); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
	if err := d.RegisterDailyFor(c, env); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
}

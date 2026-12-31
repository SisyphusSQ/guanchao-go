package sector_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/sector"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

const (
	before model.Date = "2025-06-06"
	after  model.Date = "2025-06-09"
	next   model.Date = "2025-06-10"
)

func publication(t string) model.Publication {
	v, err := model.ParseInstant(t)
	if err != nil {
		panic(err)
	}
	return model.Publication{At: &v}
}

var (
	original = publication("2025-05-30T08:00:00Z")
	change   = publication("2025-06-06T09:00:00Z")
	cutoff   = change.At.Time()
)

func stocks(t *testing.T) *security.Directory {
	t.Helper()
	scope := security.Scope{Market: "CN", Venue: "XSHG", Asset: model.AssetStock}
	stock := func(id security.ID, code string, from, to model.Date) security.Entry {
		return security.Entry{ID: id, Instrument: model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: model.AssetStock, Code: code}, Dates: model.DateRange{Start: from, End: to}}
	}
	d, err := security.NewDirectory("demo-symbols", []security.Snapshot{{
		Scope: scope, Dates: model.DateRange{Start: before, End: next}, Published: original, Complete: true,
		Entries: []security.Entry{stock("a", "01", before, "2025-06-08"), stock("a", "09", after, next), stock("b", "02", before, next)},
	}}, scope)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func fixture() sector.Archive {
	enter := sector.Change{Day: before, Published: original}
	move := sector.Change{Day: after, Published: change}
	return sector.Archive{
		Header: sector.Header{
			Key:   sector.Key{Market: "CN", System: "demo", Version: "v1", Kind: sector.Industry},
			Dates: model.DateRange{Start: before, End: after}, Published: original, Scope: "demo stocks", Edition: "one", Complete: true,
		},
		Nodes: []sector.Node{
			{Code: "R", Name: "甲", Level: 1}, {Code: "L", Level: 2, Parent: "R"}, {Code: "X", Name: "乙", Level: 3, Parent: "L"},
			{Code: "Y", Name: "丙", Level: 1},
		},
		Rows: []sector.Assignment{{ID: "a", Code: "X", Enter: enter, Leave: &move}, {ID: "a", Code: "Y", Enter: move}, {ID: "b", Code: "X", Enter: enter}},
	}
}

func read(t *testing.T, files ...sector.Archive) *sector.Directory {
	t.Helper()
	raw, err := json.Marshal(files)
	if err != nil {
		t.Fatal(err)
	}
	d, err := sector.Read("demo-sectors", bytes.NewReader(raw), stocks(t))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func view(t *testing.T, d *sector.Directory, q sector.Query) sector.View {
	t.Helper()
	r, err := d.Members(context.Background(), q)
	if err != nil || len(r.Records) != 1 || r.Completeness != model.Complete {
		t.Fatal(r.Completeness, err)
	}
	return r.Records[0].Value
}

func TestEffectiveAndPublishedBoundaries(t *testing.T) {
	f := fixture()
	f.Rows = append(f.Rows, f.Rows[0])
	d := read(t, f)
	for _, tc := range []struct {
		day         model.Date
		at          time.Time
		code, stock string
		members     int
	}{
		{before, cutoff, "R", "01", 2},
		{after, cutoff.Add(-time.Nanosecond), "R", "09", 2},
		{after, cutoff, "Y", "09", 1},
	} {
		q := sector.Query{Key: f.Key, ID: "a", Day: tc.day, AsOf: tc.at}
		m := view(t, d, q).Members[0]
		if len(m.Paths) != 1 || m.Instrument.Code != tc.stock || m.Paths[0].Nodes[0].Code != tc.code {
			t.Fatal("生效日、证券换码或归属错误")
		}
		p := m.Paths[0]
		if p.Leave != nil && tc.at.Before(cutoff) {
			t.Fatal("提前披露剔除")
		}
		if tc.day == before && (p.Leave == nil || p.Leave.Day != after || len(p.Nodes) != 3 || p.Nodes[1].Name != "" || p.Nodes[2].Parent != "L") {
			t.Fatal("缺名与父级链未保留")
		}
		q.ID, q.Code = "", tc.code
		peers := view(t, d, q).Members
		if len(peers) != tc.members || !reflect.DeepEqual(peers[0], m) {
			t.Fatal("正反查询不一致")
		}
	}
	q := sector.Query{Key: f.Key, Day: after, AsOf: cutoff, Code: "L"}
	if peers := view(t, d, q).Members; len(peers) != 1 || peers[0].ID != "b" {
		t.Fatal("被调出证券仍在上级行业")
	}
}

func TestVersionAndSnapshotHistory(t *testing.T) {
	f := fixture()
	g := fixture()
	g.Key.Version = "v2"
	g.Dates = model.DateRange{Start: next, End: next}
	g.Snapshot = true
	g.Nodes = []sector.Node{{Code: "new", Name: "丙", Level: 1}}
	g.Rows = []sector.Assignment{{ID: "a", Code: "new", Enter: sector.Change{Day: next, Published: change}}}
	d := read(t, g, f)
	ctx := context.Background()
	q := sector.HistoryRequest{Key: f.Key, ID: "a", Days: []model.Date{after, next}, AsOf: cutoff}
	q.Key.Version = ""
	r, err := d.History(ctx, q)
	if err != nil || len(r.Records) != 2 || r.Records[0].Value.Key != f.Key || r.Records[1].Value.Key != g.Key ||
		r.Records[0].Value.Members[0].Paths[0].Nodes[0].Code != "Y" || r.Records[1].Value.Members[0].Paths[0].Nodes[0].Code != "new" {
		t.Fatal(err)
	}
	q.Key = g.Key
	r, err = d.History(ctx, q)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, sector.ErrSnapshotOnly) || len(r.Records) != 1 || r.Failures[0].Coverage.Dates.Start != after {
		t.Fatal(err)
	}
	q.Days = []model.Date{before}
	r, err = d.History(ctx, q)
	if !errors.Is(err, model.ErrNotCovered) || !errors.Is(err, sector.ErrSnapshotOnly) || len(r.Records) != 0 {
		t.Fatal(err)
	}
	q.Days = []model.Date{next, next}
	if _, err = d.History(ctx, q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
}

func TestConceptAndRegion(t *testing.T) {
	for _, kind := range []sector.Kind{sector.Concept, sector.Region} {
		f := fixture()
		f.Key.Kind = kind
		f.Rows = []sector.Assignment{f.Rows[0], {ID: "a", Code: "Y", Enter: f.Rows[0].Enter}, f.Rows[0]}
		q := sector.Query{Key: f.Key, Day: before, AsOf: cutoff, ID: "a"}
		d := read(t, f)
		if members := view(t, d, q).Members; len(members) != 1 || len(members[0].Paths) != 2 {
			t.Fatal("多标签丢失或成员重复")
		}
		for _, code := range []string{"R", "Y"} {
			q.ID, q.Code = "", code
			if members := view(t, d, q).Members; len(members) != 1 || members[0].ID != "a" || len(members[0].Paths) != 1 {
				t.Fatal(code)
			}
		}
		dup := f.Rows[0]
		dup.Enter.Published = change
		f.Rows = append(f.Rows, dup)
		q.ID, q.Code = "a", ""
		r, err := read(t, f).Members(context.Background(), q)
		if !errors.Is(err, sector.Conflict) || len(r.Records[0].Value.Members[0].Paths) != 1 || r.Records[0].Value.Members[0].Paths[0].Nodes[0].Code != "Y" {
			t.Fatal("非互斥类别仅隔离冲突项", err)
		}
	}
}

func TestConflictsAndMissing(t *testing.T) {
	f := fixture()
	f.Complete = false
	f.Rows[0].Leave = nil
	f.Rows = append(f.Rows, sector.Assignment{ID: "c", Code: "Y", Enter: f.Rows[0].Enter})
	ctx := context.Background()
	q := sector.Query{Key: f.Key, Day: after, Code: "Y", AsOf: cutoff}
	r, err := read(t, f).Members(ctx, q)
	for _, target := range []error{model.ErrPartial, sector.Incomplete, sector.Conflict, sector.UnknownSecurity} {
		if !errors.Is(err, target) {
			t.Fatalf("未定位 %v: %v", target, err)
		}
	}
	if len(r.Records[0].Value.Members) != 0 {
		t.Fatal("按目标板块筛选掩盖了行业冲突")
	}
	q.Code = "unlisted"
	if _, err := read(t, f).Members(ctx, q); !errors.Is(err, sector.UnknownClass) || !errors.Is(err, model.ErrNotCovered) {
		t.Fatal(err)
	}
	q.ID, q.Code = "b", ""
	f.Rows[2].Code = "unknown"
	r, err = read(t, f).Members(ctx, q)
	v := r.Records[0].Value
	if !errors.Is(err, sector.UnknownClass) || len(v.Members) > 0 || v.Issues[1].Code != "unknown" || v.Issues[1].Row != 3 {
		t.Fatal(err)
	}
	f = fixture()
	f.Rows[0].Leave.Published = model.Publication{Day: before, Zone: "Asia/Shanghai"}
	q.ID = "a"
	r, err = read(t, f).Members(ctx, q)
	if !errors.Is(err, model.ErrTimeUncertain) || !errors.Is(err, sector.Uncertain) || len(r.Records[0].Value.Members) > 0 {
		t.Fatal(err)
	}
}

func TestRevisionAndAmbiguity(t *testing.T) {
	f, g := fixture(), fixture()
	g.Edition, g.Published = "two", change
	g.Nodes[0].Name = "修订甲"
	d := read(t, g, f)
	ctx := context.Background()
	q := sector.Query{Key: f.Key, Day: before, AsOf: cutoff.Add(-time.Nanosecond), ID: "a"}
	v := view(t, d, q)
	if v.Nodes[0].Name != "甲" || v.Edition != "one" {
		t.Fatal("未来文件污染历史名称")
	}
	q.AsOf = cutoff
	v = view(t, d, q)
	if v.Edition != "two" || v.Nodes[0].Name != "修订甲" {
		t.Fatal("未选择已知修订")
	}
	v.Nodes[0].Name = "外部变更"
	*v.Published.At = model.Instant{}
	*v.Members[0].Paths[0].Leave.Published.At = model.Instant{}
	if got := view(t, d, q); got.Nodes[0].Name != "修订甲" || got.Members[0].Paths[0].Leave == nil {
		t.Fatal("返回值与内部档案共享")
	}
	q.AsOf = original.At.Time().Add(-time.Second)
	if _, err := d.Members(ctx, q); !errors.Is(err, sector.ErrNotPublished) {
		t.Fatal(err)
	}
	q.AsOf = cutoff
	g.Published = original
	if _, err := read(t, f, g).Members(ctx, q); !errors.Is(err, model.ErrVersionConflict) {
		t.Fatal("同刻矛盾版本", err)
	}
	g.Key.Version = "parallel"
	q.Key.Version = ""
	if _, err := read(t, f, g).Members(ctx, q); !errors.Is(err, model.ErrVersionConflict) {
		t.Fatal("不可隐式跨版本", err)
	}
}

func TestArchiveInput(t *testing.T) {
	f := fixture()
	raw, err := json.Marshal([]sector.Archive{f})
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range [][]byte{
		bytes.Replace(raw, []byte(`"Level":1`), []byte(`"Level":1,"\u006cevel":2`), 1),
		bytes.Replace(raw, []byte(`"Level":1`), []byte(`"NoLevel":1`), 1),
		append(raw, '{', '}'),
	} {
		if _, err = sector.Read("demo", bytes.NewReader(invalid), stocks(t)); !errors.Is(err, model.ErrParse) {
			t.Fatal(err)
		}
	}
	for _, edit := range []func(*sector.Archive){
		func(f *sector.Archive) { f.Nodes[2].Parent = "unknown" },
		func(f *sector.Archive) { f.Nodes[1].Parent = f.Nodes[1].Code },
		func(f *sector.Archive) { f.Snapshot = true },
		func(f *sector.Archive) { f.Rows[0].Leave.Day = before },
		func(f *sector.Archive) { f.Key.Version = "" },
	} {
		g := fixture()
		edit(&g)
		invalid, err := json.Marshal([]sector.Archive{g})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := sector.Read("demo", bytes.NewReader(invalid), stocks(t)); !errors.Is(err, sector.ErrInvalidArchive) {
			t.Fatal(err)
		}
	}
}

func TestSectorClient(t *testing.T) {
	f := fixture()
	d := read(t, f)
	ctx := context.Background()
	c := guanchao.NewClient()
	if err := d.RegisterMembers(c); err != nil {
		t.Fatal(err)
	}
	if err := d.RegisterHistory(c); err != nil {
		t.Fatal(err)
	}
	sel := guanchao.Selection{Source: "demo-sectors", Method: model.MethodFile}
	q := sector.Query{Key: f.Key, Day: after, Code: "R", AsOf: cutoff}
	r, err := guanchao.Query(ctx, c, sector.MembersEndpoint(), sel, q)
	if err != nil || r.Records[0].Value.Members[0].ID != "b" {
		t.Fatal(err)
	}
	h := sector.HistoryRequest{Key: f.Key, ID: "a", Days: []model.Date{after, next}, AsOf: cutoff}
	r, err = guanchao.Query(ctx, c, sector.HistoryEndpoint(), sel, h)
	if !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || r.Failures[0].Coverage.Dates.Start != next {
		t.Fatal(err)
	}
	q.Code = "missing"
	r, err = guanchao.Query(ctx, c, sector.MembersEndpoint(), sel, q)
	if !errors.Is(err, sector.UnknownClass) || r.Completeness != model.NotCovered {
		t.Fatal(err)
	}
	stop, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := d.Members(stop, q); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestMissingListAndUncertainReceipt(t *testing.T) {
	ctx := context.Background()
	f := fixture()
	f.Rows = nil
	archive, err := json.Marshal([]sector.Archive{f})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = sector.Read("demo", bytes.NewReader(archive), stocks(t)); !errors.Is(err, sector.ErrInvalidArchive) {
		t.Fatal("缺少归属表", err)
	}
	f.Rows = []sector.Assignment{}
	q := sector.Query{Key: f.Key, Day: after, AsOf: cutoff}
	if len(view(t, read(t, f), q).Members) != 0 {
		t.Fatal("明确空表")
	}
	f.Rows = []sector.Assignment{{ID: "a", Code: "Y", Enter: sector.Change{Day: after, Published: model.Publication{Day: before, Zone: "Asia/Shanghai"}}}}
	r, err := read(t, f).Members(ctx, q)
	if !errors.Is(err, sector.Uncertain) || len(r.Records[0].Value.Members) != 0 {
		t.Fatal(err)
	}
	if i := r.Records[0].Value.Issues[0]; i.Row != 1 || i.Code != "" || i.ID != "" {
		t.Fatal("诊断泄露尚不能确认的归属")
	}
}

func TestServerSectorHistoryNeedsSeparatePermission(t *testing.T) {
	f := fixture()
	d := read(t, f)
	const env = guanchao.Server | guanchao.Scheduled
	c := guanchao.NewClient(guanchao.WithEnvironment(env))
	if err := d.RegisterMembersFor(c, env); err != nil {
		t.Fatal(err)
	}
	if err := d.RegisterHistory(c); err != nil {
		t.Fatal(err)
	}
	sel := guanchao.Selection{Source: "demo-sectors", Method: model.MethodFile}
	req := sector.Query{Key: f.Key, Day: after, Code: "R", AsOf: cutoff}
	r, err := guanchao.Query(t.Context(), c, sector.MembersEndpoint(), sel, req)
	if err != nil || len(r.Records) != 1 {
		t.Fatal(r, err)
	}
	h := sector.HistoryRequest{Key: f.Key, ID: "a", Days: []model.Date{after}, AsOf: cutoff}
	if err := guanchao.Check(c, sector.HistoryEndpoint(), sel, h); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
}

package pcf_test

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/pcf"
)

func fixtureFile(f pcf.Format, path, version, body string) pcf.ArchiveFile {
	q := query(f, body)
	at, _ := model.ParseInstant("2026-01-12T07:30:00+08:00")
	got, _ := model.ParseInstant("2026-01-12T07:31:00+08:00")
	e := pcf.Edition{Version: version, Published: model.Publication{At: &at}, Collected: got, SHA256: sha256.Sum256([]byte(body))}
	return pcf.ArchiveFile{ETF: q.ETF, Day: q.Day, Format: f, SZRoot: q.SZRoot, Path: path, Edition: e, Bytes: int64(len(body))}
}

func historyRequest(f pcf.ArchiveFile) pcf.HistoryQuery {
	return pcf.HistoryQuery{ETF: f.ETF, Days: []model.Date{f.Day}, AsOf: f.Collected.Time()}
}

func TestArchiveVisibility(t *testing.T) {
	first := fixtureFile(pcf.SSEDefinitionXML, "private/a", "sender-7", definition)
	changed := strings.NewReplacer("00000007", "00000008", "-12.50", "-10.25").Replace(definition)
	next := fixtureFile(first.Format, "private/b", "sender-8", changed)
	next.Replaces = first.Version
	released, _ := model.ParseInstant("2026-01-12T08:45:00+08:00")
	next.Published.At = &released
	next.Collected, _ = model.ParseInstant("2026-01-12T08:55:00+08:00")
	files := fstest.MapFS{first.Path: {Data: []byte(definition)}, next.Path: {Data: []byte(changed)}}
	a, err := pcf.NewArchive("personal", files, []pcf.ArchiveFile{next, first})
	if err != nil {
		t.Fatal(err)
	}
	q := historyRequest(first)
	released = first.Collected // 构建者修改原始指针，不能改写历史。
	r, err := a.Lookup(t.Context(), q)
	if err != nil || len(r.Records) != 1 || r.Records[0].Value.Version != first.Version || r.Records[0].Value.Header["Version"] != "00000007" {
		t.Fatal(err, r)
	}
	q.AsOf = next.Collected.Time().Add(-time.Second)
	if got, e := a.Lookup(t.Context(), q); !errors.Is(e, pcf.ErrNotReceived) || len(got.Records) != 0 {
		t.Fatal(got, e)
	}
	q.AsOf = next.Collected.Time()
	c := guanchao.NewClient(guanchao.WithEnvironment(guanchao.Server | guanchao.Scheduled))
	if err := a.RegisterFor(c, guanchao.Server|guanchao.Scheduled); err != nil {
		t.Fatal(err)
	}
	r, err = guanchao.Query(t.Context(), c, pcf.HistoryEndpoint(), guanchao.Selection{Source: "personal", Method: model.MethodFile}, q)
	if err != nil || len(r.Records) != 1 || *r.Records[0].Meta.Collected != next.Collected {
		t.Fatal(r, err)
	}
	v := r.Records[0].Value
	if v.Replaces != first.Version || v.Header["Version"] != "00000008" || v.EstimatedCash.Number.String() != "-10.25" || v.Components[0].Rule != pcf.Forbidden || v.Components[1].Rule != pcf.Allowed {
		t.Fatal(v.Version)
	}
	encoded, err := json.Marshal(v)
	if err != nil || strings.Contains(string(encoded), "private/") || strings.Contains(string(encoded), "secret-") {
		t.Fatal("档案结果编码或权限错误", err)
	}
	*v.Published.At = first.Collected
	delete(files, next.Path)
	if got, e := a.Lookup(t.Context(), q); !errors.Is(e, model.ErrNotCovered) || len(got.Records) != 0 {
		t.Fatal("不应退回第一版", e)
	}
	files[next.Path] = &fstest.MapFile{Data: []byte(definition)}
	if _, e := a.Lookup(t.Context(), q); !errors.Is(e, guanchao.ErrSnapshotChanged) {
		t.Fatal(e)
	}
	files[next.Path] = &fstest.MapFile{Data: []byte(changed[:11])}
	if _, e := a.Lookup(t.Context(), q); !errors.Is(e, guanchao.ErrTruncated) {
		t.Fatal(e)
	}
}

func TestArchiveDatesAndRules(t *testing.T) {
	f := fixtureFile(pcf.SZSE10, "local.xml", "original", szXML)
	files := fstest.MapFS{f.Path: {Data: []byte(szXML)}}
	wrong := f
	wrong.Day = "2026-01-13"
	a, err := pcf.NewArchive("forms", files, []pcf.ArchiveFile{f, wrong})
	if err != nil {
		t.Fatal(err)
	}
	q := historyRequest(f)
	q.AsOf = q.AsOf.Add(5 * 24 * time.Hour)
	q.Days = append(q.Days, wrong.Day, "2026-01-14")
	r, e := a.Lookup(t.Context(), q)
	if !errors.Is(e, model.ErrPartial) || !errors.Is(e, model.ErrNotCovered) || !errors.Is(e, model.ErrData) || len(r.Records) != 1 || len(r.Failures) != 2 || r.Failures[0].Coverage.Dates.Start != wrong.Day {
		t.Fatal(e, r)
	}
	b := r.Records[0].Value
	v := b.Components[2]
	if b.Previous.Day != "2026-01-08" || b.CreationRedemptionUnit.Number.String() != "200000.00" || !v.Virtual || v.Rule != pcf.Required || v.CreationCash.Number.String() != "301.5800" || v.RedemptionCash.Number.Sign() != 0 {
		t.Fatal("深市清单日或现金字段错误")
	}
	f.Published = model.Publication{Day: f.Day, Zone: "Asia/Shanghai"}
	a, err = pcf.NewArchive("forms", files, []pcf.ArchiveFile{f})
	if err != nil {
		t.Fatal(err)
	}
	q = historyRequest(f)
	if _, e = a.Lookup(t.Context(), q); !errors.Is(e, model.ErrTimeUncertain) {
		t.Fatal(e)
	}
	q.AsOf = q.AsOf.Add(24 * time.Hour)
	if _, e = a.Lookup(t.Context(), q); e != nil {
		t.Fatal(e)
	}
	f.Published.Zone = ""
	if _, e = pcf.NewArchive("forms", files, []pcf.ArchiveFile{f}); e == nil {
		t.Fatal("缺披露时区")
	}
}

type guardedFS struct {
	fs.FS
	opens  int
	denial error
}

func (g *guardedFS) Open(name string) (fs.File, error) {
	g.opens++
	if g.opens == 2 {
		return nil, &fs.PathError{Op: "open", Path: "private/restricted", Err: g.denial}
	}
	return g.FS.Open(name)
}

func TestArchiveStopAndConflict(t *testing.T) {
	f := fixtureFile(pcf.SSE21, "file", "v1", sh21)
	batch := []pcf.ArchiveFile{f, f, f}
	batch[1].Day, batch[2].Day = "2026-01-13", "2026-01-15"
	q := historyRequest(f)
	q.Days = append(q.Days, batch[1].Day, batch[2].Day)
	q.AsOf = q.AsOf.Add(5 * 24 * time.Hour)
	files := fstest.MapFS{f.Path: {Data: []byte(sh21)}}
	for _, d := range []error{fs.ErrPermission, model.ErrRateLimited, model.ErrQuota} {
		store := &guardedFS{FS: files, denial: d}
		a, err := pcf.NewArchive("own", store, batch)
		if err != nil {
			t.Fatal(err)
		}
		r, e := a.Lookup(t.Context(), q)
		if !errors.Is(e, d) || !errors.Is(e, model.ErrPartial) || store.opens != 2 || len(r.Records) != 1 || len(r.Failures) != 1 || r.Failures[0].Coverage.Dates.End != batch[2].Day || strings.Contains(e.Error(), "restricted") {
			t.Fatal(e, store.opens)
		}
	}
	conflicting := f
	conflicting.Version = "alternate"
	a, err := pcf.NewArchive("own", files, []pcf.ArchiveFile{f, conflicting})
	if err != nil {
		t.Fatal(err)
	}
	if _, e := a.Lookup(t.Context(), historyRequest(f)); !errors.Is(e, model.ErrVersionConflict) {
		t.Fatal(e)
	}
	if _, err := pcf.NewArchive("s14", files, batch); err == nil {
		t.Fatal("冒用登记来源")
	}
}

func TestAuthorizedFileEnvironment(t *testing.T) {
	c := guanchao.NewClient(guanchao.WithEnvironment(guanchao.Server))
	if err := pcf.RegisterFor(c, "own", guanchao.Server); err != nil {
		t.Fatal(err)
	}
	if err := pcf.RegisterFor(c, pcf.SSESource, guanchao.Server); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal("自备文件冒用了交易所", err)
	}
	got, e := guanchao.Query(t.Context(), c, pcf.Endpoint(), guanchao.Selection{Source: "own", Method: model.MethodFile}, query(pcf.SSE21, sh21))
	if e != nil || len(got.Records) != 1 {
		t.Fatal(e)
	}
}

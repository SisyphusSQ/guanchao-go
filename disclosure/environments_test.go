package disclosure_test

import (
	"errors"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/disclosure"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestSeparateArchiveEnvironments(t *testing.T) {
	hint := archive("hints", entry("hints", "A"))
	hint.Kind = disclosure.Hint
	idx := open(t, hint, archive("issuer", entry("issuer", "A"), entry("issuer", "B")))
	const env = gc.Server | gc.Scheduled | gc.Offline
	ctx := t.Context()
	for _, ep := range []*gc.Endpoint[disclosure.Query, disclosure.Item]{disclosure.NoticeEndpoint(), disclosure.HintEndpoint()} {
		if err := gc.Check(client(t, idx, gc.WithEnvironment(env)), ep, selection, query); !errors.Is(err, model.ErrUnsupported) {
			t.Fatal(err)
		}
	}
	for _, forNotices := range []bool{true, false} {
		c := gc.NewClient(gc.WithEnvironment(env))
		register, other := idx.RegisterNoticesFor, idx.RegisterHintsFor
		ep, denied, count := disclosure.NoticeEndpoint(), disclosure.HintEndpoint(), 2
		if !forNotices {
			register, other = other, register
			ep, denied, count = denied, ep, 1
		}
		if err := register(c, env); err != nil {
			t.Fatal(err)
		}
		if err := other(c, gc.Server|gc.Scheduled); err != nil {
			t.Fatal(err)
		}
		if _, err := gc.Query(ctx, c, denied, selection, query); !errors.Is(err, model.ErrUnsupported) {
			t.Fatal("缺少离线许可", err)
		}
		r, err := gc.Query(ctx, c, ep, selection, query)
		if err != nil || len(r.Records) != count || r.Meta.Method != model.MethodFile {
			t.Fatal(r, err)
		}
	}
}

func TestSecurityCoverageForChanges(t *testing.T) {
	idx := stockIndex(t, false)
	q := query
	q.Dates = model.DateRange{Start: "2025-06-02", End: "2025-06-02"}
	c := gc.NewClient(gc.WithEnvironment(gc.Server | gc.Scheduled))
	if err := idx.RegisterNoticesFor(c, gc.Server|gc.Scheduled); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	for _, missing := range []bool{false, true} {
		if missing {
			q.Security = "unknown"
		}
		r, err := gc.Query(ctx, c, disclosure.NoticeEndpoint(), selection, q)
		page, e := idx.Changes(ctx, q, disclosure.Checkpoint{})
		_, cursorErr := page.Checkpoint.MarshalBinary()
		if missing {
			if r.Empty() || !errors.Is(err, model.ErrCodeNotFound) || !errors.Is(e, model.ErrCodeNotFound) || cursorErr == nil {
				t.Fatal(r, err, e, cursorErr)
			}
		} else if !r.Empty() || err != nil || !page.Result.Empty() || e != nil || cursorErr != nil {
			t.Fatal(r, err, e, cursorErr)
		}
	}
}

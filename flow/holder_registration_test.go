package flow_test

import (
	"context"
	"errors"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestHolderRegistrationByEnvironment(t *testing.T) {
	cq, c1, c0 := holderReports(t, flow.HolderCounts)
	pq, p1, p0 := holderReports(t, flow.MajorHolders)
	pq.ID.Venue, p1.ID.Venue, p0.ID.Venue = model.VenueXSHG, model.VenueXSHG, model.VenueXSHG
	s, err := flow.NewHolderSource(holderSelection.Source, 1, c1, c0, p1, p0)
	if err != nil {
		t.Fatal(err)
	}
	env := gc.Server | gc.Scheduled
	client := func() *gc.Client { return gc.NewClient(gc.WithEnvironment(env)) }
	// 旧组合注册限本机。即使相同资料提供两项，也不可把其中一项的授权套给另一项。
	old := client()
	if err := s.Register(old); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name        string
		q, other    flow.HolderQuery
		register    func(*gc.Client, gc.Environment) error
		read, cross func(context.Context, *gc.Client, gc.Selection, flow.HolderQuery) (flow.HolderReport, error)
	}{
		{"counts", cq, pq, s.RegisterCountsFor, flow.QueryHolderCounts, flow.QueryHolderPositions},
		{"positions", pq, cq, s.RegisterPositionsFor, flow.QueryHolderPositions, flow.QueryHolderCounts},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.read(t.Context(), old, holderSelection, tc.q); !errors.Is(err, model.ErrUnsupported) {
				t.Fatal(err)
			}
			c := client()
			if err := tc.register(c, gc.Server); err != nil {
				t.Fatal(err)
			}
			if _, err := tc.read(t.Context(), c, holderSelection, tc.q); !errors.Is(err, model.ErrUnsupported) {
				t.Fatal("缺少定时用途", err)
			}
			c = client()
			if err := tc.register(c, env); err != nil {
				t.Fatal(err)
			}
			if _, err := tc.cross(t.Context(), c, holderSelection, tc.other); !errors.Is(err, model.ErrUnsupported) {
				t.Fatal("跨端点越权", err)
			}
			wrongVenue := tc.q
			wrongVenue.ID.Venue = tc.other.ID.Venue
			if _, err := tc.read(t.Context(), c, holderSelection, wrongVenue); !errors.Is(err, model.ErrUnsupported) {
				t.Fatal("跨场所越权", err)
			}
			got, err := tc.read(t.Context(), c, holderSelection, tc.q)
			if err != nil || got.Current.Selected == nil || got.Previous.Selected == nil {
				t.Fatal("未返回两个期间", err)
			}
		})
	}
	c := client()
	if err := s.RegisterPositionsFor(c, env); err != nil {
		t.Fatal(err)
	}
	if err := s.Register(c); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal("组合注册遇重复端点", err)
	}
	if err := s.RegisterCountsFor(c, env); err != nil {
		t.Fatal("组合注册失败不应残留户数声明", err)
	}
}

func TestHolderRegistrationWithoutTable(t *testing.T) {
	_, count, _ := holderReports(t, flow.HolderCounts)
	_, positions, _ := holderReports(t, flow.InstitutionHoldings)
	for _, one := range []flow.HolderEdition{count, positions} {
		s, err := flow.NewHolderSource(holderSelection.Source, 1, one)
		if err != nil {
			t.Fatal(err)
		}
		absent := s.RegisterCountsFor
		if one.Table == flow.HolderCounts {
			absent = s.RegisterPositionsFor
		}
		c := gc.NewClient()
		if err := absent(c, gc.Local); !errors.Is(err, model.ErrUnsupported) || len(c.Capabilities(holderSelection.Source)) != 0 {
			t.Fatal("未收录的表", err)
		}
		if err := s.Register(c); err != nil {
			t.Fatal(err)
		}
	}
}

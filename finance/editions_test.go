package finance_test

import (
	"errors"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/finance"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestReportEditions(t *testing.T) {
	first := finance.Edition{Stage: finance.Formal, Issuer: "A", Report: report(), Tables: []finance.Kind{finance.IncomeStatement},
		Notice:    content.Origin{ID: content.ID{Namespace: "exchange", Value: "12", Version: "1"}, Publisher: "A", Published: exact("2024-04-08T18:30:00+08:00")},
		Collected: exact("2024-07-07T00:10:00+08:00").At}
	change := first
	change.Notice.ID.Value = "17"
	change.Notice.Published = model.Publication{Day: "2024-05-10", Zone: "Asia/Shanghai"}
	change.Effective = model.Publication{Day: "2024-03-31", Zone: "Asia/Shanghai"}
	change.Replaces = first.Notice.ID
	change.Tables = []finance.Kind{finance.BalanceSheet, finance.IncomeStatement, finance.CashFlowStatement}
	q := finance.EditionQuery{Issuer: first.Issuer, Report: report(), AsOf: instant("2024-04-08T18:30:00+08:00").Time()}
	other := change
	other.Issuer = "B"
	other.Report.Scope = finance.Parent
	rows := []finance.Edition{change, other, first}
	query := func(rows ...finance.Edition) (model.Result[finance.Edition], error) {
		return finance.EditionHistory(t.Context(), "exchange", rows, q)
	}
	old, err := query(rows...)
	if err != nil || len(old.Records) != 1 || old.Records[0].Value.Notice.ID != first.Notice.ID {
		t.Fatal(old, err)
	}
	if _, err := old.Records[0].Value.Filing(finance.CashFlowStatement); !errors.Is(err, finance.ErrMissingStatement) {
		t.Fatal(err)
	}
	old.Records[0].Value.Tables[0] = finance.BalanceSheet
	q.AsOf = instant("2024-05-10T16:00:00+08:00").Time()
	if r, err := query(rows...); !errors.Is(err, model.ErrTimeUncertain) || len(r.Records) != 0 {
		t.Fatal(r, err)
	}
	q.AsOf = instant("2024-05-11T00:00:00+08:00").Time()
	r, err := query(rows...)
	if err != nil || len(r.Records) != 2 || r.Records[0].Value.Tables[0] != finance.IncomeStatement || r.Records[1].Value.Effective.Day != "2024-03-31" {
		t.Fatal(r, err)
	}
	for _, kind := range change.Tables {
		f, err := r.Records[1].Value.Filing(kind)
		if err != nil || f.Version != change.Notice.ID.Key() || f.Replaces != first.Notice.ID.Key() || !f.Published.SameEvidence(change.Notice.Published) || len(f.Collected) != 0 {
			t.Fatal(f, err)
		}
	}
	if r, err := query(change); !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || r.Failures[0].Object != "predecessor" {
		t.Fatal(r, err)
	}
	branch := change
	branch.Notice.ID.Value = "23"
	branch.Notice.Published = exact("2024-05-11T00:00:00+08:00")
	if _, err := query(first, change, branch); !errors.Is(err, finance.ErrFilingConflict) {
		t.Fatal(err)
	}
	for _, s := range []finance.Stage{finance.Guidance, finance.Flash} {
		first.Stage = s
		if _, err := query(first); !errors.Is(err, model.ErrData) {
			t.Fatal(err)
		}
	}
}

func TestReportRetrievalCutoff(t *testing.T) {
	row := finance.Edition{Stage: finance.Formal, Issuer: "A", Report: report(), Tables: []finance.Kind{finance.IncomeStatement},
		Notice:    content.Origin{ID: content.ID{Namespace: "exchange", Value: "12", Version: "1"}, Publisher: "A", Published: exact("2024-04-08T18:30:00+08:00")},
		Collected: exact("2024-07-07T00:10:00+08:00").At}
	q := finance.EditionQuery{Issuer: row.Issuer, Report: report(), AsOf: instant("2024-04-09T09:20:00+08:00").Time()}
	r, err := finance.EditionHistory(t.Context(), "exchange", []finance.Edition{row}, q)
	if err != nil || len(r.Records) != 1 || r.Records[0].Value.Collected != nil || r.Records[0].Meta.Collected != nil {
		t.Error("leaked retrieval")
	}
	older := row
	older.Collected = exact("2024-04-09T09:19:00+08:00").At
	r, err = finance.EditionHistory(t.Context(), "exchange", []finance.Edition{row, older}, q)
	if err != nil || len(r.Records) != 1 || r.Records[0].Meta.Collected == nil {
		t.Error("retrieval treated as conflict", err)
	}
}

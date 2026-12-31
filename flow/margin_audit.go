package flow

import (
	"cmp"
	"errors"
	"maps"
	"slices"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func (m *MarginMarket) reconcile() error {
	byScope := make(map[MarginScope][]MarginRow)
	for _, r := range m.Details.Result.Records {
		s := r.Value.Raw.Scope
		byScope[s] = append(byScope[s], r.Value)
	}
	official := make(map[MarginScope]*MarginRow)
	for _, r := range m.Official.Result.Records {
		s := r.Value.Raw.Scope
		official[s] = &r.Value
		if _, ok := byScope[s]; !ok {
			byScope[s] = nil
		}
	}
	keys := slices.SortedFunc(maps.Keys(byScope), func(a, b MarginScope) int {
		return cmp.Or(cmp.Compare(a.Code, b.Code), cmp.Compare(a.Currency, b.Currency))
	})
	var issues []error
	for _, s := range keys {
		a := MarginAudit{Scope: s, Official: official[s]}
		rows := byScope[s]
		if a.Official == nil || len(rows) == 0 {
			issues = append(issues, ErrMarginScope)
		}
		if err := a.compare(rows, m.Completeness == model.Complete); err != nil {
			issues = append(issues, model.NewError(model.ErrData, err))
		}
		m.Audits = append(m.Audits, a)
	}
	return errors.Join(issues...)
}

func (a *MarginAudit) compare(rows []MarginRow, complete bool) error {
	var active, removed []MarginRow
	for _, r := range rows {
		id := *r.Raw.ID
		if r.Raw.Membership == MarginActive || r.Raw.Membership == MarginRemoved {
			if len(active)+len(removed) == 0 {
				a.DetailBalanceScope = r.Raw.BalanceScope
			} else if a.DetailBalanceScope != r.Raw.BalanceScope {
				a.DetailBalanceScope = ""
			}
		}
		if r.Raw.Backfill {
			a.Backfilled = append(a.Backfilled, id)
		}
		switch r.Raw.Membership {
		case MarginActive:
			a.Active = append(a.Active, id)
			active = append(active, r)
		case MarginRemoved:
			a.Removed = append(a.Removed, id)
			removed = append(removed, r)
		case MarginExcluded:
			a.Excluded = append(a.Excluded, id)
		default:
			a.Unknown = append(a.Unknown, id)
		}
	}
	complete = complete && a.Official != nil && len(a.Unknown) == 0 && len(a.Excluded) == 0 && len(a.Official.Raw.OmittedAssets) == 0
	balances := active
	if a.DetailBalanceScope == IncludingRemoved {
		balances = append(slices.Clone(active), removed...)
	}
	for _, f := range marginFields {
		participants := active
		if f.balance() {
			participants = balances
		}
		var reported *model.Conversion
		if a.Official != nil {
			if v, ok := a.Official.Values[f]; ok {
				reported = &v
			}
		}
		applicable := []model.Unit{model.UnitCurrency}
		if f.quantity() {
			units := make(map[model.Unit]bool)
			for _, r := range participants {
				units[marginUnit(*r.Raw.ID)] = true
			}
			applicable = slices.Sorted(maps.Keys(units))
			if reported != nil && !units[reported.Normalized.Unit] {
				applicable = append(applicable, reported.Normalized.Unit)
			}
		}
		for _, u := range applicable {
			c := MarginComparison{Field: f, Unit: u}
			if reported != nil && reported.Normalized.Unit == u {
				c.Reported = reported
			}
			for _, r := range participants {
				if f.quantity() && marginUnit(*r.Raw.ID) != u {
					continue
				}
				n := r.Values[f].Normalized.Number
				if n != nil {
					c.Participating++
				}
				if err := c.Detail.add(n); err != nil {
					return err
				}
			}
			if actual := number(c.Reported); actual != nil && c.Detail.Known != nil {
				diff, err := actual.Sub(*c.Detail.Known)
				if err != nil {
					return err
				}
				c.Difference = &diff
				// 总表可能含已调出证券的未结存量。余量口径与流量口径分别判断。
				sameBalanceScope := a.DetailBalanceScope != "" && a.DetailBalanceScope == a.Official.Raw.BalanceScope
				c.Comparable = complete && c.Detail.Missing == 0 && len(applicable) == 1 && (!f.balance() || sameBalanceScope)
			}
			a.Comparisons = append(a.Comparisons, c)
		}
	}
	return nil
}

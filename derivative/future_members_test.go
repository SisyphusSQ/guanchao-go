package derivative_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/derivative"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const memberHeader = "类别,名次,会员代码,会员简称,数量,增减,披露数\n"

const memberRows = `成交,2,002,乙,90,-3,
成交,1,001,甲,100,2,
成交,明细合计,,,190,-1,2
持买,1,002,乙,30,0,
持买,2,003,丙,30,--,
持买,全组合计,,,500,6,2
持卖,1,003,丙,49,-1,1
持卖,合计,,,49,-1,
`

func rankingFile(venue model.Venue, s derivative.RankingScope, rows string) derivative.FutureFile {
	f := futureFile(venue, memberHeader+rows)
	f.PriceUnit = ""
	f.VolumeBasis = derivative.DoubleSided
	f.Ranking = &s
	return f
}

func TestFutureMembersByScope(t *testing.T) {
	ctx := context.Background()
	c := fixture(model.VenueSHFE, "T2409", "2024-09")
	data := derivative.Data{Contracts: []derivative.Contract{c}, Rules: []derivative.Rule{terms(c)}}
	s := derivative.RankingScope{Level: derivative.ByContract, Code: c.ID.Code, Month: c.Month, Group: "期货公司会员"}
	group := derivative.RankingScope{Level: derivative.ByProduct, Group: "非期货公司会员"}
	series := derivative.RankingScope{Level: derivative.BySeries, Series: "披露组09", Group: "期货公司会员"}
	full := rankingFile(c.ID.Venue, s, memberRows)
	summary := rankingFile(c.ID.Venue, group, "成交,全组合计,,,2000,+65,\n持买,全组合计,,,703,-1,\n持卖,全组合计,,,700,-4,")
	one := rankingFile(c.ID.Venue, series, "持买,1,0001,甲,100,,3\n持买,3,0002,乙,50,1,\n持买,明细合计,,,240,6,")
	b := book(t, data, full, summary, one)
	full.Ranking.Group = "改写输入"
	client := guanchao.NewClient()
	if err := b.RegisterMembers(client); err != nil {
		t.Fatal(err)
	}
	q := derivative.MembersQuery{FutureDay: full.FutureDay, Scope: s, AsOf: instant(t, "2024-06-18T09:00:00+08:00").Time()}
	got, err := guanchao.Query(ctx, client, derivative.FutureMembersEndpoint(), futuresSource, q)
	if err != nil || len(got.Records) != 3 {
		t.Fatal(got, err)
	}
	trade, long, short := got.Records[0].Value, got.Records[1].Value, got.Records[2].Value
	if trade.Spec.Key != c.Key || trade.Metric != derivative.Traded || trade.Members[0].Code != "001" || *trade.ReportedCount != 2 ||
		trade.Members[1].Quantity.Unit != model.UnitLot || trade.Total.Quantity.Number.String() != "190" || trade.Total.Change.Number.String() != "-1" ||
		long.Metric != derivative.Long || long.Members[0].Code != "002" || long.Members[1].Change.Missing != model.MissingPlaceholder ||
		long.Total.Quantity.Number.String() != "500" || short.Metric != derivative.Short || short.Members[0].Code != "003" || trade.VolumeBasis != derivative.DoubleSided {
		t.Fatal(got)
	}
	if _, err := json.Marshal(got); err != nil {
		t.Fatal(err)
	}
	q.Scope = group
	got, err = b.Members(ctx, q)
	if !errors.Is(err, derivative.ErrRankingMissing) || len(got.Records) != 3 || len(got.Failures) != 3 {
		t.Fatal("仅汇总", got, err)
	}
	for _, row := range got.Records {
		if row.Value.Spec != nil || row.Value.Total == nil || len(row.Value.Members) != 0 || row.Value.Scope != group {
			t.Fatal("不能将品种汇总拆到合约", row.Value)
		}
	}
	q.Scope = series
	got, err = b.Members(ctx, q)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, derivative.ErrRankingMissing) || errors.Is(err, derivative.ErrRankingConflict) ||
		len(got.Records) != 1 || got.Records[0].Value.Scope != series || got.Records[0].Value.Spec != nil ||
		len(got.Records[0].Value.Members) != 2 || got.Records[0].Value.Members[1].Rank != 3 || *got.Records[0].Value.ReportedCount != 3 {
		t.Fatal("仅持买且缺第二名", got, err)
	}
	q.Scope = s
	q.Scope.Group = group.Group
	got, err = b.Members(ctx, q)
	if !errors.Is(err, derivative.ErrRankingMissing) || len(got.Records) != 0 || got.Empty() {
		t.Fatal("不同分组不得互补", got, err)
	}
}

func TestFutureMembersConflict(t *testing.T) {
	c := fixture(model.VenueCFFEX, "T2409", "2024-09")
	data := derivative.Data{Contracts: []derivative.Contract{c}, Rules: []derivative.Rule{terms(c)}}
	s := derivative.RankingScope{Level: derivative.ByContract, Code: c.ID.Code, Month: c.Month, Group: "结算会员"}
	for _, tc := range []struct{ name, old, replacement string }{
		{"order", "90,-3", "110,-3"},
		{"rank", "成交,2", "成交,1"},
		{"member", "成交,2,002", "成交,2,001"},
		{"total", "190,-1", "189,-1"},
		{"delta", "190,-1", "190,0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := rankingFile(c.ID.Venue, s, strings.Replace(memberRows, tc.old, tc.replacement, 1))
			q := derivative.MembersQuery{FutureDay: f.FutureDay, Scope: s, AsOf: instant(t, "2024-06-18T00:00:00+08:00").Time()}
			got, err := book(t, data, f).Members(context.Background(), q)
			var where *derivative.FutureError
			if !errors.Is(err, model.ErrPartial) || !errors.Is(err, derivative.ErrRankingConflict) || !errors.As(err, &where) ||
				where.Ranking != s || where.Row == 0 || len(got.Records) != 2 || len(got.Failures) != 1 || got.Failures[0].Object != "future.members.traded" {
				t.Fatal("单榜冲突不能掩盖另外两榜", got, where, err)
			}
		})
	}
}

func TestFutureMembersExcerpt(t *testing.T) {
	c := fixture(model.VenueCZCE, "T409", "2024-09")
	data := derivative.Data{Contracts: []derivative.Contract{c}, Rules: []derivative.Rule{terms(c)}}
	scope := derivative.RankingScope{Level: derivative.ByContract, Code: c.ID.Code, Month: c.Month, Group: "合约会员"}
	f := rankingFile(c.ID.Venue, scope, "成交,1,001,甲,90,1,\n成交,明细合计,,,300,5,")
	f.Excerpt = true
	q := derivative.MembersQuery{FutureDay: f.FutureDay, Scope: scope, AsOf: instant(t, "2024-06-18T00:00:00+08:00").Time()}
	got, err := book(t, data, f).Members(context.Background(), q)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, derivative.ErrReportExcerpt) || errors.Is(err, derivative.ErrRankingConflict) ||
		len(got.Records) != 1 || len(got.Records[0].Value.Members) != 1 || got.Records[0].Value.Total.Quantity.Number.String() != "300" {
		t.Fatal("只有榜首和整榜合计，不能用榜首的数值核全榜", got, err)
	}
}

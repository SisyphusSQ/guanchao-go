package nbs_test

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/macro"
	"github.com/SisyphusSQ/guanchao-go/v2/macro/credit"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/nbs"
)

func annual(t *testing.T, q nbs.AnnualCreditQuery, releases ...string) (model.Result[nbs.AnnualCredit], error) {
	t.Helper()
	calls := 0
	tr := transport(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls > 1 || r.URL.String() != "https://www.stats.gov.cn/sj/zxfb/rss.xml" || len(releases) == 0 {
			t.Fatal("意外请求")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(feed(releases...)))}, nil
	})
	c, err := nbs.NewClient(nbs.Config{Transport: tr}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return gc.Query(t.Context(), c, nbs.AnnualCreditEndpoint(), selection, q)
}

func national(id string, year int, data string) string {
	return release(id, fmt.Sprintf("中华人民共和国%d年国民经济和社会发展统计公报", year), fmt.Sprintf("%d-02-28", year+1), data)
}

func TestAnnualMeasures(t *testing.T) {
	a := national("21", 2024, "年末广义货币供应量（M 2）余额11.2万亿元，比上年末增长6.2%；狭义货币供应量（M 1）余额2.5万亿元，下降1.1%。")
	b := national("22", 2025, "年末广义货币供应量（M2）余额13万亿元，比上年末增长5.5%；狭义货币供应量（M1）[1]余额7万亿元，增长2.1%。全年社会融资规模增量[2]1.8万亿元，按可比口径计算，比上年多0.2万亿元。年末社会融资规模存量[3]20万亿元，按可比口径计算，比上年末增长7.3%，其中对实体经济发放的人民币贷款余额12万亿元，增长4.8%。全部金融机构本外币各项贷款余额14万亿元，增加2万亿元，其中人民币各项贷款余额13万亿元，增加1.5万亿元。")
	q := nbs.AnnualCreditQuery{Latest: true, Points: []nbs.AnnualPoint{
		{Year: 2024, Item: credit.M1, Kind: credit.StockYoY},
		{Year: 2025, Item: credit.M1, Kind: credit.StockYoY},
		{Year: 2025, Item: credit.M2, Kind: credit.Stock},
		{Year: 2025, Item: credit.SocialTotal, Kind: credit.Stock},
		{Year: 2025, Item: credit.SocialTotal, Kind: credit.Cumulative},
		{Year: 2025, Item: credit.RealEconomyRMB, Kind: credit.Stock},
		{Year: 2025, Item: credit.BankLoans, Kind: credit.Stock},
		{Year: 2025, Item: credit.BankLoans, Kind: credit.Cumulative},
	}}
	r, err := annual(t, q, b, a, a)
	if err != nil || len(r.Records) != len(q.Points) {
		t.Fatal(r, err)
	}
	for i, want := range []string{"-0.011", "0.021", "13000000000000", "20000000000000", "1800000000000", "12000000000000", "13000000000000", "1500000000000"} {
		v := r.Records[i].Value
		if v.Value.Validate() != nil || v.Value.Normalized.Number.String() != want || v.Frequency != macro.Annual || v.Key.Kind != q.Points[i].Kind || v.Key.Item != q.Points[i].Item {
			t.Fatal(i, v)
		}
		if v.Key.Kind == credit.Cumulative && v.Period.Start != "2025-01-01" || v.Key.Kind != credit.Cumulative && v.Period.Start != v.Period.End {
			t.Fatal(v)
		}
	}
	if r.Records[0].Value.Key.Edition == r.Records[1].Value.Key.Edition || r.Records[1].Value.Value.Source.Number.String() != "2.1" || r.Records[4].Value.Value.Source.Unit != model.UnitTrillion {
		t.Fatal(r)
	}
}

func TestAnnualMissingAndCutoff(t *testing.T) {
	raw := "年末广义货币供应量（M2）余额12万亿元，比上年末增长5.5%；狭义货币供应量（M1）[7]余额7.2万亿元。上年末社会融资规模存量20万亿元。"
	b := national("3", 2025, raw)
	q := nbs.AnnualCreditQuery{Latest: true, Points: []nbs.AnnualPoint{
		{Year: 2025, Item: credit.M1, Kind: credit.Stock}, {Year: 2025, Item: credit.M1, Kind: credit.StockYoY},
		{Year: 2025, Item: credit.SocialTotal, Kind: credit.Stock}, {Year: 2023, Item: credit.M1, Kind: credit.Stock},
	}}
	r, err := annual(t, q, b)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, macro.ErrPeriod) || !errors.Is(err, macro.ErrMissingValue) || len(r.Failures) != 3 || len(r.Records) != 1 || r.Records[0].Value.Value.Source.Number.String() != "7.2" {
		t.Fatal(r, err)
	}
	q.Points = q.Points[:1]
	if _, err := annual(t, q, b, national("4", 2025, raw)); !errors.Is(err, model.ErrVersionConflict) {
		t.Fatal(err)
	}
	q.Latest = false
	q.AsOf = time.Date(2026, 2, 28, 8, 0, 0, 0, time.UTC)
	if _, err := annual(t, q, b); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal(err)
	}
	q.AsOf = q.AsOf.Add(-24 * time.Hour)
	if _, err := annual(t, q, b); !errors.Is(err, macro.ErrUnpublished) {
		t.Fatal(err)
	}
	q.Points[0].Kind = credit.Flow
	if _, err := annual(t, q); !errors.Is(err, macro.ErrFrequency) {
		t.Fatal(err)
	}
}

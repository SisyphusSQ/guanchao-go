package nbs_test

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/macro"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/nbs"
)

func release(id, title, date, body string) string {
	return strings.Replace(item(id, title, date+" 03:30:00"), "</item>", "<content>"+body+"</content></item>", 1)
}

func indicators(t *testing.T, q nbs.IndicatorQuery, releases ...string) (model.Result[nbs.Observation], error) {
	t.Helper()
	calls := 0
	transport := transport(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls != 1 || r.URL.String() != "https://www.stats.gov.cn/sj/zxfb/rss.xml" || len(releases) == 0 {
			t.Fatal("意外请求")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(feed(releases...)))}, nil
	})
	client, err := nbs.NewClient(nbs.Config{Transport: transport}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return gc.Query(t.Context(), client, nbs.IndicatorEndpoint(), selection, q)
}

func TestMonthlyIndicators(t *testing.T) {
	cpi := release("1", "2025年12月份居民消费价格同比持平", "2026-01-10", "2025年12月份，全国居民消费价格同比持平。其中，城市上涨0.5%。12月份，全国居民消费价格环比下降0.2%。")
	ppi := release("2", "2026年1月份工业生产者出厂价格同比上涨", "2026-02-10", "2026年1月份，全国工业生产者出厂价格同比由上月下降3.2%转为上涨1.2%；环比上涨0.5%。工业生产者购进价格同比上涨5.0%，环比下降2.0%。")
	pmi := release("3", "2026年1月中国采购经理指数运行情况", "2026-01-28", "1月份，制造业采购经理指数（PMI）为51.0%，比上月上升0.1个百分点。1月份，非制造业商务活动指数为49.8%。经季节调整。")
	q := nbs.IndicatorQuery{Latest: true, Points: []nbs.Point{
		{Series: nbs.CPIYoY, End: "2025-12-31"}, {Series: nbs.CPIMoM, End: "2025-12-31"},
		{Series: nbs.PPIYoY, End: "2026-01-31"}, {Series: nbs.PPIMoM, End: "2026-01-31"},
		{Series: nbs.ManufacturingPMI, End: "2026-01-31"}, {Series: nbs.NonManufacturingPMI, End: "2026-01-31"},
	}}
	r, err := indicators(t, q, ppi, pmi, cpi, cpi)
	if err != nil || len(r.Records) != 6 || r.Meta.Collected == nil {
		t.Fatal(r, err)
	}
	for i, n := range []string{"0", "-0.2", "1.2", "0.5", "51.0", "49.8"} {
		v := r.Records[i].Value
		if v.Selected.Value.Number.String() != n || v.Selected.Value.Unit != model.UnitPercent || v.Definition.Series != q.Points[i].Series || v.Period.End != q.Points[i].End {
			t.Fatal(i, v)
		}
	}
	if r.Records[0].Value.Definition.Base != "2020" || r.Records[2].Value.Definition.Base != "2025" || r.Records[4].Value.Definition.Seasonal != macro.Adjusted {
		t.Fatal(r)
	}
}

func TestPPIPriceSubject(t *testing.T) {
	q := nbs.IndicatorQuery{Latest: true, Points: []nbs.Point{{Series: nbs.PPIMoM, End: "2025-01-31"}}}
	for phrase, want := range map[string]string{
		"和购进价格同比均下降2.0%；环比均下降0.4%。":                           "-0.4",
		"同比下降1.0%，工业生产者购进价格同比下降0.4%。工业生产者出厂价格环比上涨0.1%。":       "0.1",
		"同比下降2.5%，环比由下降0.4%转为持平。":                             "0",
		"同比下降2.5%。工业生产者购进价格环比上涨0.2%。":                         "",
		"同比下降2.5%。上月工业生产者出厂价格环比上涨0.2%。":                       "",
		"同比下降2.5%。某省工业生产者出厂价格环比上涨0.2%。":                       "",
		"同比下降2.5%，工业生产者购进价格同比下降0.3%；工业生产者出厂价格和购进价格环比均上涨0.2%。": "0.2",
	} {
		raw := release("5", "2025年1月份工业生产者出厂价格同比下降", "2025-02-10", "2025年1月份，全国工业生产者出厂价格"+phrase)
		r, err := indicators(t, q, raw)
		if want == "" {
			if !errors.Is(err, macro.ErrMissingValue) || len(r.Records) != 0 {
				t.Fatal(r, err)
			}
		} else if err != nil || r.Records[0].Value.Selected.Value.Number.String() != want {
			t.Fatal(r, err)
		}
	}
}

func TestGDPVersions(t *testing.T) {
	first := release("11", "2025年经济发展情况", "2026-01-20", "（2026年1月20日）初步核算，全年国内生产总值1000亿元，按不变价格计算，比上年增长3.0%。")
	final := release("12", "国家统计局关于2025年国内生产总值最终核实的公告", "2026-12-28", "经最终核实，2025年，GDP现价总量为999亿元，比初步核算数减少1亿元；按不变价格计算，比上年增长2.9%。")
	q := nbs.IndicatorQuery{Latest: true, Points: []nbs.Point{{Series: nbs.GDPCurrent, End: "2025-12-31"}, {Series: nbs.GDPYoY, End: "2025-12-31"}}}
	r, err := indicators(t, q, final, first)
	if err != nil || len(r.Records) != 2 {
		t.Fatal(r, err)
	}
	a, b := r.Records[0].Value, r.Records[1].Value
	if a.Definition.Basis != macro.YearToDate || a.Period.Start != "2025-01-01" || a.Selected.Value.Unit != model.UnitHundredMillion || a.Selected.Value.Currency != model.CurrencyCNY || a.Selected.Value.Number.String() != "999" || len(a.Earlier) != 1 || a.Earlier[0].ID != "11" || b.Selected.Value.Number.String() != "2.9" {
		t.Fatal(a, b)
	}
	r, err = indicators(t, q, final)
	if !errors.Is(err, macro.ErrArchive) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 2 {
		t.Fatal(r, err)
	}
	q.Latest = false
	q.AsOf = time.Date(2026, 12, 27, 15, 59, 59, 0, time.UTC)
	r, err = indicators(t, q, final, first)
	if err != nil || r.Records[0].Value.Selected.ID != "11" || len(r.Records[0].Value.Earlier) != 0 || r.Records[1].Value.Selected.Value.Number.String() != "3.0" {
		t.Fatal(r, err)
	}
	q.AsOf = q.AsOf.Add(time.Second)
	if r, err := indicators(t, q, final, first); !errors.Is(err, model.ErrTimeUncertain) || len(r.Records) != 0 {
		t.Fatal(r, err)
	}
	q.AsOf = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if _, err := indicators(t, q, final, first); !errors.Is(err, macro.ErrUnpublished) {
		t.Fatal(err)
	}
}

func TestIndicatorGaps(t *testing.T) {
	first := release("11", "前三季度国民经济运行情况", "2026-10-15", "（2026年10月15日）初步核算，前三季度国内生产总值760亿元，按不变价格计算，同比增长2.7%。")
	revised := release("9", "国家统计局关于修订2023年国内生产总值数据的公告", "2024-12-27", "修订后，2023年国内生产总值为800亿元，比初步核算数增加10亿元，增幅为1.3%。")
	cpi := release("8", "2026年8月份居民消费价格同比上涨", "2026-09-10", "2026年8月份，全国居民消费价格同比上涨0.5%。")
	q := nbs.IndicatorQuery{Latest: true, Points: []nbs.Point{
		{Series: nbs.GDPCurrent, End: "2026-09-30"}, {Series: nbs.GDPYoY, End: "2023-12-31"},
		{Series: nbs.CPIYoY, End: "2026-08-31"}, {Series: nbs.CPIYoY, End: "2026-09-30"},
	}}
	r, err := indicators(t, q, revised, first, cpi, strings.Replace(cpi, "0.5", "0.6", 1))
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, macro.ErrPeriod) || !errors.Is(err, gc.ErrKeyConflict) || !errors.Is(err, macro.ErrMissingValue) || len(r.Failures) != 3 || len(r.Records) != 1 {
		t.Fatal(r, err)
	}
	if a := r.Records[0].Value; a.Period.Start != "2026-01-01" || a.Period.End != "2026-09-30" || a.Selected.Value.Number.String() != "760" {
		t.Fatal(a)
	}
	q.Points[0].End = "2026-08-31"
	if _, err := indicators(t, q); !errors.Is(err, macro.ErrFrequency) {
		t.Fatal(err)
	}
}

func TestPartialAndConflictingSources(t *testing.T) {
	first := release("1", "一季度经济运行情况", "2026-04-19", "（2026年4月19日）初步核算，一季度国内生产总值708亿元，按不变价格计算，同比增长数据缺失。")
	pmi := release("2", "2026年3月中国采购经理指数运行情况", "2026-03-31", "3月份，制造业采购经理指数（PMI）为51.0%。未经季节调整。")
	cpi := release("3", "2026年3月份居民消费价格同比下降", "2026-04-10", "2026年3月份，全国居民消费价格同比下降0.3%。")
	ppi := release("3", "2026年3月份工业生产者出厂价格同比下降", "2026-04-10", "2026年3月份，全国工业生产者出厂价格同比下降0.5%。")
	q := nbs.IndicatorQuery{Latest: true}
	for _, s := range []nbs.Series{nbs.GDPCurrent, nbs.GDPYoY, nbs.ManufacturingPMI, nbs.CPIYoY, nbs.PPIYoY} {
		q.Points = append(q.Points, nbs.Point{Series: s, End: "2026-03-31"})
	}
	r, err := indicators(t, q, first, pmi, cpi, ppi)
	if !errors.Is(err, gc.ErrKeyConflict) || !errors.Is(err, macro.ErrMissingValue) || len(r.Failures) != 4 || len(r.Records) != 1 || r.Records[0].Value.Selected.Value.Number.String() != "708" {
		t.Fatal(r, err)
	}
}

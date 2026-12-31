package ashareapi_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	reportHead    = `{"ok":true,"endpoint":"report","source":"fixture","tier":"pro","data":`
	reportOne     = `{"symbol":"sh600000","id":"res123","time":"2025-06-01 00:00:00","type":"1","typeStr":"报告","title":"同日标题","tzpj":"中性"}`
	reportRequest = "report?code=sh600000&limit=1&offset=7"
)

var reportQuery = ashareapi.ReportListQuery{ReportSubject: ashareapi.ReportSubject{Stock: newsSH}, Limit: 1, Offset: 7}

func TestReportList(t *testing.T) {
	second := strings.Replace(strings.Replace(reportOne, "res123", "res124", 1), "中性", "", 1)
	c := fixtureAccount(t, ashareapi.ResearchLists, accountReply{reportRequest, 200, reportHead + "[" + reportOne + "," + second + "]}"})
	r, err := guanchao.Query(t.Context(), c, ashareapi.ReportListEndpoint(), newsSelection, reportQuery)
	if !errors.Is(err, guanchao.ErrTruncated) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 2 || r.Meta.Collected == nil {
		t.Fatal(r, err)
	}
	a, b := r.Records[0].Value, r.Records[1].Value
	if a.ID != "res123" || a.Offset != 7 || a.TypeName != "报告" || a.Rating != "中性" || b.Rating != "" || b.Row != 2 || a.Title != b.Title || a.ID == b.ID {
		t.Fatal(a, b)
	}
	if _, err := guanchao.Query(t.Context(), c, ashareapi.ReportTextEndpoint(), newsSelection, a.TextQuery()); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
}

func TestReportScope(t *testing.T) {
	q := reportQuery
	q.Sector = "pt01801080"
	one := strings.Replace(reportOne, "sh600000", q.Sector, 1)
	duplicate := strings.Replace(one, "中性", "买入", 1)
	c := fixtureAccount(t, ashareapi.ResearchLists, accountReply{"report?code=pt01801080&limit=1&offset=7", 200, reportHead + "[" + one + "," + duplicate + "]}"})
	ep := ashareapi.ReportListEndpoint()
	if _, err := guanchao.Query(t.Context(), c, ep, newsSelection, q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
	q.Stock = model.InstrumentID{}
	r, err := guanchao.Query(t.Context(), c, ep, newsSelection, q)
	if !errors.Is(err, guanchao.ErrKeyConflict) || r.Empty() || len(r.Records) != 0 {
		t.Fatal(r, err)
	}
}

func TestReportStates(t *testing.T) {
	for _, tc := range []struct {
		body    string
		want    error
		records int
	}{
		{strings.Replace(reportHead, "pro", "standard", 1) + "[]}", model.ErrUnauthorized, 0},
		{reportHead + "[]}", model.ErrNotCovered, 0},
		{reportHead + "[" + strings.Replace(reportOne, "sh600000", "sz000001", 1) + "]}", model.ErrProtocol, 0},
		{strings.Replace(reportHead, `"data"`, `"reason":"rate_limited","data"`, 1) + "[" + reportOne + "]}", model.ErrRateLimited, 1},
	} {
		c := fixtureAccount(t, ashareapi.ResearchLists, accountReply{reportRequest, 200, tc.body})
		r, err := guanchao.Query(t.Context(), c, ashareapi.ReportListEndpoint(), newsSelection, reportQuery)
		if !errors.Is(err, tc.want) || r.Empty() || len(r.Records) != tc.records {
			t.Fatal(r, err)
		}
	}
}

func TestReportText(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   error
	}{
		{200, `"# 样例原报"`, ashareapi.ErrReportVersion},
		{200, `""`, content.ErrUnavailable},
		{200, `"<html>login</html>"`, content.ErrHTML},
		{200, `"a\ud800"`, content.ErrMediaType},
		{200, `{"text":"猜测字段"}`, model.ErrProtocol},
		{403, "null", model.ErrUnauthorized},
		{429, "null", model.ErrRateLimited},
	} {
		c := fixtureAccount(t, ashareapi.ResearchTexts, accountReply{"report?id=res123", tc.status, reportHead + tc.body + "}"})
		q := ashareapi.ReportTextQuery{ReportSubject: reportQuery.ReportSubject, ID: "res123"}
		r, err := guanchao.Query(t.Context(), c, ashareapi.ReportTextEndpoint(), newsSelection, q)
		if !errors.Is(err, tc.want) || r.Empty() {
			t.Fatal(r, err)
		}
		if tc.want != ashareapi.ErrReportVersion {
			if len(r.Records) != 0 {
				t.Fatal("不可用原件被交付")
			}
			continue
		}
		if !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 {
			t.Fatal(r, err)
		}
		v := r.Records[0].Value
		if got, err := v.Text(); err != nil || got != "# 样例原报" || v.Bytes != len(got) {
			t.Fatal("正文证据", err)
		}
		b, err := json.Marshal(v)
		if err != nil || strings.Contains(string(b)+fmt.Sprintf("%#v", v), "样例原报") {
			t.Fatal("正文外泄")
		}
		if json.Unmarshal([]byte(`{"ID":"res124"}`), &v) != nil {
			t.Fatal("回读失败")
		}
		if _, err := v.Text(); !errors.Is(err, content.ErrUnavailable) {
			t.Fatal("旧文复用")
		}
	}
}

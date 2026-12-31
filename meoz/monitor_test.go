package meoz_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/meoz"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const monitorRow = `["严重异常波动","000001",null,"20250101","20250131","原因"]`

func monitorRows(rows ...string) string {
	return `{"code":200,"message":"success","data":{"fields":["type","symbol","name","startdate","enddate","reason"],"items":[` + strings.Join(rows, ",") + `]}}`
}

var monitorQuery = meoz.MonitorQuery{ID: model.InstrumentID{Market: model.MarketCN, Asset: model.AssetStock, Venue: model.VenueXSHE, Code: "000001"}, Day: "2025-01-10"}

func TestMonitorFile(t *testing.T) {
	at, _ := model.ParseInstant("2025-01-10T18:00:00+08:00")
	page := meoz.Page{HTTPStatus: 200, Collected: at}
	raw := monitorRows(monitorRow, strings.Replace(monitorRow, "000001", "000002", 1), strings.Replace(monitorRow, "20250131", "20250109", 1), strings.Replace(monitorRow, `"20250101"`, "null", 1))
	out, err := meoz.ReadMonitor(monitorQuery, strings.NewReader(raw), page)
	if !errors.Is(err, meoz.ErrMonitorCoverage) || !errors.Is(err, model.ErrInvalidTime) || !errors.Is(err, model.ErrProtocol) || len(out.Records) != 2 || out.Meta.Method != model.MethodFile {
		t.Fatal(err, out)
	}
	if out.Records[0].Value.Start != "2025-01-01" || out.Records[1].Value.Start != "" || out.Records[0].Value.Name != nil {
		t.Fatal(out)
	}
	if _, err := json.Marshal(out); err != nil {
		t.Fatal(err)
	}
}

func TestMonitorClient(t *testing.T) {
	const secret = "synthetic-token"
	for _, tc := range []struct {
		status int
		body   string
		want   error
		n      int
	}{
		{200, monitorRows(monitorRow), meoz.ErrMonitorCoverage, 1},
		{200, monitorRows(), model.ErrNotCovered, 0},
		{200, `{"code":1002}`, meoz.ErrNotReady, 0},
		{200, `{"code":403}`, model.ErrUnauthorized, 0},
		{401, "", model.ErrUnauthorized, 0},
		{429, "", model.ErrRateLimited, 0},
		{200, monitorRows(strings.Replace(monitorRow, "严重异常波动", "重点监控", 1)), model.ErrProtocol, 0},
	} {
		calls := 0
		tr := historyTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			var req struct {
				Key     string `json:"apikey"`
				Product string `json:"apiname"`
				Fields  string
				Params  map[string]string
			}
			if r.URL.String() != "https://sz.meoz.cn:6688/api" || r.Method != "POST" || json.NewDecoder(r.Body).Decode(&req) != nil || req.Key != secret || req.Product != "point_monitor" || req.Fields != "type,symbol,name,startdate,enddate,reason" || len(req.Params) != 2 || req.Params["symbols"] != "000001" || req.Params["enddate"] != "20250110" {
				t.Fatal("请求超出交易监管产品范围")
			}
			return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body)), Header: http.Header{"Content-Type": {"application/json"}}}, nil
		})
		key := guanchao.NewTokenSource(guanchao.AccessToken{Value: secret}, nil)
		c, err := meoz.NewMonitorClient(meoz.MonitorConfig{Token: key, Transport: tr}, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
		if err != nil {
			t.Fatal(err)
		}
		if guanchao.Check(c, meoz.AnnouncementEndpoint(), historySelection, announceQuery) == nil {
			t.Fatal("未获历史公告权限")
		}
		result, err := guanchao.Query(t.Context(), c, meoz.MonitorEndpoint(), historySelection, monitorQuery)
		if !errors.Is(err, tc.want) || calls != 1 || len(result.Records) != tc.n || tc.n > 0 && (result.Meta.Collected == nil || result.Meta.Method != model.MethodOnline || result.Meta.Coverage.Dates.Start != monitorQuery.Day) {
			t.Fatal(tc, calls, err, result)
		}
	}
}

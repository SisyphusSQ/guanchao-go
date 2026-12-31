package meoz_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2/meoz"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func page() meoz.Page {
	at, _ := model.ParseInstant("2026-12-30T11:53:21+08:00")
	return meoz.Page{HTTPStatus: 200, Collected: at}
}

// 合成单页，故意调整列序。
const complete = `["000011","000011.SZ","甲示例","20240101","20240603","20231212",null]`

func response(rows ...string) string {
	return `{"code":200,"data":{"fields":["symbol","code","name","start_date","end_date","ann_date","change_reason"],"items":[` + strings.Join(rows, ",") + `]},"message":"ok"}`
}

func TestNameChangeDatesAndGaps(t *testing.T) {
	read := func(rows ...string) (model.Result[meoz.NameChange], error) {
		return meoz.ReadNameChanges(strings.NewReader(response(rows...)), page())
	}
	r, err := read(complete)
	if err != nil || r.Completeness != model.Complete || len(r.Records) != 1 || r.Meta.Collected == nil || r.Meta.Method != model.MethodFile {
		t.Fatal(r, err)
	}
	v := r.Records[0].Value
	if v.ID.Code != "000011" || v.ID.Venue != model.VenueXSHE || v.Zone != "Asia/Shanghai" || v.Start != "2024-01-01" || v.End != "2024-06-03" || v.Announced != "2023-12-12" || v.Reason != nil {
		t.Fatal(v)
	}
	future := `["920099","920099.BJ","乙示例","20270101",null,"20261225","更名"]`
	unknown := `["600111","600111.SH",null,null,null,null,null]`
	r, err = read(complete, future, unknown, strings.Replace(complete, "000011.SZ", "000012.SZ", 1), strings.Replace(complete, "20240101", "20240604", 1))
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrNotCovered) || !errors.Is(err, model.ErrInvalidInstrumentID) || !errors.Is(err, model.ErrData) || len(r.Records) != 3 || len(r.Failures) != 4 {
		t.Fatal(r, err)
	}
	if v := r.Records[1].Value; v.ID.Venue != model.VenueBJSE || v.Start != "2027-01-01" || v.End != "" || v.Reason == nil {
		t.Fatal(v)
	}
	if v := r.Records[2].Value; v.ID.Venue != model.VenueXSHG || v.Name != nil || v.Start != "" || v.Announced != "" {
		t.Fatal(v)
	}
	// 部分结果必须能序列化，且缺失日期在往返后仍为未知。
	encoded, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var decoded model.Result[meoz.NameChange]
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(decoded.Err(), model.ErrPartial) || len(decoded.Records) != 3 ||
		decoded.Records[1].Value.Start != "2027-01-01" || decoded.Records[1].Value.End != "" ||
		decoded.Records[2].Value.Start != "" || decoded.Records[2].Value.Announced != "" {
		t.Fatal(decoded)
	}
	if r, err = read(); !errors.Is(err, model.ErrNotCovered) || r.Empty() {
		t.Fatal(r, err)
	}
}
func TestNameChangePageAndErrors(t *testing.T) {
	for _, tc := range []struct{ limit, offset int }{{1, 0}, {500, 1}} {
		p := page()
		p.Limit, p.Offset = tc.limit, tc.offset
		r, err := meoz.ReadNameChanges(strings.NewReader(response(complete)), p)
		if !errors.Is(err, meoz.ErrPageBoundary) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 {
			t.Fatal(r, err)
		}
	}
	for _, tc := range []struct {
		http int
		raw  string
		want error
	}{
		{403, response(complete), model.ErrUnauthorized}, {429, "", model.ErrRateLimited},
		{200, `{"code":403,"message":"private","data":null}`, model.ErrUnauthorized},
		{200, `{"code":1002,"message":"private"}`, meoz.ErrNotReady},
		{200, `{"code":422}`, model.ErrInvalidRequest}, {200, `{"code":200,"data":null}`, model.ErrProtocol},
		{200, `{"code":403,"code":200}`, model.ErrParse},
		{200, strings.Replace(response(complete), "end_date", "start_date", 1), model.ErrProtocol},
		{200, response(strings.Replace(complete, "20240603", "20240230", 1)), model.ErrData},
	} {
		p := page()
		p.HTTPStatus = tc.http
		r, err := meoz.ReadNameChanges(strings.NewReader(tc.raw), p)
		b, e := json.Marshal(r)
		if !errors.Is(err, tc.want) || r.Completeness != model.Failed || e != nil || strings.Contains(fmt.Sprint(err, string(b)), "private") {
			t.Fatal(tc.want, r, err, e)
		}
	}
}

// 合成响应，来源未给结束日时保留缺口。没有证据把它延续到今天。
func ExampleReadNameChanges() {
	at, err := model.ParseInstant("2026-12-30T11:53:21+08:00")
	if err != nil {
		fmt.Println(err)
		return
	}
	data := `{"code":200,"data":{"fields":["code","symbol","name","start_date","end_date","ann_date","change_reason"],
		"items":[["000011.SZ","000011","甲示例","20241212",null,"20241209",null]]},"message":"ok"}`
	p := meoz.Page{HTTPStatus: 200, Collected: at}
	r, err := meoz.ReadNameChanges(strings.NewReader(data), p)
	if err != nil && !errors.Is(err, model.ErrPartial) {
		fmt.Println(err)
		return
	}
	for _, row := range r.Records {
		v := row.Value
		fmt.Printf("%s %s 公告日=%s 开始日=%s 结束日=%q\n", r.Completeness, v.Code, v.Announced, v.Start, v.End)
	}
	// Output: partial 000011.SZ 公告日=2024-12-09 开始日=2024-12-12 结束日=""
}

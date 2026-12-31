package pcf_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/pcf"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// 只使用发行产品标识和档案布局。日期、成分与数值均为自编。
const efText = `[ETF100]
Version=null
FundID=159901
CreationRedemptionUnit=500000
EstimateCashComponent=-100.12
MaxCashRatio=0.50000
RecordNum=3
TradingDay=20260112
PreTradingDay=20260109
CashComponent=12.50
NAVperCU=525000.00
NAV=1.0500
CreationLimit=null
TAGTAG
000021|甲  乙|900|0||||     |
000022|丙|100|1|0.05000|||     |
000023|丁|   |2| |300.125|299.980|     |
ENDENDEND`

const efURL = "https://cdn.efunds.com.cn/owch/data/pcf_etf/159901/ETF100EFundBulletin20260112_159901_1.txt"

func efQuery(text string) pcf.Query {
	return pcf.Query{
		ETF: model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetETF, Code: "159901"},
		Day: "2026-01-12", Format: pcf.EFunds100, Input: strings.NewReader(text), Encoding: table.UTF8,
	}
}

func TestEFundsText(t *testing.T) {
	q := efQuery(efText)
	b, err := pcf.Read(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	if b.ETF != q.ETF || b.Day != q.Day || b.Format != q.Format || b.CreationRedemptionUnit.Unit != model.UnitFundShare ||
		b.DeclaredCount != 3 || len(b.Components) != 3 || b.Header["CreationLimit"] != "null" ||
		b.ShenzhenCount != nil || b.Previous.Day != "2026-01-09" || b.Previous.NAV.Number.String() != "1.0500" ||
		b.EstimatedCash.Number.String() != "-100.12" || b.Previous.Cash.Number.String() != "12.50" {
		t.Fatal("头部业务日、单位或现金字段有误")
	}
	a, p, m := b.Components[0], b.Components[1], b.Components[2]
	if a.Rule != pcf.Forbidden || a.Name != "甲  乙" || a.Flag != "0" || a.Physical != nil || a.Venue != "" ||
		a.Fields["UnderlyingSecurityIDSource"] != "     " || a.Quantity.String() != "900" || a.Premium.Number != nil ||
		p.Rule != pcf.Allowed || p.Premium.Number.String() != "0.05000" || p.Discount.Number != nil ||
		m.Rule != pcf.Required || m.Quantity != nil || m.Cash.Number != nil ||
		m.CreationCash.Number.String() != "300.125" || m.RedemptionCash.Number.String() != "299.980" {
		t.Fatal("数量、原始挂牌市场和申赎两方向金额须独立保留")
	}
	for _, tc := range []struct{ from, to, field string }{
		{"[ETF100]", "[Other]", "header"}, {"Version=null", "Version=2.0", "Version"},
		{"FundID=159901", "FundID=159902", "FundID"}, {"20260112", "20260113", "TradingDay"},
		{"900|0|", "900|private|", "SubstituteFlag"}, {"900|0|", "900|0|0.01", "PremiumRatio"},
		{"|0||||", "|0||12.00||", "CreationCashSubstitute"},
		{"000023", "000022", "UnderlyingSecurityID"}, {"299.980", "", "RedemptionCashSubstitute"},
		{"|     |\n", "|     \n", "component"}, {"ENDENDEND", "", "ENDENDEND"},
	} {
		q := efQuery(strings.Replace(efText, tc.from, tc.to, 1))
		got, err := pcf.Read(context.Background(), q)
		var at *pcf.Error
		if !errors.As(err, &at) || at.Line == 0 || at.Field != tc.field || len(got.Components) != 0 || strings.Contains(err.Error(), "private") {
			t.Errorf("%s: 应整份拒绝并定位，得到 %v", tc.field, err)
		}
	}
}

func TestEFundsDirect(t *testing.T) {
	file, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(strings.ReplaceAll(efText, "\n", "\r\n")))
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	rt := transport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != "GET" || req.URL.String() != efURL || req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" || req.Referer() != "" {
			t.Fatal("请求越界")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/plain"}}, Body: io.NopCloser(bytes.NewReader(file))}, nil
	})
	c, err := pcf.NewEFundsClientForTest(rt)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	local := efQuery("")
	q := pcf.EFundsQuery{ETF: local.ETF, Day: local.Day, BulletinURL: efURL}
	sel := guanchao.Selection{Source: pcf.EFundsSource, Method: model.MethodOnline}
	ep := pcf.EFundsEndpoint()
	if _, err := guanchao.Query(ctx, c, ep, sel, q); !errors.Is(err, admission.ErrConditions) {
		t.Fatal(err)
	}
	sel.Use = admission.PersonalResearch
	for _, bad := range []string{"", efURL + "?private=x", strings.Replace(efURL, "cdn.", "other.", 1), strings.Replace(efURL, "20260112", "20260113", 1)} {
		request := q
		request.BulletinURL = bad
		if _, err := guanchao.Query(ctx, c, ep, sel, request); !errors.Is(err, model.ErrInvalidRequest) || strings.Contains(err.Error(), "private") {
			t.Fatal(err)
		}
	}
	path := admission.Path{Source: pcf.EFundsSource, Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetETF, Capability: "etf.basket", Granularity: "day", Mode: admission.Online}
	paused, err := admission.Builtin().Disable(path, "hold", "重新核对公开档案条件")
	if err != nil {
		t.Fatal(err)
	}
	held, err := pcf.NewEFundsClientForTest(rt, guanchao.WithCatalog(paused))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := guanchao.Query(ctx, held, ep, sel, q); !errors.Is(err, admission.ErrSuspended) || calls != 0 {
		t.Fatal("应在请求前停用", err)
	}
	r, err := guanchao.Query(ctx, c, ep, sel, q)
	if err != nil || calls != 1 || len(r.Records) != 1 || r.Meta.Source != pcf.EFundsSource || r.Meta.Collected == nil ||
		r.Records[0].Value.Components[0].Name != "甲  乙" {
		t.Fatal("管理人 GBK 文件未正确核对", err)
	}
}

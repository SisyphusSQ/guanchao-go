package admission

import (
	"bytes"
	"encoding/csv"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// 模拟 Client 先检查准入再进入只读传输。传输只计数，不访问网络。
func TestBeforeRequest(t *testing.T) {
	const entitled Use = "synthetic-entitlement"
	p := Path{Source: "fixture", Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Capability: "stock.daily", Granularity: "day", Mode: Online}
	other := p
	other.Venue = model.VenueXSHE
	active := Declaration{Path: p, Role: Primary, Status: Approved, RequiredUse: entitled,
		Conditions: "合成账号仅限测试", Revision: "r1", Evidence: "合成审核记录", ReviewedOn: "2026-12-29"}
	sibling := active
	sibling.Path = other
	policy := func(d Declaration) Catalog { return Catalog{entries: map[Path]Declaration{p: d, other: sibling}} }

	requests := 0
	read := func(c Catalog, path Path, use Use) error {
		if _, err := c.Check(path, use); err != nil {
			return err
		}
		requests++
		return nil
	}
	initial := policy(active)
	paused, err := initial.Disable(p, "r2", "暂停以复核")
	if err != nil {
		t.Fatal(err)
	}
	if d, err := paused.Check(p, entitled); !errors.Is(err, ErrSuspended) || d.Revision != "r2" || d.Evidence != active.Evidence || d.Reason == "" {
		t.Fatalf("暂停记录 %v %v", d, err)
	}
	revoked := active
	revoked.Status, revoked.Reason = Revoked, "原授权撤销"
	pending := active
	pending.Status, pending.Reason = Pending, "等待新材料"
	unproven := active
	unproven.Evidence = ""
	foreign := p
	foreign.Market = "HK"
	removed := Catalog{entries: map[Path]Declaration{other: sibling}}
	for _, tc := range []struct {
		catalog Catalog
		path    Path
		use     Use
		want    error
	}{
		{paused, p, entitled, ErrSuspended},
		{policy(revoked), p, entitled, ErrRevoked},
		{policy(pending), p, entitled, ErrPending},
		{policy(unproven), p, entitled, ErrPending},
		{removed, p, entitled, ErrUnregistered},
		{initial, foreign, entitled, ErrUnregistered},
		{initial, p, "", ErrConditions},
	} {
		if err := read(tc.catalog, tc.path, tc.use); !errors.Is(err, tc.want) {
			t.Errorf("预期 %v，得到 %v", tc.want, err)
		}
	}
	if requests != 0 {
		t.Fatalf("拒绝分支发出 %d 次请求", requests)
	}

	renewed := active
	renewed.Revision, renewed.Evidence = "r3", "重审后的材料"
	if err := read(initial, p, entitled); err != nil {
		t.Fatal(err)
	}
	if err := read(paused, other, entitled); err != nil {
		t.Fatal(err)
	}
	if err := read(policy(renewed), p, entitled); err != nil {
		t.Fatal(err)
	}
	if requests != 3 {
		t.Fatalf("通过分支合计 %d 次请求", requests)
	}
	t.Log("拒绝分支请求数 0，原快照、未停用路径和重审路径各 1")
}

// 对照原表检查登记范围，不从 CSV 推导准入结论。
func TestDeclarations(t *testing.T) {
	type route struct {
		source, task string
		role         Role
	}
	evidence := map[string][]byte{}
	seen := map[Path]bool{}
	approved := map[route]bool{}
	counts := map[Status]int{}
	for _, d := range declarations() {
		if seen[d.Path] {
			t.Errorf("重复声明 %v", d.Path)
		}
		seen[d.Path] = true
		r := route{d.Source, d.Capability, d.Role}
		approved[r] = approved[r] || d.Status == Approved
		counts[d.Status]++
		if d.Source == "" || d.Market == "" || d.Capability == "" || d.Granularity == "" || d.Revision == "" || d.ReviewedOn == "" || d.Evidence == "" {
			t.Errorf("缺少范围或审查记录 %v", d)
		}
		file, anchor, ok := strings.Cut(d.Evidence, "#")
		if !ok || anchor != d.Source {
			t.Errorf("来源与审查记录不符 %v", d)
		}
		if evidence[file] == nil {
			page, err := os.ReadFile("../" + file)
			if err != nil {
				t.Fatal(err)
			}
			evidence[file] = page
		}
		if !bytes.Contains(evidence[file], []byte(`id="`+anchor+`"`)) {
			t.Errorf("失效的审查索引 %s", d.Evidence)
		}
		_, err := Builtin().Check(d.Path, d.RequiredUse)
		if d.Status == Approved {
			if err != nil || (d.Mode == Online && (d.RequiredUse != PersonalResearch || !reviewedOnline(d.Path))) {
				t.Errorf("不符合当前准入清单 %v %v", d, err)
			}
		} else if err == nil || d.Reason == "" {
			t.Errorf("缺少拒绝依据 %v", d)
		}
	}
	b, err := os.ReadFile("../docs/capabilities/references.csv")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(bytes.NewReader(b)).ReadAll()
	if err != nil || len(rows) < 2 {
		t.Fatalf("参考矩阵读取失败 %v", err)
	}
	column := func(name string) int {
		i := slices.Index(rows[0], name)
		if i < 0 {
			t.Fatalf("缺列 %s", name)
		}
		return i
	}
	src, task, role, decision := column("sources"), column("task"), column("role"), column("decision")
	for i, r := range rows[1:] {
		want := Primary
		if r[role] == "backup" {
			want = Backup
		}
		for _, s := range strings.Split(r[src], "|") {
			// 停用的历史编号可保留拒绝声明或直接移除，但不能通过准入。
			allowed, registered := approved[route{s, r[task], want}]
			if r[decision] == "disabled" {
				if allowed {
					t.Errorf("references.csv:%d 已停用却仍准入 %s %s %s", i+2, s, r[task], want)
				}
			} else if !registered {
				t.Errorf("references.csv:%d 未登记 %s %s %s", i+2, s, r[task], want)
			}
		}
	}
	t.Logf("逐项核对 %d 条参考记录，共 %d 条精确路径 %v", len(rows)-1, len(seen), counts)
}

func reviewedOnline(p Path) bool {
	if p.Source == "quantsonar" && p.Granularity == "day" {
		switch p.Capability {
		case "flow.connect_funds":
			return p.Market == "CN_HK" && p.Venue == "" && p.Asset == ""
		case "flow.northbound_holdings":
			return p.Market == model.MarketCN && (p.Venue == model.VenueXSHG || p.Venue == model.VenueXSHE) && p.Asset == model.AssetStock
		case "flow.southbound_holdings":
			return p.Market == "HK" && p.Venue == "XHKG" && p.Asset == model.AssetStock
		}
	}
	if reviewedMacro(p) || reviewedInformation(p) || reviewedDisclosedTrading(p) || reviewedStockReport(p) {
		return true
	}
	if p.Market != model.MarketCN {
		return false
	}
	shsz := p.Venue == model.VenueXSHG || p.Venue == model.VenueXSHE
	switch p.Capability {
	case "fx.reported_cny_fixing":
		return p.Asset == "" && p.Venue == "" && p.Granularity == "day" && p.Source == "ricequant" && p.Mode == Online
	case "security.reported_status_changes", "security.reported_warning_changes":
		return shsz && p.Asset == model.AssetStock && p.Granularity == "event" && p.Source == "ricequant" && p.Mode == Online
	case "fund.reported_unit", "fund.reported_cumulative", "fund.reported_size", "fund.reported_holdings":
		return p.Source == "lixinger" && p.Venue == "" && p.Asset == model.AssetFund && p.Granularity == "day"
	case "etf.reported_nav", "etf.reported_size", "etf.reported_holdings":
		return p.Source == "quantsonar" && shsz && p.Asset == model.AssetETF && p.Granularity == "day"
	case "fund.reference", "fund.profile", "fund.reported_managers":
		return p.Source == "lixinger" && p.Venue == "" && p.Asset == model.AssetFund && p.Granularity == "snapshot"
	case "etf.reported_listing":
		return p.Source == "tickflow" && shsz && p.Asset == model.AssetETF && p.Granularity == "snapshot"
	case "etf.reported_close":
		return p.Source == "tickflow" && shsz && p.Asset == model.AssetETF && p.Granularity == "day"
	case "etf.reported_quote":
		return (p.Source == "ashareapi" || p.Source == "tickflow") && shsz && p.Asset == model.AssetETF && p.Granularity == "snapshot"
	case "etf.reported_minute":
		return p.Source == "ashareapi" && shsz && p.Asset == model.AssetETF && p.Granularity == "minute"
	case "etf.reference":
		return p.Source == "quantsonar" && shsz && p.Asset == model.AssetETF && p.Granularity == "snapshot"
	case "index.reported_weights", "index.reported_bar":
		return (shsz || p.Venue == model.VenueBJSE) && p.Asset == model.AssetIndex && p.Granularity == "day" && p.Source == "quantsonar"
	case "sector.reported_quote", "sector.reported_daily", "sector.reported_minute", "sector.reported_board":
		grain := map[string]string{"sector.reported_quote": "snapshot", "sector.reported_daily": "day", "sector.reported_minute": "minute", "sector.reported_board": "snapshot"}
		return p.Source == "ashareapi" && p.Venue == "" && p.Asset == "" && p.Granularity == grain[p.Capability]
	case "sector.industry_flows", "sector.concept_flows":
		return p.Venue == "" && p.Asset == "" && p.Granularity == "day" && p.Source == "top369"
	case "sector.concepts", "sector.reported_metrics":
		return p.Venue == "" && p.Asset == "" && p.Granularity == "day" && p.Source == "quantsonar"
	case "sector.concept_members":
		return (p.Venue == "" || shsz || p.Venue == model.VenueBJSE) && p.Asset == model.AssetStock && p.Granularity == "day" && p.Source == "quantsonar"
	case "sector.industries":
		return (p.Venue == "" || shsz || p.Venue == model.VenueBJSE) && p.Asset == model.AssetStock && p.Granularity == "snapshot" && p.Source == "quantsonar"
	case "security.stock_reference":
		return (shsz || p.Venue == model.VenueBJSE) && p.Asset == model.AssetStock && p.Granularity == "snapshot" && p.Source == "quantsonar"
	case "margin.reported_detail":
		return (shsz || p.Venue == model.VenueBJSE) && p.Asset == model.AssetStock && p.Granularity == "day" && (p.Source == "quantsonar" || p.Source == "sparkdata")
	case "margin.reported_market":
		return (p.Venue == "" || shsz || p.Venue == model.VenueBJSE) && p.Asset == "" && p.Granularity == "day" && p.Source == "sparkdata"
	case "finance.reported_valuation", "flow.reported_security":
		return (shsz || p.Venue == model.VenueBJSE) && p.Asset == model.AssetStock && p.Granularity == "day" && p.Source == "quantsonar"
	case "finance.reported_forecast", "finance.reported_express", "finance.reported_indicators", "holder.reported_households", "finance.main_business", "finance.income_statement", "finance.cash_flow", "finance.balance_sheet":
		return (shsz || p.Venue == model.VenueBJSE) && p.Asset == model.AssetStock && p.Granularity == "report" && p.Source == "quantsonar"
	case "index.reported_quote":
		return shsz && p.Asset == model.AssetIndex && p.Granularity == "snapshot" && p.Source == "tickflow"
	case "index.rolling_days":
		return shsz && p.Asset == model.AssetIndex && p.Granularity == "day" && p.Source == "ashareapi"
	case "index.reported_intraday":
		return shsz && p.Asset == model.AssetIndex && p.Granularity == "minute" && p.Source == "ashareapi"
	case "index.reported_daily":
		return (shsz || p.Venue == model.VenueBJSE) && p.Asset == model.AssetIndex && p.Granularity == "day" && p.Source == "tickflow"
	case "index.list", "index.detail":
		return (shsz || p.Venue == model.VenueBJSE) && p.Asset == model.AssetIndex && p.Granularity == "snapshot" && p.Source == "tickflow"
	case "stock.reported_limit_list":
		return p.Source == "quantsonar" && p.Venue == "" && p.Asset == model.AssetStock && p.Granularity == "day"
	case "stock.reported_breadth":
		return p.Source == "ashareapi" && p.Venue == "" && p.Asset == model.AssetStock && p.Granularity == "snapshot"
	case "stock.reported_batch", "stock.reported_market", "security.stock_pools", "security.stock_pool_members":
		return p.Asset == model.AssetStock && p.Granularity == "snapshot" && p.Venue == "" && p.Source == "tickflow"
	case "calendar.trade_dates":
		return p.Source == "ashareapi" && p.Venue == "" && p.Asset == "" && p.Granularity == "day"
	case "stock.reported_minute_history":
		return p.Asset == model.AssetStock && p.Granularity == "minute" && (shsz || p.Venue == model.VenueBJSE) && p.Source == "tickflow"
	case "stock.reported_intraday":
		return p.Asset == model.AssetStock && p.Granularity == "minute" && (shsz || p.Venue == model.VenueBJSE) && (p.Source == "tickflow" || p.Source == "ashareapi")
	case "stock.latest_trades":
		return p.Asset == model.AssetStock && p.Granularity == "tick" && (shsz || p.Venue == model.VenueBJSE) && p.Source == "moomoo"
	case "stock.large_trades":
		return p.Asset == model.AssetStock && p.Granularity == "trade" && shsz && p.Source == "ashareapi"
	case "stock.opening_auction":
		return p.Asset == model.AssetStock && (shsz || p.Venue == model.VenueBJSE) && p.Source == "ashareapi" && (p.Granularity == "minute" || p.Granularity == "second" || p.Granularity == "snapshot")
	case "stock.reported_quote", "stock.reported_book":
		return p.Asset == model.AssetStock && p.Granularity == "snapshot" && ((shsz || p.Venue == model.VenueBJSE) && p.Source == "tickflow" || shsz && p.Source == "ashareapi")
	case "equity.unlock_outlook":
		return (shsz || p.Venue == model.VenueBJSE) && p.Asset == model.AssetStock && p.Granularity == "snapshot" && p.Source == "lixinger"
	case "holder.reported_numbers", "holder.reported_major", "holder.reported_unrestricted":
		return (shsz || p.Venue == model.VenueBJSE) && p.Asset == model.AssetStock && p.Granularity == "report" && p.Source == "lixinger"
	case "equity.reported_issuances", "security.reported_halts":
		return (shsz || p.Venue == model.VenueBJSE) && p.Granularity == "event" && p.Asset == model.AssetStock && p.Source == "sparkdata"
	case "equity.reported_buybacks":
		return shsz && p.Asset == model.AssetStock && p.Granularity == "event" && p.Source == "moomoo"
	case "equity.reported_major_changes", "equity.reported_executive_changes", "equity.reported_pledges", "equity.reported_allotments", "equity.capital_changes":
		return (shsz || p.Venue == model.VenueBJSE) && p.Asset == model.AssetStock && p.Granularity == "event" && p.Source == "lixinger"
	case "equity.reported_holder_trades", "equity.dividends", "finance.disclosure_dates":
		return (shsz || p.Venue == model.VenueBJSE) && p.Asset == model.AssetStock && p.Granularity == "event" && p.Source == "quantsonar"
	case "security.stock_list":
		return p.Venue == "" && p.Asset == model.AssetStock && p.Granularity == "snapshot" && (p.Source == "moneytree" || p.Source == "tickflow")
	case "security.stock_detail":
		return (shsz || p.Venue == model.VenueBJSE) && p.Asset == model.AssetStock && p.Granularity == "snapshot" && p.Source == "tickflow"
	case "subscription.quotes", "subscription.depth":
		return (shsz || p.Venue == model.VenueBJSE) && p.Asset == model.AssetStock && p.Granularity == "event" && p.Source == "tickflow"
	case "stock.trade_details":
		return shsz && p.Asset == model.AssetStock && p.Source == "ddbsample" && p.Granularity == "trade_detail"
	case "stock.factor_snapshot":
		return (shsz || p.Venue == model.VenueBJSE) && p.Asset == model.AssetStock && p.Granularity == "day" && p.Source == "moneytree"
	case "stock.daily_reference":
		return p.Venue == "" && p.Asset == model.AssetStock && p.Granularity == "day" && p.Source == "moneytree"
	case "stock.daily":
		return p.Asset == model.AssetStock && p.Granularity == "day" && (shsz || p.Venue == model.VenueBJSE) &&
			(p.Source == "moneytree" || p.Source == "tickflow")
	case "stock.reported_bars":
		return p.Asset == model.AssetStock && p.Venue == model.VenueBJSE && p.Source == "tickflow" &&
			(p.Granularity == "day" || p.Granularity == "week" || p.Granularity == "month")
	case "stock.bars":
		if p.Asset != model.AssetStock {
			return false
		}
		if p.Source == "ashareminute" {
			return (shsz || p.Venue == model.VenueBJSE) && p.Granularity == "1m"
		}
		return (shsz || p.Venue == model.VenueBJSE) && p.Source == "tickflow" && (p.Granularity == "week" || p.Granularity == "month")
	case "rate.reported_interest", "rate.reported_treasury":
		return p.Source == "lixinger" && p.Venue == "" && p.Asset == "" && p.Granularity == "day"
	case "macro.reported_money", "macro.reported_financing", "macro.reported_loans":
		return p.Source == "lixinger" && p.Venue == "" && p.Asset == "" && p.Granularity == "month"
	case "macro.releases":
		return p.Source == "nbs-rss" && p.Venue == "" && p.Asset == "" && p.Granularity == "event"
	case "etf.reported_basket":
		return shsz && p.Asset == model.AssetETF && p.Granularity == "day" && p.Source == "asharehub"
	case "etf.basket":
		return p.Asset == model.AssetETF && p.Granularity == "day" &&
			(p.Source == "s14" && p.Venue == model.VenueXSHG || (p.Source == "s15" || p.Source == "efunds100") && p.Venue == model.VenueXSHE)
	}
	return false
}

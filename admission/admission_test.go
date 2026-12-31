package admission_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func ExampleCatalog_Check() {
	policy := admission.Builtin()
	p := admission.Path{
		Source: "s15", Market: model.MarketCN, Venue: model.VenueXSHE,
		Capability: "calendar.sessions", Granularity: "day", Mode: admission.File,
	}
	// 先确认文件是本人手动取得、没有额外限制的非商业自用日历。
	d, err := policy.Check(p, admission.PersonalCalendar)
	fmt.Println(err == nil, d.Evidence)
	p.Mode = admission.Online
	_, err = policy.Check(p, admission.PersonalCalendar)
	fmt.Println(errors.Is(err, admission.ErrPending))
	// Output:
	// true docs/sources/access.md#s15
	// true
}

func TestCalendarScope(t *testing.T) {
	c := admission.Builtin()
	file := admission.Path{Source: "s15", Market: model.MarketCN, Venue: model.VenueXSHE, Capability: "calendar.sessions", Granularity: "day", Mode: admission.File}
	if d, err := c.Check(file, admission.PersonalCalendar); err != nil || d.Conditions == "" {
		t.Fatalf("日历文件缺少依据 %v %v", d, err)
	}
	for _, use := range []admission.Use{"", admission.PublishedStatistics, admission.OwnInputs} {
		if _, err := c.Check(file, use); !errors.Is(err, admission.ErrConditions) {
			t.Errorf("未符合用途 %q: %v", use, err)
		}
	}
	for key, change := range map[string]func(*admission.Path){
		"来源": func(p *admission.Path) { p.Source = "custom" },
		"市场": func(p *admission.Path) { p.Market = "HK" },
		"场所": func(p *admission.Path) { p.Venue = model.VenueXSHG },
		"资产": func(p *admission.Path) { p.Asset = model.AssetStock },
		"能力": func(p *admission.Path) { p.Capability = "stock.book" },
		"粒度": func(p *admission.Path) { p.Granularity = "minute" },
		"方式": func(p *admission.Path) { p.Mode = admission.Compute },
	} {
		path := file
		change(&path)
		if _, err := c.Check(path, admission.PersonalCalendar); !errors.Is(err, admission.ErrUnregistered) {
			t.Errorf("%s 越界: %v", key, err)
		}
	}
	if _, err := (admission.Catalog{}).Check(file, admission.PersonalCalendar); !errors.Is(err, admission.ErrUnregistered) {
		t.Errorf("零值清单: %v", err)
	}
}

func TestLocalInputsDoNotAuthorizeExternalData(t *testing.T) {
	c := admission.Builtin()
	p := admission.Path{Source: "s19", Market: model.MarketCN, Capability: "macro.pmi", Granularity: "month", Mode: admission.File}
	if _, err := c.Check(p, admission.PublishedStatistics); err != nil {
		t.Fatal(err)
	}
	p.Capability = "macro.money"
	if _, err := c.Check(p, admission.PublishedStatistics); !errors.Is(err, admission.ErrPending) {
		t.Errorf("第三方指标: %v", err)
	}
	input := admission.Path{Source: "local", Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Capability: "indicator.trend", Granularity: "day", Mode: admission.Compute}
	if _, err := c.Check(input, admission.OwnInputs); err != nil {
		t.Fatal(err)
	}
	input.Source, input.Mode = "s09", admission.Online
	if _, err := c.Check(input, admission.OwnInputs); !errors.Is(err, admission.ErrPending) {
		t.Errorf("上游行情: %v", err)
	}
}

func TestPersonalResearchIsLimitedToSpecificDailyPaths(t *testing.T) {
	c := admission.Builtin()
	p := admission.Path{Market: model.MarketCN, Asset: model.AssetStock, Capability: "stock.daily", Granularity: "day"}
	for _, tc := range []struct {
		source string
		mode   admission.Mode
		venue  model.Venue
	}{
		{"moneytree", admission.Online, model.VenueXSHE},
		{"moneytree", admission.Online, model.VenueXSHG},
		{"moneytree", admission.Online, model.VenueBJSE},
		{"tickflow", admission.Online, model.VenueXSHE},
		{"tickflow", admission.Online, model.VenueXSHG},
		{"tickflow", admission.Online, model.VenueBJSE},
		{"sh1", admission.File, model.VenueXSHG},
	} {
		p.Source, p.Mode, p.Venue = tc.source, tc.mode, tc.venue
		if d, err := c.Check(p, admission.PersonalResearch); err != nil || d.Role != admission.Primary {
			t.Fatalf("%v: %v", p, err)
		}
		for _, use := range []admission.Use{"", admission.OwnInputs, admission.PersonalCalendar} {
			if _, err := c.Check(p, use); !errors.Is(err, admission.ErrConditions) {
				t.Errorf("%v %q: %v", p, use, err)
			}
		}
		p.Venue = model.VenueBJSE
		if p.Source == "moneytree" || p.Source == "tickflow" {
			p.Venue = model.VenueCIBM
		}
		if _, err := c.Check(p, admission.PersonalResearch); !errors.Is(err, admission.ErrUnregistered) {
			t.Errorf("unexpected market: %v", err)
		}
	}
	p.Venue, p.Mode = model.VenueXSHG, admission.Online
	if _, err := c.Check(p, admission.PersonalResearch); !errors.Is(err, admission.ErrUnregistered) {
		t.Errorf("unexpected file download: %v", err)
	}
}

func TestNativeResearchBars(t *testing.T) {
	c := admission.Builtin()
	p := admission.Path{Source: "tickflow", Market: model.MarketCN, Asset: model.AssetStock, Capability: "stock.bars", Mode: admission.Online}
	for _, p.Venue = range []model.Venue{model.VenueXSHE, model.VenueXSHG, model.VenueBJSE} {
		for _, p.Granularity = range []string{"week", "month"} {
			if _, err := c.Check(p, admission.PersonalResearch); err != nil {
				t.Errorf("%v: %v", p, err)
			}
			if _, err := c.Check(p, ""); !errors.Is(err, admission.ErrConditions) {
				t.Errorf("unconfirmed %v: %v", p, err)
			}
		}
		p.Granularity = "1m"
		if _, err := c.Check(p, admission.PersonalResearch); !errors.Is(err, admission.ErrUnregistered) {
			t.Errorf("unexpected minute data: %v", err)
		}
	}
}

func TestDirectResearchScopes(t *testing.T) {
	c := admission.Builtin()
	for source, venue := range map[string]model.Venue{"s14": model.VenueXSHG, "s15": model.VenueXSHE} {
		p := admission.Path{Source: source, Market: model.MarketCN, Venue: venue, Asset: model.AssetETF, Capability: "etf.basket", Granularity: "day", Mode: admission.Online}
		if _, err := c.Check(p, ""); !errors.Is(err, admission.ErrConditions) {
			t.Fatalf("未确认用途 %v: %v", p, err)
		}
		if _, err := c.Check(p, admission.PersonalResearch); err != nil {
			t.Fatal(err)
		}
		paused, err := c.Disable(p, "hold", "复核清单下载条件")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := paused.Check(p, admission.PersonalResearch); !errors.Is(err, admission.ErrSuspended) {
			t.Fatal(err)
		}
		p.Mode = admission.File
		if _, err := paused.Check(p, admission.PersonalResearch); err != nil {
			t.Fatalf("直读暂停不应影响离线解析: %v", err)
		}
	}
	for _, tc := range []struct {
		source, capability, grain string
		want                      error
	}{
		{"ashareminute", "stock.bars", "1m", nil},
		{"ashareminute", "stock.bars", "5m", admission.ErrUnregistered},
		{"ashareminute", "stock.trades", "trade", admission.ErrUnregistered},
		{"s01", "stock.trades", "trade", admission.ErrSuspended},
		{"s04", "stock.bars", "1m", admission.ErrPending},
		{"s04", "stock.trades", "trade", admission.ErrPending},
		{"s10", "stock.bars", "5m", admission.ErrSuspended},
		{"s10", "stock.trades", "trade", admission.ErrSuspended},
	} {
		p := admission.Path{Source: tc.source, Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Capability: tc.capability, Granularity: tc.grain, Mode: admission.Online}
		if _, err := c.Check(p, admission.PersonalResearch); !errors.Is(err, tc.want) {
			t.Errorf("%v: %v, want %v", p, err, tc.want)
		}
	}
}

func TestDailyCandidatesStayClosed(t *testing.T) {
	c := admission.Builtin()
	p := admission.Path{Source: "longbridge", Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Capability: "stock.daily", Granularity: "day", Mode: admission.Online}
	d, err := c.Check(p, "authorized")
	if !errors.Is(err, admission.ErrPending) || d.Role != admission.Candidate || d.Reason == "" {
		t.Fatalf("候选日线 %v %v", d, err)
	}
	p.Venue = model.VenueBJSE
	if _, err := c.Check(p, "authorized"); !errors.Is(err, admission.ErrUnregistered) {
		t.Errorf("越市场 %v", err)
	}
	p.Source, p.Mode = "s23", admission.File
	if _, err := c.Check(p, admission.OwnInputs); !errors.Is(err, admission.ErrPending) {
		t.Errorf("文件条件 %v", err)
	}
	p.Mode = admission.Online
	if _, err := c.Check(p, admission.OwnInputs); !errors.Is(err, admission.ErrSuspended) {
		t.Errorf("自动下载 %v", err)
	}

	for _, d := range c.Entries() {
		if d.Mode == admission.Online {
			d.Status = admission.Approved
			d.RequiredUse = "authorized"
			if _, err := c.Check(d.Path, d.RequiredUse); err == nil {
				t.Errorf("修改返回值后开通了 %v", d.Path)
			}
		}
	}
}

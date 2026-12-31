package interaction

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

// Institution 是一条已披露的参会机构明细。只有明确的渠道机构 ID 可以用于去重。
// 未披露名称和编号时用 Anonymous 表示匿名条目，不记录人员信息。
type Institution struct {
	ID        string
	Name      string
	Anonymous bool
}

// Report 是某场调研的一次完整发布版本。原始记录和关联公告有各自的标识。
// Reported 只填原报参会机构数，不得以人数或可见行数代替。
type Report struct {
	Origin       content.Origin
	Previous     content.ID
	Announcement content.ID
	Method       string
	Place        string
	Reported     *int
	DetailStatus Status
	Details      []Institution
}

// Counts 只在一个场次的一个版本内统计。Rows = Identified + Repeated + Unidentified。
type Counts struct {
	Rows         int // 实际可见的原始明细行数。
	Identified   int // 有可靠编号的不同机构数。
	Repeated     int // 同场重复出现同一个可靠编号的额外行数。
	Unidentified int // 无编号行，含匿名及仅有名称的条目。
}

// Counts 不去除同名行，也不将不同场次的参与合并。
func (r Report) Counts() Counts {
	c := Counts{Rows: len(r.Details)}
	seen := map[string]bool{}
	for _, i := range r.Details {
		switch {
		case i.ID == "":
			c.Unidentified++
		case seen[i.ID]:
			c.Repeated++
		default:
			seen[i.ID] = true
			c.Identified++
		}
	}
	return c
}

// Session 记录接待日、证券和公司。ID 在同一渠道和证券内唯一，同一文件可记载多场。
type Session struct {
	ID         string
	Day        model.Date
	Instrument model.InstrumentID
	Company    string
	Reports    []Report
}

func (s Session) key() string {
	b, _ := json.Marshal([]any{s.Instrument, s.Reports[0].Origin.ID.Namespace, s.ID})
	return string(b)
}

// Visit 只保留查询时点已披露的调研版本。
type Visit struct {
	Session
	Security security.ID
}

// Key 是分页消费的场次键，机构或公告编号不代替场次。
func (v Visit) Key() string { return v.key() }

func (s Session) validate(a *Archive) error {
	if !a.matches(s.Instrument, s.Company, s.Day) || strings.TrimSpace(s.ID) == "" || len(s.Reports) == 0 {
		return model.ErrData
	}
	var last content.Origin
	seen := map[content.ID]bool{}
	for _, r := range s.Reports {
		if seen[r.Origin.ID] || r.Announcement != (content.ID{}) && r.Announcement.Validate() != nil {
			return model.ErrData
		}
		if err := validateVersion(a.Source, r.Origin, r.Previous, last); err != nil {
			return err
		}
		if earlier(r.Origin.Published, model.Publication{Day: s.Day, Zone: "Asia/Shanghai"}) {
			return model.ErrData
		}
		if err := r.checkDetails(); err != nil {
			return err
		}
		seen[r.Origin.ID] = true
		last = r.Origin
	}
	return nil
}

func (r Report) checkDetails() error {
	if r.DetailStatus == Denied && len(r.Details) > 0 {
		return model.ErrUnauthorized
	}
	if r.DetailStatus == SummaryOnly {
		if len(r.Details) > 0 {
			return model.ErrData
		}
	} else if !r.DetailStatus.valid() || r.DetailStatus == Complete && r.Details == nil {
		return model.ErrData
	}
	for _, i := range r.Details {
		if i.Anonymous != (i.ID == "" && i.Name == "") || i.ID != strings.TrimSpace(i.ID) || i.Name != "" && strings.TrimSpace(i.Name) == "" {
			return model.ErrData
		}
	}
	if r.Reported != nil {
		c := r.Counts()
		if *r.Reported < c.Identified || *r.Reported == 0 && c.Rows > 0 ||
			r.DetailStatus == Complete && (*r.Reported > c.Identified+c.Unidentified) {
			return model.ErrData
		}
	}
	return nil
}

// Surveys 返回接待日范围内已公布的调研记录。多场共享同一份公告时仍逐场返回。
func (idx *Index) Surveys(ctx context.Context, q Query) (model.Result[Visit], error) {
	v, err := idx.selectView(ctx, q, Survey)
	if err != nil {
		return model.Result[Visit]{}, err
	}
	var out result[Visit]
	for _, a := range v.archives {
		for _, s := range a.Sessions {
			if err := ctx.Err(); err != nil {
				return model.Result[Visit]{}, err
			}
			if !q.Dates.Contains(s.Day) {
				continue
			}
			if visible, err := s.Reports[0].Origin.VisibleAt(q.AsOf); !visible && err == nil {
				continue
			}
			id, err := v.resolve(ctx, s.Day, s.Instrument)
			if err != nil {
				return model.Result[Visit]{}, err
			}
			if id == "" {
				continue
			}
			row := v.visit(s, id)
			if len(row.Reports) == 0 {
				continue
			}
			if err := out.add(row); err != nil {
				return model.Result[Visit]{}, err
			}
		}
	}
	return out.finish(idx.source, v, func(s Visit) model.Date { return s.Day })
}

func (v *view) visit(s Session, id security.ID) Visit {
	row := Visit{Session: s, Security: id}
	row.Reports = nil
	matched := v.q.Institution == ""
	for _, r := range s.Reports {
		visible, err := r.Origin.VisibleAt(v.q.AsOf)
		if err != nil {
			v.issue(s.Day, model.NewError(model.ErrNotCovered, err))
			break
		}
		if !visible {
			break
		}
		if err := r.DetailStatus.failure(); err != nil {
			v.issue(s.Day, err)
		}
		if v.q.Institution != "" {
			if slices.ContainsFunc(r.Details, func(i Institution) bool { return i.ID == v.q.Institution }) {
				matched = true
			} else if r.DetailStatus == SummaryOnly || r.Counts().Unidentified > 0 {
				v.issue(s.Day, model.NewError(model.ErrNotCovered, nil))
			}
		}
		if r.Reported != nil {
			n := *r.Reported
			r.Reported = &n
		}
		r.Details = slices.Clone(r.Details)
		r.Origin = r.Origin.Clone()
		row.Reports = append(row.Reports, r)
	}
	if !matched {
		row.Reports = nil
	}
	return row
}

// Package interaction 从获准在本地使用的记录回放投资者问答和机构调研。
// 不连接互动平台，不提交问题或回复。
package interaction

import (
	"crypto/sha256"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

// Kind 区分问答和机构调研。
type Kind string

const (
	QA     Kind = "qa"     // 问题、答复及各自修订。
	Survey Kind = "survey" // 机构调研活动记录。
)

// Status 是渠道对一个日期窗口、一组回复或一份机构明细的披露范围。
type Status string

const (
	Complete    Status = "complete"  // 明确完整，允许零条。
	Partial     Status = "partial"   // 已知部分可用，完整性未获证明。
	Truncated   Status = "truncated" // 已知缺页或原报总数大于实际取得数量。
	Denied      Status = "denied"    // 无权使用该层数据。
	SummaryOnly Status = "summary"   // 仅有调研汇总。
)

func (s Status) valid() bool {
	return s == Complete || s == Partial || s == Truncated || s == Denied
}

func supports(k Kind, venue model.Venue) bool {
	switch k {
	case QA:
		return venue == model.VenueXSHG || venue == model.VenueXSHE
	case Survey:
		return venue == model.VenueXSHG || venue == model.VenueXSHE || venue == model.VenueBJSE
	}
	return false
}

// Archive 对应单一渠道、场所及日期窗口。按 Kind 只使用 Questions 或 Sessions。
// Through 限定可确认的公开时间上界，Total 是原渠道该窗口的唯一问题数或场次数。
type Archive struct {
	Kind      Kind
	Source    string
	Venue     model.Venue
	Dates     model.DateRange
	Status    Status
	Through   time.Time
	Total     *int
	Questions []Question
	Sessions  []Session
}

// Index 是一份不可变的文件档案和证券目录。
type Index struct {
	source    string
	directory *security.Directory
	archives  []Archive
	snapshot  string
}

// Read 只接受不含问答正文的元数据。文件是单个 JSON 数组，每个元素为 Archive。
func Read(source string, input io.Reader, directory *security.Directory) (*Index, error) {
	return read(source, input, directory, false)
}

// ReadWithText 另允许导入自有或明确获准在本地读取的问答文字。调用者负责核实每个版本的权限。
// 该入口不处理网络获取、展示、归档或转发授权。
func ReadWithText(source string, input io.Reader, directory *security.Directory) (*Index, error) {
	return read(source, input, directory, true)
}

func metadata(source string, dates *model.DateRange) model.Provenance {
	return model.Provenance{Source: source, Method: model.MethodFile, Origin: model.OriginDerived, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: model.MarketCN, Dates: dates}}
}

func read(source string, input io.Reader, directory *security.Directory, text bool) (*Index, error) {
	if input == nil || directory == nil || metadata(source, nil).Validate() != nil {
		return nil, model.ErrInvalidRequest
	}
	raw, err := io.ReadAll(input)
	if err != nil {
		return nil, model.NewError(model.ErrTransport, err)
	}
	if !utf8.Valid(raw) {
		return nil, model.ErrParse
	}
	idx := &Index{source: source, directory: directory}
	if err := strictjson.Decode(raw, &idx.archives); err != nil {
		return nil, model.NewError(model.ErrParse, err)
	}
	if len(idx.archives) == 0 {
		return nil, model.ErrData
	}
	idx.snapshot = fmt.Sprintf("%x", sha256.Sum256(raw))
	for i := range idx.archives {
		if err := idx.archives[i].prepare(text); err != nil {
			return nil, fmt.Errorf("archive %d: %w", i, err)
		}
	}
	slices.SortStableFunc(idx.archives, func(a, b Archive) int { return strings.Compare(string(a.Dates.Start), string(b.Dates.Start)) })
	return idx, nil
}

func (a *Archive) prepare(text bool) error {
	if !supports(a.Kind, a.Venue) || metadata(a.Source, &a.Dates).Validate() != nil || !a.Status.valid() ||
		a.Status == Complete && a.Through.IsZero() || a.Total != nil && *a.Total < 0 ||
		a.Kind == QA && a.Sessions != nil || a.Kind == Survey && a.Questions != nil {
		return model.ErrData
	}
	if a.Status == Denied {
		if len(a.Questions)+len(a.Sessions) > 0 {
			return model.ErrUnauthorized
		}
		return nil
	}
	if a.Kind == QA && a.Questions == nil || a.Kind == Survey && a.Sessions == nil {
		return model.ErrData
	}
	seen := map[string]bool{}
	for i, r := range a.Questions {
		if err := r.validate(a, text); err != nil {
			return fmt.Errorf("question %d: %w", i, err)
		}
		seen[r.key()] = true
	}
	for i, r := range a.Sessions {
		if err := r.validate(a); err != nil {
			return fmt.Errorf("session %d: %w", i, err)
		}
		seen[r.key()] = true
	}
	if a.Total != nil {
		if len(seen) > *a.Total {
			return model.ErrData
		}
		if len(seen) < *a.Total {
			a.Status = Truncated
		}
	}
	return nil
}

func (a *Archive) matches(inst model.InstrumentID, company string, day model.Date) bool {
	return inst.Validate() == nil && inst.Asset == model.AssetStock && inst.Venue == a.Venue && strings.TrimSpace(company) != "" && a.Dates.Contains(day)
}

// 明确的逆序不接受。日期级披露相互重叠时，版本先后由原始引用关系决定。
func earlier(first, second model.Publication) bool {
	i, err := model.LatestPublished([]model.VersionTimes{{Published: first}, {Published: second}})
	return err == nil && i == 1
}

func validateVersion(source string, current content.Origin, previous content.ID, last content.Origin) error {
	if current.ID.Namespace != source || previous != last.ID || earlier(current.Published, last.Published) {
		return model.ErrData
	}
	return current.Validate()
}

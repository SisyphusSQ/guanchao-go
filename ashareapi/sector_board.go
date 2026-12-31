package ashareapi

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// SectorBoard 是已获权的当期板块行情整表，按响应体积计费。
const SectorBoard Product = "sector_board"

// SectorBoardQuery 的 CheckCodes 只在本地标出缺报，不能改变查询范围或费用。
// 传空列表也请求整表，不宣称已覆盖所有板块。
type SectorBoardQuery struct {
	CheckCodes []string
}

// SectorBoardRow 的 Position 从 1 开始，只表示原表行序。Conflict 标记同码多行。
// 资金、成交、换手率均保留原数，无单位映射。显示文本不进入默认序列化。
type SectorBoardRow struct {
	AccountDelivery
	Position                                int
	Conflict                                bool
	Code, Zone                              string
	Name, RawUpCount, RawLeader             string `json:"-"`
	ChangePercent                           *model.Decimal
	RawMainNet, RawMainNet5D, RawMainNet20D *model.Decimal
	RawMainInflow, RawMainOutflow           *model.Decimal
	RawTurnover, RawTurnoverRate            *model.Decimal
}

// String 不向诊断输出传递付费榜单。
func (SectorBoardRow) String() string { return "ashareapi.SectorBoardRow" }

// GoString 同样不展开榜单。
func (v SectorBoardRow) GoString() string { return v.String() }

// ErrSectorBoardScope 表示未核实板块榜范围、并列规则或数值名次。
var ErrSectorBoardScope = errors.New("ashareapi: unverified sector board scope and ranking")

func (q SectorBoardQuery) describe() (guanchao.Scope, error) {
	seen := make(map[string]bool, len(q.CheckCodes))
	for _, code := range q.CheckCodes {
		if !sectorCode.MatchString(code) || seen[code] {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		seen[code] = true
	}
	return guanchao.Scope{Market: model.MarketCN, Granularity: "snapshot"}, nil
}

var sectorBoardEP = guanchao.NewEndpoint[SectorBoardQuery, SectorBoardRow]("sector.reported_board", SectorBoardQuery.describe)

// SectorBoardEndpoint 按来源行序读取板块榜，不用家数、金额或代码推测排名和分类。
func SectorBoardEndpoint() *guanchao.Endpoint[SectorBoardQuery, SectorBoardRow] {
	ep := *sectorBoardEP
	return &ep
}

func (a *account) registerSectorBoard(c *guanchao.Client) error {
	scope, _ := SectorBoardQuery{}.describe()
	return guanchao.RegisterFor(c, SectorBoardEndpoint(), Source, model.MethodOnline, []guanchao.Scope{scope}, builtin.Bind(Source, model.MethodOnline, a.sectorBoard), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

func (a *account) sectorBoard(ctx context.Context, q SectorBoardQuery, cursor string) (guanchao.Page[SectorBoardRow], error) {
	var page guanchao.Page[SectorBoardRow]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	raw, err := a.read(ctx, "sector", nil)
	out := &page.Result
	out.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionUnknown, Coverage: model.Coverage{Market: model.MarketCN}}
	if errors.Is(err, model.ErrNotCovered) && !errors.Is(err, model.ErrRateLimited) {
		out.Completeness = model.NotCovered
		return page, nil
	}
	if err != nil {
		return page, err
	}
	var rows []json.RawMessage
	if json.Unmarshal(raw.Structured, &rows) != nil {
		return page, raw.rejected(model.ErrProtocol)
	}
	out.Meta.Collected = &raw.Received
	if raw.limited() {
		sectorGap(out, "availability", model.ErrRateLimited, nil)
	}
	if raw.ServiceStale || raw.Degraded {
		sectorGap(out, "cache", model.ErrNotCovered, nil)
	}
	switch string(raw.RangeCapped) {
	case "", "false", "null":
	default:
		sectorGap(out, "window", model.ErrNotCovered, guanchao.ErrTruncated)
	}
	if len(rows) == 0 {
		out.Completeness = model.NotCovered
		if len(out.Failures) > 0 {
			out.Completeness = model.Failed
			sectorGap(out, "board", model.ErrNotCovered, nil)
		}
		return page, nil
	}
	seen := make(map[string]int, len(rows))
	for i, row := range rows {
		if err := ctx.Err(); err != nil {
			return guanchao.Page[SectorBoardRow]{}, err
		}
		v := SectorBoardRow{AccountDelivery: raw.AccountDelivery, Position: i + 1, Zone: sectorZone}
		if !v.decode(row, out) {
			continue
		}
		if j, ok := seen[v.Code]; ok {
			v.Conflict = true
			out.Records[j].Value.Conflict = true
			sectorGap(out, v.Code, model.ErrData, guanchao.ErrKeyConflict)
		} else {
			seen[v.Code] = len(out.Records)
		}
		out.Records = append(out.Records, model.Record[SectorBoardRow]{Value: v})
	}
	for _, code := range q.CheckCodes {
		if _, ok := seen[code]; !ok {
			sectorGap(out, code, model.ErrNotCovered, nil)
		}
	}
	out.Completeness = model.Partial
	if len(out.Records) == 0 {
		out.Completeness = model.Failed
		return page, nil
	}
	sectorGap(out, "board", model.ErrNotCovered, ErrSectorBoardScope)
	sectorGap(out, "basis", model.ErrNotCovered, ErrSectorBasis)
	sectorGap(out, "time", model.ErrNotCovered, model.ErrTimeUncertain)
	sectorGap(out, "units", model.ErrNotCovered, model.ErrUnitMismatch)
	return page, nil
}

func (v *SectorBoardRow) decode(row json.RawMessage, out *model.Result[SectorBoardRow]) bool {
	var fields map[string]json.RawMessage
	prefix := "row." + strconv.Itoa(v.Position)
	if json.Unmarshal(row, &fields) != nil || json.Unmarshal(fields["code"], &v.Code) != nil || !sectorCode.MatchString(v.Code) {
		sectorGap(out, prefix+".code", model.ErrProtocol, nil)
		return false
	}
	text := func(key string) string {
		b := fields[key]
		var s string
		if len(b) > 0 && json.Unmarshal(b, &s) != nil {
			sectorGap(out, prefix+"."+key, model.ErrProtocol, nil)
			return ""
		}
		if strings.TrimSpace(s) == "" {
			sectorGap(out, prefix+"."+key, model.ErrNotCovered, nil)
			return ""
		}
		return s
	}
	number := func(key string) *model.Decimal {
		s := text(key)
		if s == "" {
			return nil
		}
		n, err := model.ParseDecimal(s)
		if err != nil {
			sectorGap(out, prefix+"."+key, model.ErrParse, model.ErrInvalidValue)
			return nil
		}
		return &n
	}
	v.Name, v.RawLeader, v.RawUpCount = text("name"), text("leader"), text("upCount")
	v.ChangePercent = number("changePct")
	v.RawMainNet, v.RawMainNet5D, v.RawMainNet20D = number("mainNetInflow"), number("mainNetInflow5d"), number("mainNetInflow20d")
	v.RawMainInflow, v.RawMainOutflow = number("mainInflow"), number("mainOutflow")
	v.RawTurnover, v.RawTurnoverRate = number("turnover"), number("turnoverRate")
	return true
}

# 选择、暂停和恢复单条来源

本页保留调查时的条件和证据。按具体版本选源时先核对[当前实现与缺口](../capabilities/m2-coverage.md)、[产品许可](m2-access.csv)及[实测日期与范围](m2-quality.csv)。

2026-12-30（上海） · TOO-943 · [按产品查条件](m2-access.csv) · [比较质量](m2-quality.md) · [隔离演练](#drill)

**先关闭受影响的操作，保留其他已核准的路径。** 例如沪市股票日线字段改变时，只暂停该产品在沪市的日线读取。若同一账号被撤权，停止所有依赖该权限的市场和操作。深市或其他产品能否继续，只看它们的授权和技术依赖是否仍独立成立。

## 选用前逐项核实

1. 按 [任务](m2-data.csv) 筛出 `related_demand` 包含该编号的[产品](m2-access.csv)。按 `path` 查实际产品、合约、身份、地区、市场与部署方式。个人服务器定时使用须同时满足 `server` 和 `scheduled`，推送另查 `streaming`。核实配额、并发、留存、展示和转发。`需权` 必须有本人对应权益，`待核` 和 `暂停` 均不发起访问。逐行补件见 `boundary_and_recovery`。
2. 筛除缺少所需字段、范围、时效或完整性证据的产品。先看[官方机器接口与正式文件](m2-free.md)，再看免费免注册、免费注册、付费和用户自有输入。同等条件优先免费。付费、开通、接受协议、提供凭据由使用者自行决定。产品顺序不能直接写成运行时的尝试顺序。
3. 对照实际安装版的[内置准入](admission.md)、[客户端](../client.md)、[能力说明](../capabilities/matrix.md)及[验收记录](../acceptance.md)。`admission.Builtin().Check(path, use)` 核声明与用途，`guanchao.Check` 另核端点、注册项与请求范围。M2 提供环境声明的版本还应使用 `WithEnvironment` 和 `Discover` 核对环境。例如定时后台要求 `Server | Scheduled`，不能沿用默认本机声明。v0.1.0 无环境选项。
4. 由调用方显式给出 `Selection`，确认真实用途后才传 `Use`。内置路径不能通过改名、外部适配器、旧客户端、文件转发或更换账号恢复。`Approved` 只代表该路径的准入条件，不能证明实现可用或已验收。同一产品的其他市场、粒度和方式逐项判断。

## 何时停止

按[错误分类](../results.md)检查全部原因和局部结果。拒权、限额或取消与其他错误同时出现时，不能按其中的超时转入重试或换源。

| 触发及证据 | 立即处理 | 重新评估的条件 |
| --- | --- | --- |
| 规则改变、协议到期、用途存疑、证据失联或冲突 | 关闭受影响的身份、产品、环境和操作。缺有效依据的列为待核。已有限制或失效证据的暂停，确认授权撤销时撤销对应准入 | 核实新条款生效时间、服务主体、SDK 发布及使用者程序访问两方面的依据。按许可复查历史缓存、显示、保留或删除义务 |
| HTTP 401、403、业务拒权、账号或频道撤权 | `model.ErrUnauthorized` 即停，禁止自动重试、改出口或切候选。停止对应凭据的受限操作，拒绝的范围不能记为完整空集 | 本人重新确认账号有效、区域、频道和费用权益，合法更新凭据。重新检查产品准入，不能用换号或旧会话规避 |
| `ErrRateLimited`、`ErrQuota` 或明确冷却提示 | 按[来源及预算](../transport.md)等待或退出，汇总同账号或共享 IP 用量。配额用尽不切账号，不用其他产品代扣 | 额度与冷却窗口均恢复且总截止时间允许。来源禁重试时结束本次调用 |
| 字段漂移、单位或复权基准改变、来源身份异常 | 拒用错误行或无法界定的整批。停止同格式后续读取，保留脱敏错误和最后可确认位置。检查其他路径是否共享同一格式 | 用新版规格、允许的原件和独立复算验证字段、版本、精度与时间。切换版本前处理不兼容的续点及旧结果 |
| 内容撤回、修订或失效 | 先停用相应内容及依赖的派生结果，记撤回和收到的实际时刻。若无法辨认受影响条目，暂停相应数据集。按授权要求处置原件 | 核实撤回对象及替代版本、生效时间和首次可知时间。重算受影响范围并保留允许公开的变更摘要。无替代时保持缺口 |
| 部分成功、缺报、截断或未覆盖 | 单列有效范围与失败项。缺页不能当作完整，缺数不能填零。未知延迟不能据接收时间补算。取消后停止发送 | 仅在原授权和相同快照内从最后确认的[续点](../pagination.md)恢复。续点或快照不兼容时，另建独立批次核对全窗 |

## 如何隔离

- **内置路径**的 `admission.Path` 精确键为 `Source / Market / Venue / Asset / Capability / Granularity / Mode`，例如 `tickflow / CN / XSHG / stock / stock.daily / day / online`。先阻止新请求。对已获准的键调用 `Catalog.Disable` 并核对返回错误，将收窄后的快照经 `guanchao.WithCatalog` 传给新客户端。已有待核、暂停或撤销路径继续关闭，不需要重复停用。
- **用途和账号**单独限制。`Use` 是声明检查条件，账号、资源参数、运行环境不在上述七项键内。只停某个实例或用途时，在该调用入口停止派发并替换对应客户端。若两个产品落到同一准入键且没有可靠的区分方式，关掉该键下所有受影响操作。例如 `mt-day` 与 `mt-history` 的沪市原价日线共享键，不能仅凭表中的不同产品名声称已拆开。
- **旧实例**保持原快照。调用方取消受影响的在途上下文，停止相应调度和订阅，避免继续复用旧客户端、未核实的下载地址或旧凭据。替换实例后仍要沿用共享额度记录，重建客户端不会重置服务方限额。用户自有适配器在应用侧禁用相应注册与调用，内置清单不会代管其权限。
- **替代来源**需独立核权和重新选择。[显式策略](../fallback.md)仅适用于调用方预先许可、允许从头读取、没有部分成果的暂时超时或符合契约的临时传输失败。切换双方还须能提供匹配的业务版本、复权基准、时点、单位、币种和时效。保留每次尝试、拒选、原始失败分类与最终来源。不得把原来源的游标、已收页面或缺失字段移到另一来源。指标依赖日量时应先参考[双源量差](m2-quality.md#paired)。拒权、暂停、协议错误和限流都不能触发替代。

## 恢复与对外说明

1. 从该行 `evidence` 和[原审记录](access.md#开关复核与公开材料)回查旧结论、旧版 `Revision`、最后有效输入和未完成区间。核实上表所列恢复条件以及授权、账号和输入版本，任何一项未满足都维持该范围关闭。
2. 应用侧暂停只能从当前已复核、仍获准的内置快照重建。逐项重新施加其他有效暂停，检查旧限制没有因重建丢失。不能通过修改 `Entries()` 副本打开通道。维护者变更内置状态须更新[声明](../../admission/builtin.go)或[限制](../../admission/restrictions.go)，保留原结论、原因、新版本、审核日期和证据入口。复核撤销后仍缺依据时保持关闭。
3. 先断网验证错误、发送次数和相邻市场隔离。恢复真实访问资格后，在获准环境以独立模块核对目标版本的正常输入、异常边界、缺失与独立参照。定时或持续推送分别重验真实运行。实际验证前写明未执行、未覆盖、部分通过或外部受阻。
4. 同步[支持范围](../capabilities/matrix.md)、[来源声明](admission.md)、[质量记录](m2-quality.csv)、领域说明、示例与[变更记录](../../CHANGELOG.md)。保留事项编号、旧版和新提交、影响市场与用途、开始与恢复时间、故障分类、证据摘要、需补窗口及替代限制。按[公开材料边界](access.md#开关复核与公开材料)排除凭据、私有标识、原始载荷和受限文件。

历史起点 [v0.1.0](https://github.com/SisyphusSQ/guanchao-go/releases/tag/v0.1.0) 可按[原版发行记录](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/docs/release.md)核至 `7a1dfebe0389d1f6e607c4869a4620f4dc11cbd8` 和模块摘要。保留既有标签和[当时的准入记录](https://github.com/SisyphusSQ/guanchao-go/blob/v0.1.0/docs/sources/admission.md)。旧版允许过的路径仍须满足今天的使用条件。暂停、修复和恢复记录各自保留，打标和发布另行授权。

<a id="drill"></a>
## 隔离演练

2026-12-30，外部 Go 1.25.0 模块，darwin/arm64，`GOWORK=off`、`CGO_ENABLED=0`，依赖已缓存，断开模块代理。以下用例分别使用正式 v0.1.0（无替换）与开发提交 `28426769a6f38d5207d034f9c0b1633e9d091bb9` 的本地替换。两组均通过。输入和 HTTP 响应均为合成，市场与日期仅测试路由。没有使用账号、访问上游、改动内置准入或实测服务器。`drill-1`、`drill-2` 只影响本次内存快照。

| 操作 | 两个版本共同观测 |
| --- | --- |
| 暂停沪市，同客户端分别读沪深日线 | 沪市 `ErrSuspended` 和 `ErrUnsupported`，传输 0 次。深市传输 1 次，返回 1 行 |
| 另一个模拟客户端在深市收到 403 | `ErrUnauthorized`，主源传输 1 次，轨迹 1 项，`RejectTrigger`，未评估候选。`fixture` 是用于观察是否进入候选检查的标识 |
| 模拟沪市完成复核，同时维持深市暂停 | 新客户端沪市 1 次成功，深市 0 次。原客户端仍暂停沪市 |

复制以下内容到已引用对应版本的独立 Go 模块的 `isolation_test.go`，在其目录执行 `GOWORK=off CGO_ENABLED=0 go test -v -run '^TestIsolation$' .`。需另查[带可用候选的拒权用例](../../examples/fallback/main_test.go)和[临时故障选择顺序](../../fallback_test.go)时，用所选源码版本的测试。

```go
package isolation

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

func TestIsolation(t *testing.T) {
	sh := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: "600008"}
	sz := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000008"}
	src := gc.Selection{Source: tickflow.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	path := admission.Path{Source: src.Source, Market: sh.Market, Venue: sh.Venue, Asset: sh.Asset,
		Capability: "stock.daily", Granularity: "day", Mode: admission.Online}
	base := admission.Builtin()
	hold, err := base.Disable(path, "drill-1", "演练沪市字段变动")
	if err != nil {
		t.Fatal(err)
	}
	client := func(cat admission.Catalog, reply providertest.Reply) (*gc.Client, *providertest.Recorder) {
		r := providertest.NewRecorder(time.Unix(0, 0), reply)
		c, err := tickflow.NewClient(tickflow.Config{Transport: r, ConfirmedCNY: []model.InstrumentID{sh, sz}}, gc.WithCatalog(cat))
		if err != nil {
			t.Fatal(err)
		}
		return c, r
	}
	row := func(code string) providertest.Reply {
		const body = `{"data":{"%s":{"timestamp":[1704124800000],"open":[10],"high":[11],"low":[9],"close":[10],"volume":[1],"amount":[1000]}}}`
		return providertest.Reply{Status: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: fmt.Sprintf(body, code)}
	}
	date := model.Date("2024-01-02")
	q := stock.DailyRequest{ID: sh, Dates: model.DateRange{Start: date, End: date}, Expected: []model.Date{date}}
	read := func(c *gc.Client, id model.InstrumentID) error {
		req := q
		req.ID = id
		out, err := stock.QueryDaily(t.Context(), c, src, req)
		if err == nil && (out.Result.Completeness != model.Complete || len(out.Result.Records) != 1 || out.Result.Records[0].Value.ID != id) {
			t.Fatal("结果不完整")
		}
		return err
	}
	c, r := client(hold, row("000008.SZ"))
	if err := read(c, sh); !errors.Is(err, admission.ErrSuspended) || !errors.Is(err, model.ErrUnsupported) || len(r.Calls()) != 0 {
		t.Fatal("暂停未生效")
	}
	if err := read(c, sz); err != nil || len(r.Calls()) != 1 {
		t.Fatal("误停深市", err)
	}
	t.Log("暂停快照，沪市 0 次，深市 1 次成功")

	denied, d := client(hold, providertest.Reply{Status: 403})
	q.ID = sz
	policy := gc.FallbackPolicy{On: []model.ErrorKind{model.ErrTimeout, model.ErrTransport},
		Candidates: []gc.FallbackCandidate{{Selection: gc.Selection{Source: "fixture", Method: model.MethodCustom}, Authorized: true}}}
	trace, err := gc.QueryWithFallback(t.Context(), denied, stock.DailyEndpoint(), src, q, policy)
	if !errors.Is(err, model.ErrUnauthorized) || len(d.Calls()) != 1 || len(trace.Attempts) != 1 || trace.Stopped != gc.RejectTrigger {
		t.Fatal("拒权处理错误")
	}
	t.Log("拒权 1 次，未重试，未评估候选")

	// 仅模拟已完成复核，用新版获准声明重建，并继续执行其他暂停项。
	path.Venue = sz.Venue
	recovered, err := admission.Builtin().Disable(path, "drill-2", "演练深市拒权")
	if err != nil {
		t.Fatal(err)
	}
	fresh, n := client(recovered, row("600008.SH"))
	if err := read(fresh, sh); err != nil || len(n.Calls()) != 1 {
		t.Fatal("沪市未恢复", err)
	}
	if err := read(fresh, sz); !errors.Is(err, admission.ErrSuspended) || len(n.Calls()) != 1 {
		t.Fatal("丢失深市暂停")
	}
	if err := read(c, sh); !errors.Is(err, admission.ErrSuspended) || len(r.Calls()) != 1 {
		t.Fatal("旧快照失效")
	}
	t.Log("新快照，沪市 1 次成功，深市 0 次。原快照仍停沪市")
}
```

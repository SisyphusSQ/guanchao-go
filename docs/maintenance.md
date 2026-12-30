# 来源维护与发行回读

本页供维护者处理上游变化、资料更正和版本问题。操作由维护者在已有权限内执行。SDK 不在后台巡检，不托管账号，不代签协议。发行状态见[版本核对](release.md)。

## 定位变化

开发版按[产品、权限和受影响路径](sources/m2-recovery.md)处理。先确认停止范围，保存上次成功版本、首次异常和恢复时刻。凭据到期或账号撤权时，暂停所有依赖同一权益的操作，包括订阅和运行中的批量任务。其他已独立核准的产品可继续。只在权益重新确认、旧连接已退出、凭据已由调用方安全替换且限额允许时重建客户端。权限发生变化时隔离旧续点和结果。

先保存可公开的最小记录。包括模块版本或完整提交、准入版本、来源和访问方式、市场、场所、能力、粒度、业务日期、查询可知时点、成功范围、失败类别及影响。凭据、私有游标、真实响应、受限文件、内部位置和含签名的 URL 不进入工单、仓库或日志。

| 发现 | 处理和恢复依据 |
| --- | --- |
| 授权撤回、用途变更、限制不明、拒权 | 停止该路径，核清适用地区、许可、调用和保存范围。保留 `ErrUnauthorized` 或准入原因，不重试拒权，不转发或换源规避 |
| 限流、超时、临时中断 | 区分调用方取消、传输故障和上游额度。按[请求策略](transport.md)限制并发和重试。仅在独立授权和[显式策略](fallback.md)均满足时对可重试原因选择等价来源 |
| 字段消失、类型改变、单位或日期含义变化 | 暂停受影响的映射，对比上游指定版本的规范及允许核验的原件。用合成输入重现，修正解析和字段字典。恢复前另以合法材料核对口径 |
| 分页缩短、上限改变、重复键、快照改变 | 核实声明总量、窗口和身份键。保留现有失败和未确认页。不能跨快照拼接，把旧续点当作“已读完”或将重复冲突静默去重 |
| 实报更正或撤销 | 区分业务生效、首次公开与本次更正时刻。保留原始版本和替代关系，按可知截止时间重算受影响区间 |
| 固定教学档案或历史快照变化 | 对照 [分笔目录与 CSV 摘要](stock-intraday.md#dolphindb-教学样本核查) 或 [分钟快照](ashareminute.md)。分段请求改回整包、拒绝访问、长度、摘要或 CRC 不符时停止读取。保留原版本和实际错误，不跟随未知跳转或放宽校验 |

每次准备变更来源、接到告警或准备候选时，比对[来源证据](sources/access.md)、[内置声明](../admission/builtin.go)、[限制清单](../admission/restrictions.go)与[能力表](capabilities/matrix.md)。核对字段名之外还要查分母、复权、交易阶段、时区、计量单位、缺失值、发布频率和抓取限制。发现新增字段时先判断是否影响现有含义。来源无法核实时保持待核或暂停。

## 暂停一条已准入路径

以深市个人日历为例。应用持有正在使用的 `policy`，来自 `admission.Builtin()` 并包含已有的本地暂停。下例返回更新后的清单和一个空客户端。暂停失败时返回原清单，不切换客户端。

```go
func pauseCalendar(policy admission.Catalog) (admission.Catalog, *guanchao.Client, error) {
    path := admission.Path{
        Source: "s15", Market: model.MarketCN, Venue: model.VenueXSHE,
        Capability: "calendar.sessions", Granularity: "day", Mode: admission.File,
    }
    next, err := policy.Disable(path, "hold-2", "文件适用范围待核")
    if err != nil {
        return policy, nil, err
    }
    return next, guanchao.NewClient(guanchao.WithCatalog(next)), nil
}
```

1. 先停止旧实例接收受影响的新请求。按权限和故障性质取消在途调用或等待其结束。禁用快照不影响已发出的请求、其他进程或之前导入的对象。同步隔离相关缓存与下游计算。
2. 使用完整的 `Path`、新的非空版本和脱敏原因。`Disable` 失败时返回旧快照，不能据此声称暂停成功。保存新的策略，按账号重建客户端和路由。注册声明仍可列出，实际用 `guanchao.Check` 判断准入。
3. 直接读取文件的调用方要在打开前调用当前的 `next.Check(path, use)`，错误时停止。`szse.Check` 与已构造的日历不会继承客户端的本地暂停。自定义 Provider 由应用另行停用。
4. 核对暂停项匹配 `admission.ErrSuspended`，客户端拒绝分派，未发出外部请求或推进续点。独立检查仍应可用的其他路径。若需在项目中默认停用，按[关闭与恢复流程](sources/admission.md#关闭与恢复)修订准入版本、限制依据和用户文档。
5. 恢复前复核最新许可和实际规格，修复受影响的路径并确认合法样本结果。用已核准的新基线重建策略，逐项重放其他仍有效的暂停，再重建客户端。不得复制旧的宽松策略覆盖其他限制。

本地合成演练中，先停用另一条日历路径，再暂停此路径。新实例的检查、单页、全量、批量、显式换源和流式入口均拒绝，旧实例仍可读三行。重新建立策略时保留另一项暂停。在相同输入上接续第一天的确认进度，只交付余下两天。该演练没有访问交易所或证明文件权限。

[单日明细](sources/access.md#ddbsample)的路径使用 `Source: ddbsample.Source`、`Market: model.MarketCN`、`Venue: model.VenueXSHE` 或 `model.VenueXSHG`、`Asset: model.AssetStock`、`Capability: "stock.trade_details"`、`Granularity: "trade_detail"` 和 `Mode: admission.Online`。若上游更换整个 ZIP，需要分别暂停两个场所。用 `ddbsample.NewClient(guanchao.WithCatalog(next))` 应用新清单。重新准入时确认下载条件、目录版本和成员身份，再核对明细原文、同秒行数、单位、实报零及缺失标记。仍缺序号或独立汇总时继续标为未知，不影响基础读取。

在线产品的 `Catalog.Disable` 同样需要准确路径。重建时保留原来的 `WithEnvironment`，将 `WithCatalog(next)` 传给相应构造器。用 `Discover` 检查被停用条目的错误，再用具体请求执行 `Check`。若账号被撤销，逐项停用受影响路径，并关闭账号传输和[原生订阅](subscription.md)。已签发 URL、已建连接或外部客户端需要在各自持有方处理。

## 续取和纠错

- 每个账号隔离凭据、传输、客户端、缓存和续点。`Pagination.Version` 加入非敏感的配置代号、权限范围版本、快照约定和业务键版本。不要使用令牌或真实账号。SDK 无法从请求中自动判断操作者已换账号，错误复用版本时甚至可能直接读到旧的完成标记。
- 只有请求条件、授权范围、输入版本和业务键一致时才能从最后确认页继续。中断页先核对 `Pending`，只有消费成功才提交业务数据与续点。游标失效、输入改变或换账号时保留旧证据，另建消费批次。参见[分页与恢复](pagination.md)。
- 本地双配置演练中，第一组第二页拒权只发送一次，续点保留一页。第二组更换配置代号后在签名和发送前即拒绝旧续点，从头读取两页。第一组恢复同一权限和快照后只续取缺页。
- 公告更正时，记录来源、原版和修订版、替代关系、实际公开时间及覆盖范围。先回放更正前的可知时点，原结果必须保留。再回放更正生效时及之后，核对变化金额、单位和衍生结果。跨期修订需延伸到受影响的累计数、复权因子、股本、估值和窗口终点。缺少原始版本时标明不可还原，不能将最新值写回历史。
- 已交付给调用方的结果不会自动改写。按版本隔离旧缓存，交付纠正说明、影响区间与重新获取方法。涉及上游许可时同时核对既有材料的留存条件。

## 正式发行后的只读核对

先完成[候选核对](release.md#判断能否进入候选)，取得独立的发行授权，核对获准的版本、完整提交、变更记录、声明与实际分发内容。只有这些条件满足后，才可在约定范围内创建对应标签与 GitHub Release。以下命令仅读取已发布结果，`VERSION` 为实际发布的完整版本号。

```sh
: "${VERSION:?先确认已发布的版本}"
repo=SisyphusSQ/guanchao-go
git ls-remote --tags "https://github.com/$repo.git" \
  "refs/tags/$VERSION" "refs/tags/$VERSION^{}"
gh release view "$VERSION" --repo "$repo" \
  --json tagName,targetCommitish,isDraft,isPrerelease,publishedAt,url,assets,body
```

- 按 [Git 引用说明](https://git-scm.com/docs/git-ls-remote)区分附注标签和轻量标签。附注标签取 `^{}` 的解引用值，轻量标签直接核对提交。须与获准提交完全一致。不能只看分支名、短号或 Release 的 `targetCommitish`。
- 回读 [GitHub 发行记录](https://cli.github.com/manual/gh_release_view)的真实版本、发布时间、正式或预发行状态、变更说明和附件。逐一核对公开材料、许可、所需授权和实际支持范围。
- 在新建的空目录和空模块缓存中按[独立消费说明](release.md#从独立工程读取一份开发提交)初始化。此次用正式版本号查询 `go mod download -json "$module@$VERSION"`，不使用提交号、开发缓存或本地替换。以实际用户使用的代理和校验设置读取，核对 `Path`、`Version`、`Sum`、`GoModSum`、源码文件和许可。对照该版本的模块归档，不能直接比较另一个伪版本的 ZIP 字节。保留消费工程的实际选版和 `go version -m` 结果。只做发行解析和安装回读，沿用开发与候选的测试记录。
- 将真实入口、标签目标、模块路径、版本、许可、解析时间和任何差异记入发行记录。代理暂未同步时分开记录 Git、发行平台与代理的状态，待传播后再查。不要因代理暂时查不到而重打标签。

## 错误版本

先暂停推荐受影响版本，辨明是标签目标、归档、安装、API、数据口径还是材料权限问题。保留原有引用，不移动已有标签，不用相同版本覆盖内容。给出可用前版或停用范围。含敏感资料时停止继续分发，按实际权限处理已公开副本及凭据，不能指望版本撤回使既有副本消失。

按[模块发行说明](https://go.dev/doc/modules/publishing)准备更高的新版本。必要时在新版本的 `go.mod` 中按 [`retract` 规则](https://go.dev/ref/mod#go-mod-file-retract)标注错误版本或区间和可公开原因。新增版本仍须独立授权。回读新版本及 `go list -m -retracted -versions github.com/SisyphusSQ/guanchao-go` 的实际结果。已固定旧版的应用仍须主动升级并处理旧数据。

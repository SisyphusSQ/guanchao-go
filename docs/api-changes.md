# v0.1.0 到 M2 的公开 API 差异

本页对照 [v0.1.0](https://github.com/SisyphusSQ/guanchao-go/tree/7a1dfebe0389d1f6e607c4869a4620f4dc11cbd8) 和 [开发提交 bfa9c6e5c28f](https://github.com/SisyphusSQ/guanchao-go/tree/bfa9c6e5c28fc4bf6f23263170752667bbcf8aa9)。这次比较只覆盖表中快照。后续提交和发行候选须重新比对，未核实的破坏性变化会阻塞候选。

| 对照项 | v0.1.0 | 本次开发快照 |
| --- | --- | --- |
| 实际模块版本 | `v0.1.0` | `v0.1.1-0.20261230205115-bfa9c6e5c28f` |
| 模块摘要 | `h1:xJDO1i1eqf4/whvIsCkDnudv+/H4lJr+++3D8YqXPYA=` | `h1:cc6lchHccvFp/Zz7vMWHe98QsyIUDOMub9Il08BTUNo=` |
| 可导入公开包 | 42 | 64，保留全部原包，新增 22 个 |
| 公开接口 | `Provider`、`ContractProvider`、`HTTPClock` | 三个接口的方法要求保持不变，另加可选的 `QualityProvider` |

模块路径保持 `github.com/SisyphusSQ/guanchao-go`，最低 Go 1.25.0。本次 `go.mod` 增加 `github.com/gorilla/websocket v1.5.3`，`golang.org/x/text` 从 v0.28.0 升到 v0.41.0。按实际消费工程确认所选版本。仅导入部分包的可执行文件可能不链接上述全部依赖。

## 从哪些地方开始改

| 检查点 | 影响与处理 |
| --- | --- |
| 移除接口 | [逐项迁移表](migration.md#逐项迁移)列出六组用途和全部 71 项删除。保留功能选择具体合约、当日统计、获权资料或供应商原报。移除的计算均无等价替代。 |
| 结构体初始化 | 20 个原有类型新增 29 个直接字段，另一个类型 `signal.LimitStats` 移除 `Yesterday`。用字段名初始化，检查嵌入类型新增的同名选择器。 |
| 方法集 | 既有接收者新增 40 个直接方法，`flow` 两种类型别名另可用 `RegisterFor`。检查自有嵌入类型的名称冲突和可选接口断言。没有给原有接口增加必需方法。 |
| 错误 | 旧错误常量值保持不变，随功能删除的哨兵见[声明差异](migration.md#声明差异)。对错误链用 `errors.Is`，可用 `model.ErrorKinds` 汇总公共分类。鉴权、权限和配额错误要停止。错误文本及原始原因对象不能当持久化契约。 |
| 来源与回退 | 按[传输说明](transport.md)处理账号、等待时间和停用条件。成功响应上的 `Retry-After` 也可能限制后续请求。仅在明确开启的[切换策略](fallback.md#核对时效)下使用候选。要求延迟上限后，候选证据不足可被 `RejectDelay` 拒绝，实际完整结果超限时保留结果并返回 `model.ErrData`。 |
| 历史可见性 | `VisibleAt` 以公开时间判断。`VersionTimes.AvailableAt` 还要求来源可用时间。本人何时取得须另查该版采集证据。日期精度在当地当天通常无法判断先后，保留 `model.ErrTimeUncertain`。见[时间口径](time.md#按来源判断可用时间)。 |

### 旧程序还需要检查哪些行为

- 外部适配器使用的来源名不可与内置来源重名，大小写不区分。与旧版相比，新增的 19 个保留名为 `alberta`、`ashareapi`、`asharehub`、`bea`、`ecb`、`lixinger`、`massive`、`meoz`、`moomoo`、`nbp`、`nbs-rss`、`nbu`、`quantsonar`、`ricequant`、`sh2`、`sparkdata`、`top369`、`treasury`、`usgs-mcs`。原有 `s05` 虽已移除最后一条准入声明，名称继续保留。即使传入空目录，外部适配器使用这些名称注册也会得到 `model.ErrUnsupported`。改用独立标识，更新查询、配置、缓存和续点，并按[来源准入](sources/admission.md)核对用途。
- 解析异常页仍须检查错误链。拒权、限流或取消可能与 `model.ErrProtocol` 同时出现。[两融查询](flow-margin.md)的某一路径遇拒权、限流、配额不足、取消或超时会停止后续分派。单个市场明细失败时，不能假定市场总数和核对结果已取得。
- [TickFlow 日线](sources/daily.md)的空数据对象表示未覆盖。须将未覆盖与返回正确证券的完整空列分开。原始行数触达请求上限时须检查 `stock.ErrSourceLimit` 和 `guanchao.ErrTruncated`，不要把满页当作完整历史。使用[内置日线合成周期](stock-periods.md)时，区间末日必须早于截止时刻在上海的日期。

### 原有类型新增的取值

对照请求与结果的 `switch`、数据库约束、缓存和解析白名单。未识别的值应保留并提示调用方核对，不能归为成功、无数据或默认类别。

| 类型 | 新增常量 | 解读 |
| --- | --- | --- |
| `guanchao.Rejection` | `RejectDelay` | 候选的延迟条件未满足。 |
| `disclosure.Event` | `Replacement` | 公告明确替代早先版本。 |
| `etf.Issue` | `MissingClose`、`NotReceived` | 缺收盘价与截至当时仍未取得资料分别处理。 |
| `index.Indicator` | `PE` | [PE 与 PETTM](index-history.md#估值文件和迁移)单独读取。 |
| `interaction.AnswerState` | `QuestionWithdrawn`、`RepliesWithdrawn` | 提问已撤回与可见答复均已撤回分别记录。 |
| `macro/credit.Item` | `M1` | 按[货币供应量](credit.md)的统计月份和口径版本比较。 |
| `news.Kind` | `Policy` | 政策流带独立条件，不能直接沿用快讯的续点。 |
| `security.IPOField` | `IssueDate` | 发行日期与申购、定价、上市分开。 |
| `security.IPOKind` | `IPOPostponed`、`IPOSuspended`、`IPOCanceled` | 分别保留延期、中止和取消证据，不按原计划推定后续安排。 |

## 原有结构体新增的字段

这些是直接声明的字段。经嵌入可见的选择器另见[新增声明索引](api-changes-index.md#受嵌入和别名影响的调用)。

| 包 | 类型与字段 | 消费者需要核实的含义 |
| --- | --- | --- |
| 根包 | `SourceContract.Delay` | `nil` 表示未约定。指向零表示要求已知无延迟。 |
| `disclosure` | `Record.FirstCollected`、`Record.Reason` | [公告](disclosure.md)的首次取得、补充与撤回原因须按版本保存。 |
| `equity` | `HoldingChange.Role`、`Notice.Collected`、`Notice.Withdrawn`、`Plan.Collected` | 区分公告时角色、[权益事件](actions.md)的取得和撤回。[回购差分](ownership.md)遇中断时保留缺口。 |
| `finance` | `Notice.Withdrawn` | [预告快报](earnings.md)的明确撤回须保留公告证据。 |
| `index` | `Info.AliasPeriods`、`Info.BaseDate`、`Info.History`、`Info.Publisher`、`Query.Name`、`Query.Publisher` | [名称和别名](index-directory.md)按业务日和披露时间核对。发布方与编制方分开。 |
| `index` | `Composition.WeightDenominator`、`WeightFile.Denominator`、`WeightSet.Denominator`、`Ratios.PE` | [权重分母](index-members.md)须明确。[PE](index-history.md#估值文件和迁移)须显式选择，不能补充缺失的 PETTM。 |
| `interaction` | `Version.Withdrawn` | [提问和答复](interaction.md)按版本判断撤回，不能用旧正文填回。 |
| `news` | `Entry.Regulation`、`Query.PolicyFilter` | [政策](news.md)的发布、施行和废止日期不同，原有非政策查询不带政策过滤。 |
| `sector` | `Header.Collected`、`View.Withdrawals` | [成员](sectors.md)的取得时间与退出记录另行读取。 |
| `security` | `IPOEvent.Collected`、`IPOEvent.Instrument`、`IPOEvent.IssueCode`、`IPOEvent.SubscriptionCode` | [新股](ipo-history.md)的证券身份、发行码、申购码和取得时间分开记录。 |
| `stock` | `Bar.InProgress` | [周期](stock-periods.md)是否结束与报价是否定稿分开。旧快照缺少此字段，不能推定当时已经收盘。 |
| `stock/adjust` | `ExDate.Distribution` | [差异化分派](adjustments.md)须有适用的实发依据，试算结果与历史回放分开。 |

## JSON、续点和缓存

- 非空的新增字段可能被旧版严格读取器拒绝。即使只用原字段，标准 JSON 编码也会在 `SourceContract` 写出 `"Delay":null`，在 `index.Query` 写出 `"Name":""`、`"Publisher":""`。其余新增直接字段声明了 `omitempty` 或 `omitzero`，不保证自定义编码或非零字段的表示不变。对旧来源文件和缓存保留原件，严格读取失败时按版本分开解析。
- [通用分页](pagination.md#确认与保存)的二进制续点可以还原，仍须核对来源、用途、方法、端点、范围、请求和规则版本。请求编码变化时即使可还原旧字节，也可能在取页前收到 `guanchao.ErrCursor`。不要改写旧续点或清空错误后直接追加。只对未改变的请求、范围、快照和去重规则恢复读取。
- `news.Index.Changes` 为政策流额外绑定过滤条件。[公告增量](disclosure.md)有自己的续点。普通页游标、不同产品的增量状态以及来源快照不能互换。账号权限、授权范围或环境会影响返回时，用 `Pagination.Version` 区分，不放入密钥或令牌。
- 缓存由消费应用保管。按 SDK 和业务格式版本、来源产品、获权范围、完整身份、复权及单位口径、版本和截止时刻隔离。先用可核实的范围在新空间重建，再按业务键与版本幂等合并。权限已失效时停止使用受限缓存。回退用原应用、依赖图及相应快照，见[回退步骤](migration.md#独立消费和回退)。

## 如何核实这份差异

使用 Go 1.27.5、Darwin/arm64、`CGO_ENABLED=0` 和 `GOWORK=off`，按照[公开 API 比较步骤](release.md#保存和比较公开-api)导出模块。用固定版本的 `apidiff` 作离线比较。旧标签重新导出的 42 个包与冻结基线逐包一致。在独立模块解析两端版本，用 `go list -deps -export` 的编译数据核对包级名称、接收者和值与指针方法集、接口、泛型约束、可比较性、常量值、字段类型及标签。保留的同名声明未见上述类型或标签变化。共有 8 个保留字段的位置发生变化，涉及 `equity.HoldingChange.After`、`equity.HoldingChange.Before`、`equity.HoldingChange.Direction`、`equity.Notice.Cutoff`、`equity.Notice.Start`、`sector.View.Issues`、`stock.Bar.Inputs`、`stock/adjust.ExDate.Rights`。请检查字段名映射，勿依赖位置和反射序号。

- 删除共 71 项，含 30 个类型、17 个常量、15 个变量、4 个函数、原有接收者上的 4 个方法和 1 个字段。随类型删除的 `signal.LimitPool.Advancement` 和 `research.NaturalQuery` 的 `String`、`GoString`、`MarshalJSON` 已含在类型删除内。
- 共有包新增 342 项直接声明和原类型字段。另有 23 个嵌入字段选择器，`flow` 通用接收者及两种实例的 `RegisterFor` 在工具里分列 3 行。`Page[T].Diagnose` 出现 4 次，计为一个方法。工具报告新增 371 行，去重为 368 项。
- [逐包索引](api-changes-index.md)还列出新增类型的直接方法和新包声明。共有包新增类型另有 54 个方法。新包有 637 项包级声明和 95 个直接方法。索引共 1128 项，未重复计入嵌入选择器、通用方法实例或新类型内部字段。

### 独立消费工程的观察结果

从 Go 模块缓存读取两个已按来源提交和摘要核对的版本，无工作区、无本地替换。依赖准备后断网执行。每一阶段均核对所选版本、`go mod verify`、依赖图和 `go version -m`。每版分别运行[通用消费者](../examples/consumer/main.go)、[分页](../examples/pagination/main.go)和迁移表的六组示例。

| 场景 | 实际结果 |
| --- | --- |
| 原样升级 | 旧调用在 v0.1.0 编译。锁定开发快照后，迁移表每组各一个已删调用及 `SourceContract`、`index.Query` 的旧位置初始化分别报错。 |
| 迁移后 | 移除旧调用，改用保留功能和具名字段。八组示例可运行。自备来源仅用 `Register` 时服务器环境拒绝分派，显式声明对应环境后可读取合成页。 |
| 来源名 | 对照两版内置目录，在空目录客户端以大写形式注册各来源名称。旧版曾允许的新增保留名均被开发版拒绝，历史编号 `s05` 两版均被拒绝。外部独立名称仍可注册，全程无分派。 |
| 结果与时间 | 带失败范围的 `model.Result[model.Conversion]` 跨版往返，保留 `0.00`、采集时刻、`ErrPartial` 和 `ErrUnauthorized`，未把底层错误原文写入 JSON。另验日期级同日不确定、已公开但来源尚不可用、来源已可用但本人尚未取得三种情况。 |
| 续点 | 对固定两页合成快照，第一页提交后取消。条件不变时跨版恢复第二页，重叠项去重后共 3 条。以 `index.Query` 作为自备端点请求时，两版 JSON 不同，双向跨版恢复都在分派前报 `ErrCursor`。只变规则版本也会被拒。 |
| 增量新闻 | 用非政策快讯的旧续点读取带迟报和撤回的后续档案。升级和回退各交付一条迟报、一条撤回，无重复，改变频道后拒绝续取。 |
| 估值档案 | 旧档案在新旧两版均可查 PETTM。新版单独查询 PE 与 PETTM 保留两个不同的值，旧版 `index.Read` 读取带 PE 键的新档案报 `model.ErrParse`。 |
| 回退 | 旧严格 JSON 解码器拒绝带新增键的上述两种结构。恢复旧代码、模块文件和版本对应的缓存后，旧版二进制、模块文件、依赖图、两份通用续点、新闻续点、缓存样本和示例输出逐字节一致。 |

这些记录覆盖该平台、该提交及合成输入。没有用本次测试验证真实账户、数据许可、跨平台持久格式或所有来源的游标。后续若导出项、行为或模块图有变化，须重做差异说明、独立迁移及回退核对，未解释项保留阻塞。

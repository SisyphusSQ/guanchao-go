# 个股与行业研报索引

运行 `CGO_ENABLED=0 go run ./examples/research`。[离线示例](../examples/research/main.go)用同一研究团队、同一标题和发布日期构造两篇个股报告和一篇行业报告。客户端按每页一条取完，重叠行只计一次，分别得到 `stock 2 complete` 和 `industry 1 complete`。

## 先确认资料范围

[research.Read](../research/archive.go) 在内存读取调用方有权处理的 UTF-8 JSON 数组，按 `[]research.Archive` 编码。文件标识 `source` 供客户端选择。每个 `Catalog` 的 `Source` 则标识报告渠道，同一文件可含多个目录。只填写允许本地检索的元数据，展示、落盘、转发、原文访问及自然语言检索须分别核权。

- 每个窗口指定 `Catalog`、发布日闭区间 `Dates`、覆盖状态 `Status` 和 `Rows`。每行代表一个渠道内独立版本，填来源发布日 `Day`、[content.Origin](../content/origin.go) 和对应的股票或行业。机构、研究员、类型、标题和永久链接缺失时留空。评级、目标价及盈利预测单独处理，索引缺这些资料仍可查询。
- `Origin.Publisher` 为来源标明的发布者，研究机构另填 `Institution`。渠道编号与版本用 `Origin.ID` 表示，命名空间必须等于目录的 `Source`。有依据才填 `Previous`，可指向窗口外的同渠道上版。循环引用和能确认先于上版公开的修订会被拒绝。
- `Origin.URL` 只存允许保留的 HTTPS 永久入口，查询参数只支持明确的永久数字标识，见 `content.Origin.Validate`。不得混入账号、签名、临时地址或受限内容。读取会拒绝未知字段、重复成员和大小写冲突，但无法替调用方核实资料许可或识别伪装成标题的正文。SDK 不跟随入口，不下载、归档或总结原件。
- [东方财富目录和 PDF](sources/access.md#s06)、[新浪研报目录](sources/access.md#s10)仍暂停接入。[问财自然语言检索](sources/access.md#s05)的专用授权待核，本包未提供内置在线路径。

## 哪些筛选可用

用 `idx.Capabilities()` 查看文件中的目录及可本地执行的字段名。字段有缺失或目录标为拒权时，仍需看查询结果的范围与错误。用 `idx.Search(ctx, q)` 一次取完，或 `idx.RegisterSearch(c)` 后选文件标识、`model.MethodFile` 与 `research.SearchEndpoint()`。所有结构化筛选都在本地取交集，普通查询不调用外部服务。

| [查询条件](../research/query.go) | 个股 `Stock` | 行业 `Industry` | 执行位置及口径 |
| --- | --- | --- | --- |
| `Catalog` | 必填 | 必填 | 本地按渠道、市场、种类精确选择 |
| `Dates` 和 `AsOf` | 必填 | 必填 | 本地分别按来源发布日和本版当时能否确认公开筛选 |
| `ID`、`Type` | 可选 | 可选 | 本地按完整版本身份、来源原始类型匹配 |
| `Institution`、`Analyst` | 可选 | 可选 | 本地按编号或原名精确匹配。两者都填时要在同一机构或同一位作者上同时满足。仅按名称查询可能包含同名者 |
| `Security` | 可选 | 不适用 | 本地按稳定 `security.ID` 匹配任一已确认关联 |
| `Industry` | 不适用 | 可选 | 本地匹配任一同市场、分类体系、行业版本和行业编号，不从个股报告推导所属行业 |
| 自然语言 | 另行注册 | 另行注册 | 获准适配器负责匹配，SDK 只把命中的版本身份与本地可见筛选结果取交集 |

个股行的 `Stocks` 须包含证券的市场、场所、资产和代码。导入时传[证券目录](directory.md)，按报告日与截止时点解析，结果的 `Securities` 与原证券逐项对应。无法确认的留空并报缺口。行业行用 `Industries`、`sector.Key` 和行业代码，纯行业文件可不传证券目录。两个种类不能混填。

`Origin.Published` 记录本版公开时刻或日期与发布地时区。精确时刻从原始偏移下的日期核对 `Day`，含发布时间本身。只有日期时，当日回放返回 `model.ErrTimeUncertain`，下一当地自然日起才能确认可见。没有时间证据的行也报告不确定。需要的筛选字段未知时不计为命中，并报告 `model.ErrNotCovered`。不按采集日回填，不推断当时渠道已经收录。

## 完整性、分页与版本引用

`complete` 需有依据支持 `Through` 截止时刻的覆盖，确认无记录填空数组。超过该时刻、窗口断档或 `partial` 都报告未覆盖。已知缺页用 `truncated`，可用 `errors.Is(err, guanchao.ErrTruncated)` 识别。渠道提供了本窗口唯一版本总数时可填 `Total`，去重后不足即视为缺页，超过则拒收。`denied` 窗口不能含记录，查询报告 `model.ErrUnauthorized`。同时检查 `Records`、`Failures` 和 `Completeness`，只有完整空结果能确认没有匹配。

- `Item.Ref()` 由市场、种类和完整 `content.ID` 组成。同一身份完全重复只取一次，冲突返回 `guanchao.ErrKeyConflict`。不同渠道、版本和同名同日文章各自保留。按发布日降序、`Item.Key()` 升序，日内顺序不代表发表先后。
- `idx.Resolve(ctx, ref, asOf)` 供其他资料按原版本回查，不能以标题、评级或最新报告代替。找不到或尚不可见返回 `model.ErrNotCovered`。证券关联失败时保留原行并返回错误。点查成功只证明此条存在。
- `PageSize` 为零取整批，正数指定每页上限。用 `guanchao.Query` 自动取完，手动翻页须把 `QueryPage` 的 `Next` 用于同一请求、文件快照和证券映射。整批覆盖缺口随末页报告。[Stream](pagination.md) 可使用 `Item.Key`，续点和原始编号按资料许可保管。

## 自然语言需要独立选择

[research.NaturalEndpoint](../research/natural.go) 使用独立的 `research.nl` 和 `model.MethodCustom`。先核实用户本人账号、专用检索接口、第三方客户端、提示处理、配额及结果用途的许可，确认后才由调用方以自己的公开服务标识通过 `idx.RegisterNatural` 绑定一个指定目录。相同服务标识与同一市场、种类只可注册一次。客户端能力声明只表示已配置路线。

1. 仅在用户主动选择时用一次 `guanchao.Query`。每次传 `NaturalQuery`，本地 `Filters.PageSize` 必须为零。未注册或不匹配目录返回 `model.ErrUnsupported`，未确认本次发送或未获权返回 `model.ErrUnauthorized`。
2. 调用方适配器负责实际认证和凭据管理。`Authorize` 必须针对当前用户及目录核验专用资格。明确允许且本地有候选时才会调用 `Match`，只传上下文、该目录及用户本次输入，不发送本地报告或筛选条件。不要在上下文或输入中夹带敏感资料。
3. `Matches.IDs` 只接收该渠道版本身份，重复命中只算一次。未明确返回 `Complete` 时保留命中并报告截断。服务错误仅保留公共分类，不回退到其他渠道。请求禁止 JSON 序列化，不为此路径保存提示或翻页续点。调用方也须避免记录请求字段、账号及原始错误。

## 分层核验

[本地回归](../research/search_test.go)使用自编资料，覆盖同团队跨种类、跨市场同码、同日多篇、重复页、游标换用、修订前后、筛选缺项和授权缺口。[独立适配器测试](../research/natural_test.go)用本地回调核查主动选择、拒权、错误脱敏、身份交集和结果截断。

仓库外的独立 Go 消费模块仅手工核对以下公开书目事实，两个窗口均标为局部覆盖。按所选时区的前晚、当天和次日查询，可见数分别为 0、0、1，当天有时间精度错误。次日逐项对照编号、日期、入口、机构有无、主体和作者或机构筛选，再按版本回查。

- [Zenodo 个股研究条目](https://zenodo.org/records/21307805)标明 2026-05-31 和 v1，按[资料库元数据政策](https://about.zenodo.org/policies/)核对条目，未使用报告内容。结合 [ITC Hotels 上市资料](https://www.itchotels.com/in/en/corporate/investor-relations/share-capital-listing-information)人工关联 NSE 的 ITCHOTELS，证券名录为自编，时区假设为加尔各答。资料库未当作研究机构。
- [OECD 钢铁行业报告书目](https://www.oecd.org/en/publications/oecd-steel-outlook-2025_28b61a5e-en.html)标明 2025-05-27，按 [OECD 开放获取说明](https://www.oecd.org/en/about/oecd-open-by-default-policy.html)限定到单项书目事实。行业体系、版本标识为自编，时区假设为巴黎。

上述对照不证明渠道批量许可、精确发表时刻或境内券商目录覆盖。未下载 PDF，未使用真实自然语言服务或账号。取得专项授权后可按同一入口另核目录总数、原始版本、页尾、认证和结果使用条件。

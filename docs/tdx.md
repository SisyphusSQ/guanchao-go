# 通达信盘后日线文件

**可选扩展，[s23 文件准入](sources/admission.md)待核。** [免注册主路径](reconciliation.md)使用另一份独立取得的 SH1 文件。 目前可以复现自建样本的解析，公开 API 会在读流前返回 `admission.ErrPending`，同时匹配 `model.ErrUnsupported`。尚无获准实样，实际版本、盘后定稿、单位、市场覆盖和实样的联网与断网一致性均未验。不要将盘后文件改挂在自定义来源下。

[通达信个人行情数据](https://www.tdx.com.cn/article/vipdata.html)说明沪深京完整日线包供 PC 软件导入。该页没有给出完整二进制契约或第三方读档许可。外部使用条件见[来源审查](sources/access.md#s23)。本包不会连接行情服务器、下载、扫描目录、解压到磁盘或缓存行情。

## 现在可以验证什么

在已准备好 Go 工具链和模块缓存的源码树执行以下命令。

```sh
GOWORK=off GOTOOLCHAIN=local GOPROXY=off GONOPROXY=none CGO_ENABLED=0 go test -v ./tdx
GOWORK=off GOTOOLCHAIN=local GOPROXY=off GONOPROXY=none CGO_ENABLED=0 go run ./examples/tdx -id CN:XSHE:stock:000008
```

第一条使用[自建裸文件](../tdx/query_test.go)和[内存 ZIP](../tdx/container_test.go)测试解析器、日线映射和失败定位。第二条用[公开调用示例](../examples/tdx/main.go)预检一个示例标识。当前预期非零退出并提示“未打开文件”，无须提供文件。测试不改准入清单，示例没有强制开启选项。

## 单一候选布局

`tdx.AShareDay32LE` 只表示下表约定的人民币 A 股未复权盘后定稿数据。文件无自证版本的头部。只有逐项确认下表和来源的实际版本，才可声明此布局。`Input.Version` 单独填写公开版本标识，1 到 64 个 ASCII 字符，首字符为字母或数字，其后还可用 `_`、`-` 和 `.`。版本原样传至 `DailyInput.Version` 和 `DailyBar.Version`。不按文件名、修改时间、金额大小或最新记录猜版本。

| 成员内字节偏移 | 每条 32 字节，字段均为小端 | 输出与限制 |
| --- | --- | --- |
| 0–3 | 八位十进制 YYYYMMDD 对应的整数 | 校验实际公历日期。交易日历另核。 |
| 4–19 | 开高低收各 4 字节 | 原始每股人民币分，按[日线契约](stock-daily.md)精确转元。拒绝非正价或高低矛盾。 |
| 20–23 | IEEE 754 binary32 | `Raw.AmountBits` 保留位型。按存储值精确转人民币元，拒绝负数、NaN、无穷大以及超过 38 位或 18 位小数的值。无法恢复写入前的精度。 |
| 24–27 | 成交量整数 | 原单位为股。价格与数量只接受有符号和无符号解释一致的非负范围。高位为 1 的值保留原字并报错。 |
| 28–31 | 含义待核 | 保留 `Raw.Tail`，不推导昨收、量额乘数或溢出量。 |

结构参考 [tdx_api 的文件说明](https://github.com/swRains/tdx_api)。公开说法存在差异，例如[另一份格式说明](https://www.cnblogs.com/zeroone/p/3181251.html)采用千分位与手，[tdxcli 文档](https://github.com/2233admin/tdxcli)把成交额列为 8 字节，[历史成交量讨论](https://github.com/jing2uo/tdx2db/issues/113)指出尾字处理风险。以上仅作格式比对，没有引入第三方代码或样本。同长度的不同布局可能恰好能解出有效数字，不能凭解析成功认定单位正确。

## 输入与选择

调用方显式提供 `io.ReaderAt`、准确字节数、容器、布局、版本、用途和 `[]tdx.Member`。每项含完整证券身份、原文件名和独立核定的文件覆盖闭区间。`Day` 仅收一个裸文件，如 `sz000008.day`。`ZIP` 接受 `sz/lday/sz000008.day` 或 `vipdoc/sz/lday/sz000008.day` 等精确成员名。按下表核对目录和文件名前缀，代码保留前导零。同一标的只能选一次。

| 场所 | 前缀 | 仅接受的代码子集 |
| --- | --- | --- |
| XSHG | sh | [沪市](https://www.sse.com.cn/lawandrules/guide2025/stock/fxcxyw/zn/c/c_20210210_10797370.shtml) 600、601、603、605、688 开头 |
| XSHE | sz | [深市](https://www.szse.cn/marketServices/technicalservice/doc/P020241212550140892927.pdf) 000001–000999、001200–004999、300001–301999，排除[主板存托凭证区间](https://www.szse.cn/www/marketServices/technicalservice/notice/t20210205_584702.html) |
| BJSE | bj | [北交所](https://www.bse.cn/important_news/200021629.html) 920 开头，不自动映射[更换代码前](https://www.bse.cn/important_news/200026735.html)的记录 |

代码范围只用于排除明显不符的输入，不能证明证券身份和历史上市期。文件记录内没有代码，必须先将原始路径、实际证券、适用日期与持有人的独立资料比对。指数、基金、B 股、旧代码、混合版本、未确认单位、未知完成状态等都不在这一布局内。

只支持普通单卷 ZIP，选中成员必须是非加密常规文件，使用 Store 或 Deflate。限整个包 1 GiB，中央目录 4 MiB，条目数最多 65,534，单成员压缩后 2 MiB，解压后或裸文件 1 MiB。读取目录元数据后仅展开指定成员。逐个标的独立查询，每次重新读取目录和选中内容，不在多个查询间持有解析缓存。调用方应保持输入不变，并在所有调用结束后关闭。取消能中断后续读取和记录处理，已经阻塞的 `ReadAt` 依赖输入自身返回。

## 获准后如何抽验

1. 先核实合法取得、第三方读档与独立对照权、适用用途、文件版本、布局、实际证券及区间。等维护者按[复核规则](sources/admission.md)核准对应场所的 `file.tdx` 和 `stock.daily` 两条 File 路径。确认后使用相应版本的 SDK，不从清单自动抄取 `Use`。
2. 运行[独立 Go 示例](../examples/tdx/main.go)。按实际材料给出 `-id`、`-use`、`-file`、`-version`、`-layout`、`-from`、`-to` 和 `-day`。其中 `-layout` 为 `a-share-day32le-cent-share-yuan-final`，`-from` 与 `-to` 是文件覆盖，`-day` 是有独立成交证据的抽验日，均用 YYYY-MM-DD。ZIP 另给 `-member`。默认仅显示计数，只有在准许本地展示的私人终端才加 `-show`。
3. `tdx.Check` 在打开文件前预检。`tdx.Register` 只绑定两个内置端点，不授予权限。逐个选定成员调用 `tdx.Read` 查看原始八个字与 `stock.DailyInput`，再以 `tdx.Source` 和 `model.MethodFile` 调用 `stock.QueryDaily`，按来源币种逐项复核日期、价格、股数和成交额。指定单日令 `Start == End`。文件覆盖区间内完整读取但无记录时，仅表示该次选择为空；需审计缺日时传入独立确认的 `Expected`。同日冲突和完全重复按[公共日线规则](stock-daily.md)分别列出。
4. 在断网和正常网络环境对相同文件、SDK、标识和日期重复核对。私下确认文件指纹和各字段一致，特别留意显示金额的舍入与文件存储精度。公开只记版本、范围、方法、差异类别和通过情况，不提交原始记录、文件、终端截图或路径。若材料不足，保留未验证状态。

## 失败与恢复

用 `errors.Is` 判断错误类别，并逐个检查 `Result.Failures`。对 `Failure.Err` 用 `errors.As` 提取 `*tdx.Location`。`Member` 为选择清单序号，`Record` 为物理记录号，两者从 1 开始。`Offset` 是解压后成员内该条记录的起始字节，从 0 开始。非记录错误为 0 号记录、偏移 -1，全局配置错误成员号为 0。完整坏记录可在进程内检查 `Location.Raw`，勿写入公开日志。

- 可识别包中未提供选定标的或市场，或日期完全越界，返回 `NotCovered`。部分越界单列缺失区间。不补零，不推断停牌。
- `ErrEmpty`、`ErrMember`、`ErrLayout` 或 `ErrLimit` 要求重核文件是否完整、容器和市场是否匹配、版本和单位是否受支持、文件是否在资源界内。整包目录损坏无法可靠选择时停止。成员重名、本地头与目录证券名不同或校验和错误时，不交付该成员数据。其他成员可另行查询。
- 日期无效、记录超出声明覆盖、截断尾部等无法可靠限定到查询日的异常会在读取该成员时报告。有效日期位于查询外的记录跳过量价校验。已有好记录时返回 `Partial`，全部所选记录损坏时为 `Failed`。保留原文件，依据位置重新核对合法原件。整条记录的缺失只能结合独立覆盖和预期日期检查。


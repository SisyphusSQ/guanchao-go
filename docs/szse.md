# 深市交易日历文件

[calendar/szse](../calendar/szse) 为本人依法手动取得、无额外限制的深交所普通日历和休市通知提供离线导入。只表示 `CN / XSHE` 场所级开休市，按 `Asia/Shanghai` 解释业务日，精度为日。个股停牌、场次时间、港股通服务和清算交收要查各自依据。

**已完成合成文件验收，尚未取得获准的正式原件。** 逐日 JSON 的完整封装及标志语义、通知 HTML 原页面结构、真实整月逐日结果均待核。网页公告、事后统计和人工整理的对照记录不能替代原件解析。代码不发起下载或联网查询。

## 离线运行

在已准备好模块与 Go 工具链的项目根目录执行以下命令。

```sh
GOWORK=off GOTOOLCHAIN=local GOPROXY=off GONOPROXY=none CGO_ENABLED=0 go run ./examples/szse
GOWORK=off GOTOOLCHAIN=local GOPROXY=off GONOPROXY=none CGO_ENABLED=0 go test -v ./calendar/szse
```

[示例](../examples/szse/main.go)不带参数时使用人工构造的 2000 年 2 月，29 天全部明示，12 个开市日。示例中的 10 日休市，前后开市日为 9 日和 13 日。数据只用于验证程序。测试为整月的每一天核对状态、前后交易日和跨月边界，另测未知标志、漏日、重复、冲突、错误年月、错场所、发布精度和通知解析。

### 手动导入原件

1. 按[网站声明第三项](https://www.szse.cn/application/laws/)与[内置准入](sources/admission.md)核对个人非商业用途。只有对应 `s15 / calendar.sessions / day / file` 的 `admission.PersonalCalendar` 通过时才读流。在线取得仍为待核，不能通过另设来源下载。勿把网页接口、行情、第三方材料或使用范围不明的附件当成获准输入。
2. 独立确认材料来自深交所普通交易日历或正式休市通知，确认年月、场所、字段、完整性、版本和该版实际公开日。缺少依据时不要猜测。`File.Version` 填可公开识别的版本，限 1–64 个 ASCII 字母、数字或 `_ . -`，首位为字母或数字。不能填本机路径或带授权信息的地址。采集日、页面更新时间与原始发布日期分开。
3. 用以下参数调用示例。各变量代表已核实的值。`FORMAT` 取下表之一，`MONTH` 为 YYYY-MM，`PUBLISHED` 和 `DAY` 为 YYYY-MM-DD，`AS_OF` 为带时区的 RFC3339 时刻。程序先调用 `szse.Check`，再打开指定文件，仅输出计数、状态、相邻日期和脱敏错误。输入有缺口或相邻日期超出范围时会非零退出。

```sh
GOWORK=off GOTOOLCHAIN=local GOPROXY=off GONOPROXY=none CGO_ENABLED=0 go run ./examples/szse \
  -use personal-calendar -file "$LOCAL_FILE" -format "$FORMAT" -version "$VERSION" \
  -month "$MONTH" -published "$PUBLISHED" -day "$DAY" -as-of "$AS_OF"
```

| 格式 | 可读子集 | 依据及边界 |
| --- | --- | --- |
| `month-json` | 顶层有 `data` 数组，行含 `jyrq` 日期 YYYY-MM-DD 和 `jybz`。持有人须另行核实 1 表示开市、0 表示休市，可为 JSON 整数或相应字符串。可选 `zrxh` 等辅助列原样保留。 | [深交所交易日历入口](https://www.szse.cn/aboutus/calendar/)与[英文节假日安排](https://www.szse.cn/English/services/trading/calendar/)可用于核来源。字段来自[第三方格式观察](https://gist.github.com/stamilo/9b3689916e68238c7b3123a978dc57e7)和[参考项目](https://github.com/simonlin1212/a-stock-data/blob/2e7f3cb9fca45304b4d28dd75767f6bbeb6fac6f/SKILL.md#L6260-L6278)，未查到正式接口契约。文件本身不自证场所或版本。重复键或其他封装均须先核对，不能删改原件使其通过。 |
| `holiday-html` | 适配[2026 年度通知](https://www.szse.cn/disclosure/notice/t20251222_618087.html)、[中秋、国庆专项通知](https://www.szse.cn/www/disclosure/notice/general/t20260917_622911.html)和[2027 年度通知](https://www.szse.cn/disclosure/notice/general/t20261223_624535.html)可见文字的结构子集。要求静态正文含标题、页面日期、致送对象、休市部分、清算交收分节和所方日期落款。 | 用标准库读取可分离正文的 UTF-8 HTML，不执行脚本。核对标题年份、页面日期与落款。只接受列有星期的明示休市区间或单日、复市日、另列的周末休市日。没有说明的日期保持缺口。动态加载、不同文案、临时变更或其他公告需另核。 |

2026 年度通知写作“星期五”，2026 年 12 月 23 日发布的 2027 年度通知采用“周五”等简称。两种写法都逐一核对星期与公历日期，不能据星期推算开休市。自编通知已覆盖简称、单日休市、跨月休市和复市、另列的周末休市及错误星期。仅核对过公开文案，尚未用原始 HTML 文件验收。

每份输入不超过 1 MiB，允许 UTF-8 BOM。逐日表最多 128 行，休市安排部分最多 32 个句子。未知版本、跨年简写、交易日列表缺少闭日证据、港股通与结算安排均不能自动补成完整月份。`jybz=0` 对应 `calendar.Closed`，不猜具体原因。通知中明示的节假日和周末分别对应 `Holiday`、`Weekend`。复市只记明示当天。

逐日表可以用 `File.NoteField` 或示例的 `-note-field` 指定经核实的文字说明列。它原样进入 `Reason`，不凭节日名称改写交易标志。其他辅助列保留在 `Row.Raw`。若其他业务字段可能改变交易标志的解释，先核清实际语义，不能直接使用该布局。

下列一致性校验是导入器接受的可选约束，尚无证据表明交易所原件一定带这些字段。若文件或行另列 `market`、`venue`、`month`，必须与声明的 CN、XSHE 和业务年月一致。若顶层含 `complete`、`hasMore`、`total`，只接受布尔真、布尔假、等于实际行数的整数。即使这些值相符也要逐日检查。未核实含义的状态码、游标或分页包装会返回 `ErrIncomplete`，不能凭条数放行。`Result.Headers` 按文件顺序在进程内保留各文件 `data` 外的原始 JSON 值，勿直接打印。

## 使用结果

调用 `szse.Read(ctx, admission.PersonalCalendar, files...)`。按时间顺序为每个相邻自然月提供独立读流和元数据。若要复核月初和月末的前后交易日，一次传入上月、本月、下月。单月只在自己范围内查，不能越界搜索。多版本修订需先核清更正关系，此导入器不以文件顺序解决版本冲突。

- `Result.Rows` 保存文件序号、原始行序号、日期、格式、原标志、归一化状态、明示节日名、发布日期和文件版本。`Raw` 是原 JSON 对象或去除排版空白的通知语句，仅供本地对照。同一休市区间内的行共享语句序号。纯逐日表来源为 `OriginRaw`，含通知展开的快照为 `OriginDerived`。
- 导入错误通过 `errors.Is` 判断。查看 `Result.Issues` 或用 `errors.As` 提取 `*szse.Location`。文件、记录和同日首条记录号从 1 开始。缺日只有日期，没有来源行。原文、原始标记和错误链中的私有信息均不应外发。
- 同日相同安排返回 `szse.ErrDuplicate` 并保留一份可用状态。冲突返回 `calendar.ErrConflict`，未知标志为 `szse.ErrFlag`。字段异常可定位到行。越月为 `szse.ErrMonth`，缺少日期为 `calendar.ErrGap`。冲突和未知日都不会进入可用快照。有效安排与问题共存时错误同时匹配 `model.ErrPartial`。文件结构损坏或超过限制时没有快照。
- `Result.Calendar()` 提供可独立查询的[日历](calendar.md)。使用 `Lookup`、`Previous`、`Next` 和 `TradingDays` 时必须提供截止时刻。发布日之前返回 `ErrUnpublished`，当日精度不足为 `model.ErrTimeUncertain`，范围之外为 `ErrOutside`。缺口不会当作休市跳过。空数组没有发布状态依据，按缺日处理。只有开市日的列表也不能反推其他日期休市。
- 可用 `Result.Register(client)` 接入内置 `calendar.Endpoint()`。查询指定 `Source: szse.Source`、`Method: model.MethodFile`、`Use: admission.PersonalCalendar`，客户端仍核准入。导入时报告的重复、额外行等问题须单独保存，日历快照只提供无歧义日期。

## 正式原件的待验项目

以深市 2026 年 10 月为候选。合法取得原件后，先核年度通知及 9 月 17 日专项通知中的国庆休市、复市和调休周末标记，再将逐日原件的 31 天与独立依据逐一比对。专项通知明确 10 月 1 至 7 日休市、8 日复市、10 日为周末休市，不能据此填满其他日期。核对临时调整以及月末跨至 11 月、月初回查 9 月的边界。不要拿[港股通通知](https://www.szse.cn/disclosure/notice/t20251222_618088.html)替代普通日历。

[深交所 10 月统计月报](https://docs.static.szse.cn/www/market/periodical/month/W020261103554316222775.html)列出 17 个交易日，仅作事后计数核对。未取得完整原件、发布与版本依据前不能据此认定逐日覆盖。对照时只记录版本、范围、日期精度、通过数量和异常类别，不分发原件、原始行、路径或完整日志。


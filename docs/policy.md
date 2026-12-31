# 境内政策及监管文件

[运行示例](../examples/policy/main.go)执行 `CGO_ENABLED=0 go run ./examples/policy`。`news.Policy` 读取本人有权使用的境内文件元数据。示例演示一份已施行的文件，以及后来公布、下月才施行并明确废止前版的另一份文件。结果仅比较日期，不作法律判断及证券评价。

香港监管资料另见[香港证监会通函订阅](sources/sfc.md)。该来源只返回本期通函索引，不能将其参考编号和订阅时间用作境内文件的文号及施行日期。

## 使用方式

按[目录格式](news.md)准备 `news.Archive`，`Feed.Kind` 选 `news.Policy`。一个频道可以包含多个机关。`news.Read` 读取时逐条核对结构与版本引用，`idx.RegisterPolicy(client)` 注册 `news.policy` 文件能力，选择 `model.MethodFile` 查询 `news.PolicyEndpoint()`。旧方法限本机，用 `RegisterPolicyFor` 可单独声明自备政策索引允许的环境，跟快讯及个股新闻分开。也可直接调用 `idx.Lookup` 和 `idx.Changes`。

| 字段 | 用途 |
| --- | --- |
| `Origin` | 本版可核渠道的 ID、发布者、可选永久 HTTPS 入口和有依据的公开时点。保留原版页面，不自动取正文 |
| `Regulation.Authority`、`Category`、`Number` | 发文机关和类别必填，另列原文号。发布渠道与发文单位可不同。无文号仍须有独立来源编号 |
| `Issued`、`Revised`、`FirstCollected` | 落款日、文件明确记载的修订日、该版首次取得时刻，缺失省略。不能用审议日、报道时间或采集时刻补宣布时间 |
| `Effective`、`RepealsPrevious` | 本文件的施行日，及文件明确废止 `Previous` 的日期。两个日期分开填写，废止旧规须明确引用其编号和版本 |
| `Action`、`Previous` | 每次修订、替代或废止公告独立记录，引用关系沿用[目录](news.md)。不回填原版、不从来源删除推定失效、不凭同标题或相同文号合并 |

**先查询可见版本，再比较业务日。** `Times` 约束公开窗口，左闭右开。`AsOf` 约束本版公开及已知的补入时刻。`FirstCollected` 记录本人取得时间。回放已公开的版本时，该时间可能晚于截止，不能据此断言本人当时已收到文件。日期级披露在当地当日仍可能未公开。`Regulation.On(day)` 将上海自然日分别与已公开的施行日、废止前版日比较，返回 `Upcoming`、`Reached` 或 `Unspecified`。单项条款另行生效、部分废止、追溯适用或有过渡期时，缺整份文件统一日期应留空。

`Query.PolicyFilter` 精确筛选发文机关、原文号和类别。指定文号时遇同范围缺号的可见文件，返回 `news.ErrPolicyNumber` 和可核结果。限定文号也会排除其他文号的修订或废止动作。追查变化应保留覆盖所有相关动作的较宽条件。只有已确认关系才填 `Links`，不能从行业政策推演个股影响。

`Changes` 只在完整时窗交付新增版本。处理成功后再保存续点，`More` 为真时继续同一快照。改变机关、文号或类别须重建进度。施行日到达不会产生新的发布，业务日变化时可对已获权资料再做日期比较。`news.Query`、`news.Entry` 新增可省字段，Go 构造请用具名字段。旧频道续点绑定保持不变，旧程序无法读取新增目录类型。回退时保留两套档案和续点。

## 证据与边界

### 上市公司信息披露

以下两份中国证监会文件按发布消息可查日期设置保守日界限，不能据此认定最早发布时刻。原始索引使用文件页的索引号。两条摘录始终为部分覆盖。

- [第 182 号令](https://www.csrc.gov.cn/csrc/c101864/c2ee1a791fddc4f5ebeeb70aa8e2399cf/content.shtml)落款 2021-03-18。[发布消息](https://www.csrc.gov.cn/csrc/c100028/cddeb91a7e5fb4d8eb81e27b69c62c4f3/content.shtml)日期为 3 月 19 日，文件自 5 月 1 日施行。
- [第 226 号令](https://www.csrc.gov.cn/csrc/c101953/c7547359/content.shtml)落款 2025-03-26。[上海监管局发布消息](https://www.csrc.gov.cn/shanghai/c105566/c7549657/content.shtml)日期为 3 月 28 日。[第六十七条](https://www.csrc.gov.cn/csrc/c101953/c7547359/7547359/files/9002cbe3111f4d1b97a6599cc76eaee4.pdf#page=21)载明 7 月 1 日起施行并废止第 182 号令。复算在 3 月 28 日当日保留时间不确定，次日可确认两份。6 月 30 日和 7 月 1 日的两个日期标记各自跨过边界。

另见[法律之星与第 234 号令](sources/lawstar.md)，分开审议、落款、消息与施行日期。该例只核公开事实和自备资料的对照规则。

### 同一办法的六次公布与修订

按中国证监会[《上市公司收购管理办法》沿革](https://www.csrc.gov.cn/csrc/c106256/c1653983/content.shtml)人工核对下列文件。`Origin.ID` 用各令的官方索引号和版本标识。首次发布用 `Release`，后五次用 `Update`，`Previous` 指向同一办法的上一版。以沿革所列日期回放本次公布或修订，效力日期仅取对应令文所载日期。表中条数只计这六条摘项，按上海日期比较。

| 官方原件 | 沿革日期 | 本次施行日 | 当日可确认条数 | 次日零时条数 |
| --- | --- | --- | ---: | ---: |
| [第 10 号令](https://www.csrc.gov.cn/csrc/c101797/c1003538/content.shtml) | 2002-09-28 | 2002-12-01 | 0 | 1 |
| [第 35 号令](https://www.csrc.gov.cn/csrc/c101864/c1024664/content.shtml) | 2006-07-31 | 2006-09-01 | 1 | 2 |
| [第 56 号令](https://www.csrc.gov.cn/csrc/c101864/c1024656/content.shtml) | 2008-08-27 | 2008-08-27 | 2 | 3 |
| [第 77 号令](https://www.csrc.gov.cn/csrc/c101874/c1029513/content.shtml) | 2012-02-14 | 2012-03-15 | 3 | 4 |
| [第 108 号令](https://www.csrc.gov.cn/csrc/c101864/c1024607/content.shtml) | 2014-10-23 | 2014-11-23 | 4 | 5 |
| [第 166 号令](https://www.csrc.gov.cn/csrc/c101950/c1048008/content.shtml) | 2020-03-20 | 2020-03-20 | 5 | 6 |

第 35 号令第九十条明确废止第 10 号令，故只在第 35 号令的 `RepealsPrevious` 记录 2006-09-01。第 56 号令修改部分条文并重新公布，未据此填写整份前版废止日。第 56、166 号令均自公布之日起施行，日期级资料仍不能判定当天何时已公开。第 10、77 号令的索引号均含 2021，不能据此推算网站补登时间。

2026-12-31 上海 07:18 用[开发提交 e8227f659686](https://github.com/SisyphusSQ/guanchao-go/tree/e8227f659686f98228c33cba7e0085b3bca01d74)的独立模块离线回放。Go 1.27.5，Darwin arm64，关闭 CGO，无本地替换，`Server | Scheduled | Offline`。以 `RegisterPolicyFor` 注册摘项，每版核公布日零时前一纳秒、零时、次日零时前一纳秒和次日零时，共 24 次。日内两次保留 `ErrTimeUncertain`，全部查询均为部分覆盖，`Changes` 不推进续点。取得各版后再用 `On` 比较施行前一天和当天，共 12 次。按第 35 号令单独筛选只返回该令。

另建只含所选六件的受控本地索引。先按每页两条恢复 2、2、1 条，另以部分索引确认续点不变，再补入第 77 号令，仅交付一次，重读零条。这次补入和完整性只适用于本地索引，未证明机关目录完整、正式勘误或真实补登记录。

### 读取权限与恢复

中国证监会[数据库上线说明](https://www.csrc.gov.cn/csrc/c100028/c1000956/content.shtml)列出公众查询入口，未据此确认个人服务器定时接口、配额和留存条件。[法律之星](sources/lawstar.md)仅支持持有人已获权的订阅响应。要验证原站补登，须另取得有版本标识和实际补入时刻的记录，保留早期版本后再核对增量。

[受控测试](../news/policy_test.go)另核独立日期、原版不回填、按时点增量、缺号与筛选条件错用。机关的可用范围限持有人输入，未核对完整法规库或交易所历史。根据[证监会公开条件](sources/m2-server.md#disclosures)，尚无获准个人服务器定时调用的境内监管产品。[Tushare](sources/m2-accounts.md#tushare) 的[政策法规库](https://tushare.pro/document/2?doc_id=406)仍待核实第三方软件和后台权限。取得相应授权后，需从无本地替换的独立模块跨机构、跨日期核对版本、分页、缺报及拒权。展示、存档和转发另核，不从本地阅读推定。

# 境内政策及监管文件

[运行示例](../examples/policy/main.go)执行 `CGO_ENABLED=0 go run ./examples/policy`。`news.Policy` 读取本人有权使用的境内文件元数据。示例演示一份已施行的文件，以及后来公布、下月才施行并明确废止前版的另一份文件。结果仅比较日期，不作法律判断及证券评价。

## 使用方式

按[目录格式](news.md)准备 `news.Archive`，`Feed.Kind` 选 `news.Policy`。一个频道可以包含多个机关。`news.Read` 读取时逐条核对结构与版本引用，`idx.RegisterPolicy(client)` 注册 `news.policy` 文件能力，选择 `model.MethodFile` 查询 `news.PolicyEndpoint()`。旧方法限本机，用 `RegisterPolicyFor` 可单独声明自备政策索引允许的环境，跟快讯及个股新闻分开。也可直接调用 `idx.Lookup` 和 `idx.Changes`。

| 字段 | 用途 |
| --- | --- |
| `Origin` | 本版可核渠道的 ID、发布者、可选永久 HTTPS 入口和有依据的公开时点。保留原版页面，不自动取正文 |
| `Regulation.Authority`、`Category`、`Number` | 发文机关和类别必填，另列原文号。发布渠道与发文单位可不同。无文号仍须有独立来源编号 |
| `Issued`、`Revised`、`FirstCollected` | 落款日、文件明确记载的修订日、该版首次取得时刻，缺失省略。不能用审议日、报道时间或采集时刻补宣布时间 |
| `Effective`、`RepealsPrevious` | 本文件的施行日，及文件明确废止 `Previous` 的日期。两个日期分开填写，废止旧规须明确引用其编号和版本 |
| `Action`、`Previous` | 每次修订、替代或废止公告独立记录，引用关系沿用[目录](news.md)。不回填原版、不从来源删除推定失效、不凭同标题或相同文号合并 |

**先查询可见版本，再比较业务日。** `Times` 约束公开窗口，左闭右开。`AsOf` 约束可知时刻和补入时间。日期级披露在当地当日仍可能未公开。`Regulation.On(day)` 将上海自然日分别与已公开的施行日、废止前版日比较，返回 `Upcoming`、`Reached` 或 `Unspecified`。单项条款另行生效、部分废止、追溯适用或有过渡期时，缺整份文件统一日期应留空。

`Query.PolicyFilter` 精确筛选发文机关、原文号和类别。指定文号时遇同范围缺号的可见文件，返回 `news.ErrPolicyNumber` 和可核结果。限定文号也会排除其他文号的修订或废止动作。追查变化应保留覆盖所有相关动作的较宽条件。只有已确认关系才填 `Links`，不能从行业政策推演个股影响。

`Changes` 只在完整时窗交付新增版本。处理成功后再保存续点，`More` 为真时继续同一快照。改变机关、文号或类别须重建进度。施行日到达不会产生新的发布，业务日变化时可对已获权资料再做日期比较。`news.Query`、`news.Entry` 新增可省字段，Go 构造请用具名字段。旧频道续点绑定保持不变，旧程序无法读取新增目录类型。回退时保留两套档案和续点。

## 证据与边界

仅对以下两份中国证监会文件人工核对单项公开事实，按发布消息可查日期设置保守日界限，不能据此认定最早发布时刻。原始索引使用文件页的索引号。两条摘录始终为部分覆盖。

- [第 182 号令](https://www.csrc.gov.cn/csrc/c101864/c2ee1a791fddc4f5ebeeb70aa8e2399cf/content.shtml)落款 2021-03-18。[发布消息](https://www.csrc.gov.cn/csrc/c100028/cddeb91a7e5fb4d8eb81e27b69c62c4f3/content.shtml)日期为 3 月 19 日，文件自 5 月 1 日施行。
- [第 226 号令](https://www.csrc.gov.cn/csrc/c101953/c7547359/content.shtml)落款 2025-03-26。[上海监管局发布消息](https://www.csrc.gov.cn/shanghai/c105566/c7549657/content.shtml)日期为 3 月 28 日。[第六十七条](https://www.csrc.gov.cn/csrc/c101953/c7547359/7547359/files/9002cbe3111f4d1b97a6599cc76eaee4.pdf#page=21)载明 7 月 1 日起施行并废止第 182 号令。复算在 3 月 28 日当日保留时间不确定，次日可确认两份。6 月 30 日和 7 月 1 日的两个日期标记各自跨过边界。

[受控测试](../news/policy_test.go)另核独立日期、原版不回填、按时点增量、缺号与筛选条件错用。机关的可用范围限持有人输入，未核对完整法规库或交易所历史。根据[证监会公开条件](sources/m2-server.md#disclosures)，尚无获准个人服务器定时调用的境内监管产品。[Tushare](sources/m2-accounts.md#tushare) 的[政策法规库](https://tushare.pro/document/2?doc_id=406)仍待核实第三方软件和后台权限。取得相应授权后，需从无本地替换的独立模块跨机构、跨日期核对版本、分页、缺报及拒权。展示、存档和转发另核，不从本地阅读推定。

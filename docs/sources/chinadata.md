# <a id="chinadata"></a>读取自备的 ChinaData 货币、社融和贷款月度 JSON

**仅支持持有人已获权使用的内存资料。五项在线候选全部暂停。** 2026-12-31 上海时间 08:39:44 至 08:39:45，本人服务器在证书验证通过后，首次向 ChinaData 匿名查询 M1 同比收到 HTTP 403，无 `Retry-After`。同一服务随即停止，M2 余额、社融存量、社融月增量和新增人民币贷款四项没有发出请求。未确定拒绝原因，不能推断另四项各自返回了 403。SDK 不提供联网入口。

## 一份文件只选一种统计口径

2026-12-31 复核 [ChinaData 货币数据说明](https://chinadata.live/pbc-data-api/)及下列公开数据集页面。ChinaData 是独立整理方。**引自国家统计局网站 [www.stats.gov.cn](https://www.stats.gov.cn/)** 的统计资料及中国人民银行《金融统计数据报告》经 ChinaData 整理。`Observation.Source` 是快照列出的原始机构，`Meta.Source` 为 `chinadata`。`RawUnit` 与 `Reported` 分别保留原单位标签与带单位的十进制数。

| `chinadata.Product` | 已暂停的能力 | 来源与口径 | `RawUnit` |
| --- | --- | --- | --- |
| [M1YoY](https://chinadata.live/data/china-m1-money-supply-yoy/) | `macro.m1_yoy` | 国家统计局，月末狭义货币余额同比百分值，不含余额 | `% YoY` |
| [M2Balance](https://chinadata.live/data/china-m2-money-supply/) | `macro.m2_balance` | 中国人民银行，经国家统计局转引，月末广义货币余额 | `100 Million CNY` |
| [TSFStock](https://chinadata.live/data/china-tsf-stock/) | `macro.tsf_stock` | 中国人民银行，月末社会融资规模存量 | `Trillion RMB` |
| [TSFFlow](https://chinadata.live/data/china-tsf-flow/) | `macro.tsf_flow` | 中国人民银行社融增量累计值，经整理方差分 | `100 Million CNY` |
| [NewRMBLoans](https://chinadata.live/data/china-new-rmb-loans/) | `macro.new_rmb_loans` | 中国人民银行人民币贷款累计新增值，经整理方差分，不能等同于社融口径中向实体经济发放的人民币贷款 | `100 Million CNY` |

运行 `CGO_ENABLED=0 go run ./examples/chinadata`，用[自编示例](../../examples/chinadata/main.go)查看正值、负值、空值与人民币换算。示例不读取文件、环境变量或网络。对自有资料调用 `chinadata.ReadMonthly(ctx, raw, product, months, collected)`，传入完整 JSON 字节、单一数据集标识、非空且不重复的 `YYYY-MM` 列表以及该份资料原始取得时刻 `model.Instant`，按请求次序读取。

- `Month` 为上海观察月。`Period` 对余额和同比为月末单日，对增量为整月。后两项 `FromYTD` 为真，表示整理方按自然年内累计数字计算的月增量。SDK 直接读取收到的值，保留负增量和真实零，不做二次差分，也不从两期存量倒推流量。初步数、累计修订和舍入都可能影响差分。
- 人民币金额用 `Reported.Convert(model.UnitCurrency, nil)` 换成元，倍率分别为一亿和一万亿。同比用 `model.UnitPercent`，百分值 1 对应 100 基点。
- `Meta.Method` 为 `model.MethodFile`，`Meta.Collected` 为持有人提供的实际取得时刻，不能用读取程序运行时间替代。月末、下载日和页面更新都不能填为首次公布时间。这里没有逐次发布日期、修订关系或已证实的统计口径版本，不能用当前快照重建当时可知值。尤其不能将 2025 年 1 月前的 M1 自动判定为旧口径。需要累计原报、M1 余额或可回溯版本时，另按[自备月表](../credit.md)的版本和披露依据读取。年度公报见[国家统计局原报](nbs-credit.md)。

## 文件约定和缺口

[通用 API 文档](https://chinadata.live/api-docs/)用 GDP 演示数据集的 JSON 封装。以下是读取器按该结构和上表五份资料页制定的输入约定，尚无实收月报证明实际接口完全相同。

1. 传入 UTF-8 JSON，`success` 为真。`data.id`、`data.slug` 均等于所选产品标识，`title` 非空，`frequency` 为 `monthly`，`isComparison` 为假，`unit` 与上表一致。`source` 对 M1、M2 和其余三项分别为 `National Bureau of Statistics`、`People's Bank of China (PBC)` 和 `People's Bank of China`。保留标题和 `description`。接受额外列，不接受重复字段。请另行保留有权保存的署名和注释，不能仅凭读取器输出再分发资料。
2. `data.data` 是完整数组。行中 `date` 为 `YYYY-MM`，`value` 为普通十进制 JSON 数字或显式 `null`。身份、单位或外层协议不符时拒绝整份，JSON 意外截断匹配 `guanchao.ErrTruncated`。无法确认完整性时，不要将节选、分页片段或重新拼接的行冒充原始快照。
3. 先看 `Records`、`Failures` 和覆盖范围。`Complete` 只说明请求月份的读数齐备。整组超出快照实见首尾月或空数组返回 `NotCovered`。缺月匹配 `model.ErrNotCovered`，首尾之间的断月另匹配 `macro.ErrPeriod`。`null` 保留 `MissingEmpty`，同时报 `macro.ErrMissingValue`。同月重复报 `guanchao.ErrKeyConflict`，不按行序选版。缺列、坏值或观察期晚于取得日时保留其他可读月份。

## 权限、停用及恢复

- 本人须分别核对 ChinaData [使用条款](https://chinadata.live/terms/)（2026-12-29）、[资料许可](https://chinadata.live/license/)（2026-11-12）与原始统计资料使用条件。仅讨论本人非商业研究，须已具备具体文件的取得、留存及使用权。SDK 不代确认、下载或开通，不提供站点抓取、转载全文、建库、商业使用、对外展示或转发授权。
- 国家统计局[服务条款第三章](https://www.stats.gov.cn/wzgl/202302/t20230217_1912857.html)说明统计数据使用范围。中国人民银行[《金融统计管理规定》第二十一条](https://www.pbc.gov.cn/zhengwugongkai/attachDir/2025/11/2025111818194839338.pdf#page=6)说明金融统计公布方式。另参见[公共统计和查询](https://www.stats.gov.cn/zs/flfg/tjflzdgs/202412/t20241211_1957713.html)及[个人研究的署名和限制](https://ipc.court.gov.cn/zh-cn/news/view-6244.html)第二十四条。保留原发布者、原报告名、说明及权利提示，注明经 ChinaData.live 整理、数据集标题、上表相应链接及实际访问日期。引自国家统计局的资料须显著注明机构及网址。
- [匿名额度](https://chinadata.live/api-key/)按 IP 在 UTC 零点重置，2027-02-01 以前为每日 1,000 次，之后为每日 50 次。本次调研采用更保守的同一出口滚动 24 小时 50 次上限，实际只发 1 次。两者均不能解除 HTTP 403。
- 须待服务方确认当前出口、访问方式及本人服务器使用条件，重新核清各产品权利与限额后，分别以真实响应核对字段、单位、观察期、来源说明、发布及修订证据。在线准入为 `chinadata / CN / month / online` 的五项 `Candidate / Suspended`，需另行评审启用。不得重试、换出口或换来源绕过限制。

[受控测试](../../chinadata/monthly_test.go)只用自编资料核对文件解码、换算、缺月、同月冲突、截止时间和在线停用。未核实本人获权原件，也未完成月度在线验收。

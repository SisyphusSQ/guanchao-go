# 公募基金原报与 ETF 场内身份

先用本人有权取得的原报核对代码，再将有日期、版次和渠道依据的资料录入[基金目录](funds.md)。基础资料仅说明采集时来源返回的内容。主基金代码、份额代码和交易代码各自保留前导零。名称相同、数字相同或指定代码只返回一行，都不能代替份额映射。核对后可另读[基金规模与份额变化](fund-size.md)、[基金经理任免](fund-managers.md)。

## <a id="lixinger"></a>理杏仁两项独立权限

上海 2026-12-31 核对[基金信息](https://www.lixinger.com/api/open-api/html-doc/cn/fund)和[基金概况](https://www.lixinger.com/api/open-api/html-doc/cn/fund/profile)。沿用[本人开放平台账户条件](sources/lixinger.md#lixinger)，两项分别核实并在同一 `lixinger.NewClient` 选择。与公司产品共用单并发和本人明确设置的请求窗口。向固定 HTTPS POST 地址注入 JSON 令牌。不把产品名拼为任意路径。

| 选择和能力 | 入口与请求 | 返回边界 |
| --- | --- | --- |
| `Funds` · `fund.reference` | `FundEndpoint()`，`FundQuery{Codes: codes}` 单次按来源原码，或 `FundQuery{MaxPages: n}` 从第零页读目录 | 名称、简称、市场、地区、交易所、两级分类、合同生效和退市日。交易所标签不能证明某份额挂牌。退市日不能代替产品清盘日 |
| `FundProfiles` · `fund.profile` | `FundProfileEndpoint()`，直接传 `FundCodes` | 原码、主代码、子基金原码、交易简称、管理人、托管人、运作方式、合同生效日、上市日和财报日期。来源说明主子代码可能得到相同概况。联接基金不计入子份额。缺主代码保留其余字段及失败项 |

`FundCodes` 一次接受 1 至 100 个不同的六位原码，按接口示例不同时发送页号。按响应的 `stockCode` 逐一核对，不做位置配对。缺项按请求序号报告，序号从 1 开始。若服务仅回主代码，不能用该行冒充缺失的子代码。

目录每页 500 条，逐页保留 `PageIndex`、页内 `Row`（从 1 开始）、该页报告总数及采集时刻。遇拒权、限流、页数预算、短页、总量未知或变化、重复代码时停止续取。重复代码不择一，保留无冲突记录。达到预算仍有余页时可查 `guanchao.ErrPageLimit` 和 `guanchao.ErrTruncated`。总数变化时查 `guanchao.ErrSnapshotChanged`。跨页没有固定版本，即使总数吻合也保留 `lixinger.ErrFundSnapshot`。单页目录明确总量为零且数组为空时表示来源报空，按代码的空响应报未覆盖。

## <a id="quantsonar"></a>QuantSonar 场内 ETF 截面

上海 2026-12-31 核对 [ETF 基础信息](https://quantsonar.com/docs)和 [OpenAPI](https://quantsonar.com/openapi.json)。须有 [FREE 起的本人账户和环境权限](sources/quantsonar.md)，选择 `quantsonar.ETFs`，产品名 `basic`。与 PRO 混用时仍在同一客户端按每分钟 30 次、滚动 24 小时 100 次控制。可叠加更紧窗口。

`ETFEndpoint()` 对应 `etf.reference`。使用 `ETFQuery` 选 XSHG 或 XSHE，可精确指定六位交易代码和原始状态。请求 `GET /v1/etf/basic` 传 SSE 或 SZSE，核对响应 SH 或 SZ 以及交易代码后缀。保留场内工具、名称、扩位简称、设立和上市日、跟踪指数、管理人和托管人。管理费率只留原数，不假定比例或百分点。日期按 `YYYYMMDD` 解读，具体应答类型待账户验证。

- L 为上市，D 为退市。P 在参数说明中表示暂停上市，响应说明中表示待上市。P 或缺少状态保留 `ErrETFStatus`，不据此判断能否交易。
- 空数组报未覆盖，重复交易代码移除冲突行。全场所查询没有独立应有总数，返回 `ErrUnverifiedETFs`。按平台通用边界，达到 6000 行另报截断。
- 两家来源只保留本次采集时刻与实际原报日期。缺日期留空，缺名称和分类保留空字符串。时区按上海，不用采集时刻补报送日。代码、类别及币种没有独立依据时，不能把截面直接写成有史以来的有效目录。

## 从公开事实反查

1. [招商基金 2021-05-18 公告](https://www.cmfchina.com/upload/20210518/202105181621299091328.pdf)明确原份额转为 A 类 161725 并继续在深圳交易，新增 C 类 012414 当时暂不上市。[2023-08-19 公告](https://www.cmfchina.com/web/fundnoticedetail/211030/index.html)分列同一主代码下两类份额及人民币申购限制。应分配同一产品下的两个份额键。金额限制的币种不能代替其他产品的计价币种。
2. [上交所披露的 510300 扩位简称变更](https://www.sse.com.cn/disclosure/fund/announcement/c/new/2026-01-08/510300_20260108_0DLV.pdf)于 2026-01-08 公告，次日生效。按生效日拆分名称适用区间，保留场所及交易代码，不创建新产品。[2026-11-24 产品资料概要](https://www.sse.com.cn/disclosure/fund/announcement/c/new/2026-11-24/510300_20261124_2XJH.pdf)另列合同生效日 2012-05-04、上市日 2012-05-28、交易币种人民币。两个业务日都早于本版材料公开日。仅有扩位简称变更和产品概要时，不能据此推断全部份额类别。
3. 将已核事实逐版录入 `fund.Snapshot`。用 `Published` 限定可知时间，用 `Dates` 限定有效期。份额类别、币种和交易渠道只填有独立证据的值。抽样目录设 `Complete: false`，此时 `Lookup` 能返回候选及缺口。只有完整目录下的唯一精确项才可用 `etf.ResolveListing(ctx, directory, id, day, asOf)` 将工具绑定至稳定份额键。该函数双向核对交易渠道和存续期，缺少完整映射时拒绝绑定。

## 使用与验证

[示例](../examples/fundreference/main.go) `go run ./examples/fundreference -product funds` 默认只检查本地请求，可分别选 `profile`、`etf`。本人核实产品、环境、流量及单次额度后，在本机配置对应的 `LIXINGER_TOKEN` 或 `QUANTSONAR_API_KEY` 并加 `-online -server`。每次示例最多一次查询，仅输出覆盖状态及数量，部分结果以非零状态退出。不要把令牌、原件或受限报文写入日志。

[基金受控响应](../lixinger/fund_test.go)、[ETF 受控响应](../quantsonar/etf_test.go)与公开事实核对只覆盖协议及目录逻辑。尚无本人产品授权及账户实测。需在个人服务器上通过无本地替换的独立工程，按两市多日期核对主子代码回显、实际交易所标签、费率倍率、币种、状态、分页完整性、异常和账户计费。每次调用前确认环境、自动执行、展示和留存授权。不代注册、购买或向外传播。

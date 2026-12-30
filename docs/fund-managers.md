# 基金经理任免和历史回放

[运行示例](../examples/fundmanagers/main.go) `go run ./examples/fundmanagers` 默认只核对配置并回放一份合成交接公告。本人确认产品、个人服务器使用条件及额度后，设置私有环境变量 `LIXINGER_TOKEN` 并显式加 `-server -online`，仅对示例代码请求一次。示例只输出覆盖和计数，部分结果以非零状态退出。

## <a id="lixinger"></a>理杏仁历任经理原报

上海 2026-12-31 核对[基金经理接口](https://www.lixinger.com/api/open-api/html-doc/cn/fund/manager)。仅供[已确认权限的本人脚本](sources/lixinger.md#lixinger)使用。按实际账户和服务器条件选择 `lixinger.FundManagers`，与本人其他产品共用单并发和显式滑动窗口，不代注册、付费、续取或分发。留存和公开显示须另核。

- `FundManagerEndpoint()` 对应 `fund.reported_managers`。传 [FundCodes](fund-reference.md#lixinger)，单次 POST 限 1 至 100 个不重复的六位来源原码。逐码核对响应中的 `stockCode`，不按输入顺序拼接。主代码和子代码可能得到相同的名单。只收到主代码时，未回显的子代码仍未覆盖。
- `FundManagerHistory.Managers` 保留人员代码字符串、姓名、任职日和可选离任日。时间按上海日期解读，`Row` 是数组内从 1 开始的位置，不代表版本或优先级。缺离任日期时留空，不能由此断言当前在任。返回的代码和任职日均不可跨来源擅自归并。
- 空响应或缺名单不能证明该产品没有经理。人员编号、姓名或任职日缺失时，保留缺口和其他可用任期。离任早于任职为数据错误。同一人员和任职日重复时，保留原报和 `guanchao.ErrKeyConflict`，不挑选最新一行。拒权或限流即停。
- 该产品只提供采集时可查的历史，未列逐次任免公告、正式更正及公开时间。`Meta.Collected` 是响应接收时刻。不能直接将整个名单回填到过去。

## 按日查询当时已知的任期

用[基金目录](funds.md)确认产品。向 `fund.ManagerHistory` 提供同一来源和产品下的完整版本记录，`Dates` 限定业务日期范围。若已收齐截至某时刻的全部任免及修订，填入 `Through`。局部资料留空，仅确认有依据的任期，结果会附带 `fund.ErrManagerCoverage`。

1. 每个 `ManagerTerm` 使用来源范围内的 `PersonID` 和单次任期的 `TermID`。同一人再任另给任期标识。原件、版本号和本版公开时间分别填 `Reference`、`Version`、`Published`。离任或更正证据追加为同一任期的新版，整版替换。不能以姓名、公司名称或数组序号作人员标识。
2. `Appointment` 是任职首日。仅当已确认离任生效日是首个不再任职的日期时填 `Departure`。原文只确认仍在任的截止日时，填 `ServedThrough`。不得把采集时间、来源末次出现日期或公告时间直接当成离任生效日。人员任期与 `fund.Product.Manager` 中的管理机构分开。
3. 调用 `h.Lookup(day, asOf)`，先按公开时间选取截至 `asOf` 的可见版本，再按业务日比较。只有日期证据时，披露当日仍可能报 `model.ErrTimeUncertain`。同人同日重叠任期或同一任期对应不同人员时报告 `model.ErrVersionConflict`。不能按输入位置决定在任人。
4. 仅 `ManagerServing` 表示有依据在任，`ManagerUpcoming` 表示已公开且尚未到任，`ManagerDeparted` 表示离任已生效。已到任但无证据覆盖指定日返回 `ManagerUnconfirmed`。另查 `DepartureKnown` 区分已披露离任日期和未给离任信息。多名经理可以共同在任，不代表已经取得完整团队名单。

## 独立事实与待验范围

2026 年 12 月 31 日在[指定提交](https://github.com/SisyphusSQ/guanchao-go/commit/1c63f66208bde5b9f466cd65d01bc4b9b3754b70)的独立工程中手工录入两只基金的正式材料，禁网且无本地替换。以 13 组上海业务日期和信息截点核对共同管理、交接和离任未报。仅按所选文件的送出日回放，没有完整公告档案，`Through` 留空，所有结果均保留覆盖缺口。

| 产品及证据 | 截止当时可读取的内容 |
| --- | --- |
| 新趋势 005552 的 [2023 二季报 §4.1](https://static.cninfo.com.cn/finalpage/2023-07-21/1217353564.PDF)、[任免公告](https://www.ftsfund.com/ftp/upload/file/202409/27/ckokT9YskcaBTCun.pdf)、[更新招募说明书](https://www.ftsfund.com/ftp/upload/file/202409/27/PX9GnjdlPJRAaywB.pdf)和 [2025 一季报 §4.1](https://www.ftsfund.com/ftp/upload/file/202504/21/wxGqf8Pyhk43Huae.pdf) | 2024-09-28 同日解聘和增聘。公告前不能由旧季报推定当日仍在任，公告日 15 时不确定。9 月 29 日回看，27 日为原两人共同管理，28 日一人离任、一人接任、另一人留任。后续季报只将证据延至 2025-03-31，不能外推到次日 |
| 强化收益 450005 的[增聘公告](https://static.cninfo.com.cn/finalpage/2025-02-14/1222539185.PDF)和 [2025 中报 §4.1.2](https://www.ftsfund.com/ftp/upload/file/202508/27/HJg2ROQ2XkO4khdk.pdf) | 2025-02-13 任职，次日才公告。13 日不能看到这条新任期，14 日 15 时仍不确定。公告只列另一位共同管理者姓名，取得载明任职首日的中报后才补其任期。8 月 30 日回看可核两人截至 6 月末在任，7 月 1 日仍未确认 |

[产品资料概要](https://www.cmfchina.com/fundarticle/20250321/20014377061838.pdf#page=1)与[变更公告](https://www.cmfchina.com/web/fundnoticedetail/221383/index.html)记载招商中证商品指数基金（161715）的共同管理和 2025-11-13 交接。一人接任、一人离任、另一人继续任职。[基金资料页](https://www.cmfchina.com/web/fundDetail/161715/)还可对照后续名单。独立核对按正式材料中的本产品、职位、原任期和公告关系建立本地资料索引，人员标识仅用于这组材料。送出日期仅作日级回放依据，不声称首发时分或已核实官网完整历史。

[任期回归](../fund/managers_test.go)与[受控原报](../lixinger/managers_test.go)覆盖历史版本和异常。尚无本人获权的实时接口证据。恢复后在无本地替换独立工程核对不同产品和同个产品主子代码的原始人员标识、任免时点、缺报、拒权与限流，逐项核对应首个不再任职日还是最后一个在任日。核准前不将单一现状当成完整任免历史。

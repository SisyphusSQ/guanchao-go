# 回放可转债条款与事件

[完整合成示例](../examples/convertibles/main.go)用自有的债券档案、正股名录和调价公告，分别查公告前、公告后生效前、生效日三个截面。

```sh
CGO_ENABLED=0 go run ./examples/convertibles
```

三次查询的已知公告数依次为 0、1、1，转股价依次为 12、12、11。示例中没有行情下载、评级推断或交易操作。

## 建档

`bond.NewConvertibles(book, directory, contracts, events)` 绑定以下自备资料，返回独立只读索引。覆盖范围仅为交给 SDK 的历史，使用前应核对资料连续性。查询时必须指明具体发行。

| 输入 | 身份与口径 |
| --- | --- |
| `book` | [债券条款](bonds.md)提供市场、场所、代码、发行标识、币种、面值、挂牌及兑付阶段。实际日期变更随披露提交新版本，保留摘牌前档案 |
| `directory` | [正股名录](directory.md)按 `Underlying` 的市场、场所和稳定 `security.ID` 查询当日股票代码。使用同一个业务日和截止时刻，不按简称或相似代码匹配 |
| `contracts` | `Convertible` 记录本次发行日、总额、合同转股起止日、对应正股和资料覆盖起点的每股转股价。总额及价格均以该债券币种的主单位计。每次发行只有一个起点，修订保留原起点、首次披露时间及新的 `Revised`。后续调整通过事件提供 |
| `events` | `TermEvent` 用 `Case` 识别一次决策过程，`Version` 为同券范围内独立的披露标识，`Previous` 串联该过程前后版本，`Reference` 回查依据。一次公告的多项安排拆开记录；`Announced` 取公开时间或公开日及当地时区 |

## 两条时间线

`Convertibles.Lookup(ctx, bond.ConversionQuery{Key: key, Date: day, AsOf: cutoff})` 查询明示的一次发行。使用统一客户端时，先 `Convertibles.Register(client)`，再以原债券库的来源名、`model.MethodCustom` 和 `bond.ConversionEndpoint()` 查询。

1. `Announcements` 只保留截止时刻已经公开的公告，含早期提议、修订、触发和撤销。日期级公告在披露日内不能证明已经可见。跨过程按披露窗口的 UTC 起始日、已知时刻和版本稳定展示，日级顺序不作为日内先后证据。
2. 同一过程的已知版本必须能连成一条链。`Proposed` 和 `Triggered` 不使条款生效。`Confirmed` 表示有约束力的安排，`Implemented` 仅在有实施依据时提供，不能按日历自动推断。`Withdrawn` 撤销本过程，有撤销生效日时从当日适用。修订版是该过程的完整替换，独立的后续决策使用新 `Case`。
3. `Calendar` 展示各过程保留的约束性安排，按生效日排列，允许含已披露的未来安排。只把 `Effective` 不晚于业务日的调价或下修应用到 `Price`，同时保留 `PriceVersion`。如填写 `PriorPriceVersion`，必须与当时实际生效的上一转股价版本一致。评级变更逐机构选择，`Ratings` 不合并不同机构的等级。
4. `Call` 和 `Put` 分别指赎回、回售，每张报价和税费说明独立保存。`ExerciseResult` 记录已公布的数量、总额和安排的付款日，不能据此断言持有人已收款。原转股期、停止转股、停止交易和提前结束须分别提供依据。`Through` 是区间最后一天，未披露恢复日期时不自动复牌。

`Bond.Listing` 是挂牌日历，`TradingPaused` 是另有公告的交易暂停。`State` 仅说明合同转股期前、期内、暂停、结束或未知。最后交易日之后仍可能处于合同转股期。结果不能证明当日一定可以成交或转股。

## 缺口

- 缺少明确正股映射、大于零的转股价或合同转股期时返回部分错误，可分别判断 `bond.ErrUnderlying`、`bond.ErrConversionPrice`、`bond.ErrWindow`。SDK 保留可读资料，调用方需先处理缺口。
- 同一过程分叉、两个有效调价同日冲突或旧价版本不符时返回 `model.ErrVersionConflict`，不选取任一价格。缺旧版或同日披露不能排序时保留相应错误。
- [本地测试](../bond/convertible_test.go)用自制资料覆盖调价更正、下修提议、触发后取消、回售、分机构评级、正股缺失和冲突，无需外部服务。

## 同日收盘与转股价值

[报价基数、复算和状态](conversion-value.md)说明怎样将条款与原价按交易日、披露版本和面值对齐。示例最后两行打印调价前后的价值和溢价率。

## 发行资料抽查

独立消费模块只录入以下公开文件的单项事实。正股目录标识和版本号由回放人员编制，时区取上海，使用异地系统时区执行。核对仅限列出的日期、价格和状态，没有采集公告正文或推断账户到账。

- 中信转债 `113021` 对应 `601998`。[历史条款](https://www.citicbank.com/about/investor/notice/hshare/202308/P020230824662976390879.pdf#page=161)给出原价与转股期。[先行通知](https://www.citicbank.com/about/investor/notice/ashare/202406/P020260409022648948812.pdf)只明确暂停起点。[调整公告](https://www.citicbank.com/about/investor/notice/ashare/202407/P020260409022990287811.pdf)落款 2024-07-02，[披露表](https://www.citicbank.com/about/investor/financialaffairs/report/2024/202409/P020240927621806995858.pdf#page=127)列 07-03。07-02 查询仍为 6.10，恢复日为空。07-09 仍为 6.10，07-10 为 5.77。
- [中期分红暂停安排](https://www.citicbank.com/about/investor/notice/ashare/202411/P020260409025537819629.pdf)和[调整条款](https://www.citicbank.com/about/investor/notice/ashare/202412/P020260409025789639631.pdf)对应 2024-12-03、12-10 为 5.77，12-11 为 5.59。[到期摘牌安排](https://www.citicbank.com/about/investor/notice/ashare/202502/P020250221837051513658.pdf#page=1)对应 2025-02-26 最后交易、02-27 停止交易、03-03 最后转股、03-04 摘牌。之后回查 2024-07-09 仍为 6.10。
- 中行转债 `113001` 对应 `601988`。对照[转股安排](https://www.bankofchina.com/investor/ir5/201011/P020101129305882972128.pdf)、[历史调价](https://pic.bankofchina.com/bocappd/report/201406/P020140619675768319525.pdf)、[赎回提示](https://pic.bankofchina.com/bocappd/report/201501/P020150129632891647367.pdf)及[赎回结果](https://www.bankofchina.com/investor/ir5/201503/t20150309_4706930.html)。登记日仅知已确认安排，公布结果后可核对 258,220 张 × 每张 101.304 元 = 26,158,718.88 元，摘牌日为 2015-03-13。

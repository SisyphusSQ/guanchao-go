# 按同日原价复算转股价值和溢价率

使用 `bond.NewConvertibleMarket(source, terms, quotes, shares)` 装入自己有权使用的转债及正股收盘记录。只按明确的交易日和截止时点回放，不联网、不找最近交易日。条款由[转债档案](convertibles.md)提供。转股窗口和实际可交易状态独立于理论数值。

```sh
CGO_ENABLED=0 go run ./examples/convertibles
```

[合成示例](../examples/convertibles/main.go)的最后两行按每 50 元面值报 55 元，换算为每张面值 100 元的全价 110 元。两日正股原价均为 12 元。调价前后转股价 12 → 11，转股价值 100 → 109.09090909，溢价率小数 0.1 → 0.008333333333。

## 档案和查询

- `Closing` 提供交易日、当地 IANA 时区、当日状态、价格、原始公开时刻或日期、可选修订披露、版本和依据。价格使用 `model.UnitCurrency` 或 `model.UnitCent`，明确货币。`Reference` 分别指明两侧来源和状态依据。发布早于交易日、日期精度不足以证明先后或修订链有缺口时不猜测价格。
- `ConvertibleQuote` 通过完整的市场、场所、债券代码和发行标识查找。`Face` 是报价基数，`Kind` 标明净价或全价。`ConvertibleMarket.Quote` 单独读取一条已知状态。`HaltedClose`、`MissingClose`、`PreliminaryClose` 分别为停牌、已知缺报、未定稿，均区别于完全没有当日档案。
- `ShareQuote` 是每股报价。可用 `ShareFromDaily` 传入经过 [股票日线](stock-daily.md) 归一的记录及另行核实的状态和披露依据。它保留原始单位。只允许 `stock.Unadjusted` 参与本计算。正股代码从当时可见的名录取得，不使用复权价、错误场所或身份相近的其他公司。
- `ConvertibleMarket.Premium` 和 `Quote` 使用同一个 `bond.ConversionQuery`。统一客户端可分别调用 `RegisterQuotes` 和 `RegisterPremium`，按 `ConvertibleQuoteEndpoint()` 加 `model.MethodCustom` 或 `PremiumEndpoint()` 加 `model.MethodCompute` 选择。来源名使用建档时的 `source`。
- 每个查询先按业务日定位，再按 `AsOf` 独立裁剪两侧行情和条款。相同证券、日期和版本不能冒充两份不同的可见记录。对跨场所输入须由调用方核对两地交易日和收盘含义，SDK 不做时差移日或外汇折算。转债时区须与合同相符，全部报价使用合同币种。

## 公式和舍入

设 `F` 是一张债券的面值，`B` 是报价面值，`D` 是该基准下已确认的全价，`K` 为当时有效的每股转股价，`S` 为同日每股未复权收盘价。两侧价格先精确换算成货币主单位。

| 输出 | 算式 | 表示 |
| --- | --- | --- |
| `Premium.BondPerFace` | D × F / B | 每张全价，8 位小数 |
| `Premium.Value` | F / K × S | 每张理论价值，8 位小数 |
| `Premium.Ratio` | 每张全价 / 每张理论价值 − 1 | 小数比率，12 位小数。乘 100 后为百分数 |

使用有理数运算至各字段输出时才独立舍入，中点远离零。**不能从已展示的八位小数再算溢价率**。零分母按舍入前的值判断。公式不取整股数，不扣税费，也不处理实际申报、账户条件或现金零头。

## 限制和错误

`Premium.Terms` 可查看正股映射、价格依据及合同状态。`NotStarted`、`Paused`、`Ended` 不会被改成 `InWindow`。转股暂停和债券停牌不同。即使存在理论结果，SDK 也不判断交易是否可行。

处理 `Result.Failures` 和返回错误后再读取指针字段。`bond.close` 或 `share.close` 标识缺口所在一侧。无同日收盘、停牌和未定稿可用 `ErrCloseMissing`、`ErrSuspended`、`ErrClosePending` 识别。停止交易、净价、复权价、跨币种、零转股价和零转股价值均有可区分的原因。单边不可用时另一侧可保留有依据的计算，溢价率保持空。零转股价值保留零，附 `ErrZeroValue`。原始行情与计算字段分开存放。

## 复核范围

[本地回归](../bond/premium_test.go)以调价两侧不同的报价面值和每股分值核对正负溢价、状态、取整、缺价、错日、停牌、未定稿、历史修订和版本冲突。独立消费模块另以发行人公开披露的单项事实交叉核对。

- [招商公路年度报告](https://static.cninfo.com.cn/finalpage/2023-04-04/1216317909.PDF#page=129)提供原发行资料，[调价通知](https://static.cninfo.com.cn/finalpage/2023-07-11/1217264737.PDF#page=1)对应 `127012` 和 `001965` 的转股价在 2023-07-17、07-18 分别为 8.28、7.87 元。
- [9 月 5 日调研记录第 3 页](https://static.cninfo.com.cn/finalpage/2023-09-06/1217796110.PDF#page=3)引用前一日收盘价。据活动日期将该日记作 2023-09-04，文件公开日取 09-06。以发行人提及的原收盘和深交所[当期交易口径](https://investor.szse.cn/lawrules/rule/bond/t20220127_591060.html)作一次复算，不作为实时行情源。
- 每张面值 100 元，转债报 128.7 元，正股报 9.84 元。独立以分、角整数推得价值 `98400 / 787`，比率 `28869 / 984000`，分别显示 125.03176620 和 0.029338414634。披露前不能从这份资料取得行情。上述对照不证明其他日期、复牌明细或交易权限。

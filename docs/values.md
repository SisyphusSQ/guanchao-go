# 金融数值、币种与计量单位

使用 `github.com/SisyphusSQ/guanchao-go/v2/model`。一个已知数字用 `Decimal` 表示。接收源字段时用 `Value` 同时记录单位、币种及缺失原因。需要对账时保留 `Conversion` 的 `Source`、`Normalized` 和实际采用的数量规格 `Spec`。

## 十进制与舍入

- `ParseDecimal` 接受可选正负号、十进制整数及可选的小数部分。小数点两侧都要有数字。去掉整数前导零、正号和零的负号，保留小数末尾的零。指数、千分位和百分号不是十进制数字的一部分。
- 上限为 38 位，包括去掉前导零后的整数位和全部小数位。小数部分最多 18 位。这为市值和财报金额提供大整数空间，同时限制外部输入和计算结果的精度。超出任一上限返回 `ErrDecimalOverflow`，不自动截断。零值 `Decimal{}` 是数字 0。
- JSON 数字字段使用字符串，例如 `"9007199254740993.25"`、`"0.00"`。解码时拒绝不带引号的数字。用 `a.Cmp(b) == 0` 判断数值相等，`a == b` 还比较小数位数，例如 `1.0` 与 `1.00` 只在前一种比较中相等。
- `Add`、`Sub` 保留两者中较多的小数位，`Mul` 取两者小数位之和。超限即报错。计算前由业务方对齐币种、单位和计价基准，单独的 `Decimal` 没有这些信息。
- `Quo`、`Round` 和 `FromRat` 明确指定 0 至 18 位小数和舍入方式。多步运算可用 `d.Rat()` 获取独立的 `*big.Rat`，最后调用 `model.FromRat(result, 2, model.RoundHalfEven)` 只舍入一次。使用标准库有理数自行做除法前，先检查分母。

| 舍入方式 | 规则 | -1.125 保留两位 |
| --- | --- | --- |
| `RoundExact` | 有任何非零位会丢失就报错 | `ErrInexact` |
| `RoundHalfAway` | 就近，恰好一半时远离零 | -1.13 |
| `RoundHalfEven` | 就近，恰好一半时取偶数 | -1.12 |
| `RoundTowardZero` | 向零截断 | -1.12 |

## 单位换算

| 来源单位 | 目标单位 | 规则与示例 |
| --- | --- | --- |
| `UnitCent` 百分之一主单位 | `UnitCurrency` | 同币种除以 100。1230 分 = 12.30 元，不表示所有币种的最小流通单位 |
| `UnitThousand` | `UnitCurrency` | 同币种乘 1000。1.23456 千元 = 1234.56 元 |
| `UnitTenThousand` | `UnitCurrency` | 同币种乘 10000。1.2300 万元 = 12300 元 |
| `UnitHundredMillion`、`UnitTrillion` | `UnitCurrency` | 同币种分别乘 10 的 8 次方或 12 次方。1 万亿元 = 10000 亿元 |
| `UnitTenThousandPeople` 万人 | `UnitPerson` 人 | 乘以 10000，与货币或证券数量不可互换 |
| `UnitPercent` | `UnitRatio` | 除以 100。2.5% = 0.025 |
| `UnitBasisPoint` | `UnitRatio` | 除以 10000。250 基点 = 0.025 |
| `UnitTenThousandShares` 万股 | `UnitShare` 股 | 乘以 10000。12.3456 万股 = 123456 股。无币种，与万元、基金份额分开。转手数前先换为股 |
| `UnitTenThousandFundShares` 万份 | `UnitFundShare` 份 | 乘以 10000。1.2345 万份 = 12345 份。与股数分开，转手数前先换为份 |
| `UnitLot` 手 | `UnitShare` 股、`UnitFundShare` 份、`UnitPiece` 张或 `UnitContract` 张合约 | 乘以当时适用的每手数量。每手 200 股时，2 手 = 400 股 |
| `UnitContract` 张合约 | `UnitShare`、`UnitFundShare` 或 `UnitPiece` | 乘以当时适用的合约乘数。每张对应 10234 份时，2 张合约 = 20468 份 |

货币值必须带三位大写字母币种，例如 `CurrencyCNY`、`CurrencyHKD` 或 `CurrencyUSD`。这里只检查格式，不进行换汇。非货币值的币种留空。价格的报价分母和计价基准由具体行情或合约规则说明。

`UnitIndexPoint` 表示指数点位，须保留基期。`UnitPercentagePoint` 表示百分点差，两者均不能直接换算为增长率。例如失业率从 4% 到 5% 增加 1 个百分点，相对增幅为 25%。

`Convert` 支持表中各组的双向换算，比例可在三种表示之间直接转换。金额、比例、人数、股与万股以及份与万份之间随十进制小数点移动调整小数位数，最低为 0 位。手数和合约乘数换算按结果可精确表示的最少小数位输出。逆向换算的显示位数可能变化，原精度始终保留在 `Source`。若无法精确表示，如每手 3 股时将 1 股换成手，返回 `ErrInexact`。不自动猜每手数量，不把不同计量的股、份、张互换。

## 消费示例

以下片段在返回 `error` 的函数中执行，已导入 `fmt` 和 `model`。乘数由调用方根据具体证券及适用日期提供。

```go
lot := &model.QuantitySpec{
    Per: model.UnitLot, Unit: model.UnitShare, Multiplier: model.DecimalFromInt(200),
}
for _, item := range []struct {
    raw      string
    from, to model.Unit
    currency model.Currency
    spec     *model.QuantitySpec
}{
    {"1.2300", model.UnitTenThousand, model.UnitCurrency, model.CurrencyCNY, nil},
    {"2", model.UnitLot, model.UnitShare, "", lot},
    {"2.5%", model.UnitPercent, model.UnitRatio, "", nil},
} {
    source, err := model.ParseValue(item.raw, item.from, item.currency, "--")
    if err != nil {
        return err
    }
    result, err := source.Convert(item.to, item.spec)
    if err != nil {
        return err
    }
    fmt.Println(result.Normalized.Number, result.Normalized.Unit)
}
// 输出 12300 currency、400 share、0.025 ratio
```

## 缺失和失败

`ParseValue` 先去掉首尾空白，再按调用方明确指定的来源占位符精确匹配。只有 `UnitPercent` 接受可选的百分号。不要把普通数字声明为占位符。缺失值换算仍须有正确的单位和规格，换算后保留缺失原因。

| 原始字段 | JSON 示例 |
| --- | --- |
| `0.00` | `{"number":"0.00","unit":"share"}` |
| 空字段 | `{"number":null,"unit":"share","missing":"empty"}` |
| 已声明的 `--` | `{"number":null,"unit":"share","missing":"placeholder"}` |

用 `errors.Is` 识别失败。数字语法错误为 `ErrInvalidDecimal`，范围错误为 `ErrDecimalOverflow`，零分母为 `ErrDivisionByZero`，不允许丢失精度时为 `ErrInexact`，舍入方式无效为 `ErrInvalidRounding`。数字与缺失状态矛盾时为 `ErrInvalidValue`。检查单位与换算依据时区分 `ErrInvalidUnit`、`ErrInvalidCurrency`、`ErrUnitMismatch` 和 `ErrMissingMultiplier`。

[十进制用例](../model/decimal_test.go) 与 [单位换算用例](../model/value_test.go) 使用手算期望值，可离线复现。

## 复核外部来源的换算

`model.Conversion.Validate()` 用 `Source` 原数与原单位、`Normalized.Unit` 目标单位和实际采用的 `Spec` 重新换算。可在[消费端](../examples/consumer/main.go)读回 JSON 后或在[适配器契约](provider-contract.md)中显式调用。它不修改记录，也不能自行证明来源文件或证券规格真实有效。

例如原报 2.50 手，每手 200 股。保留 2.50 的精度和当期的每手股数，500 股与 500.00 股均能通过复核。缺规格返回 `ErrMissingMultiplier`，不得按常见手数猜测。若外部结果写成 250 股，返回 `ErrInvalidValue`，不会反推出一手 100 股。

- 未识别的单位返回 `ErrInvalidUnit`。币种格式不合法或不适用于该单位返回 `ErrInvalidCurrency`。两种合法币种间的换算、量纲不兼容或记录了未采用的数量规格，返回 `ErrUnitMismatch`。
- 将空字段或占位符补零、改变缺失原因、改变数值均返回 `ErrInvalidValue`。换算本身不能精确表示时，保留 `Convert` 的精度错误。
- 同一价格的尾零不改变数值，原始精度仍应按 `Source.Number.Scale()` 留存。核对不同来源前先确认计价基准、时点与证券身份一致，再用 [Compare](fallback.md#逐字段比较) 按字段记录差异。

# 证券身份

用 `model.InstrumentID` 作为证券键。相同代码可以指向不同市场的证券，也可以同时用于股票和指数。标识按四个字段精确比较，支持 `==`、Go map、文本和 JSON 往返。

## 字段字典

| 字段 | 类型 | 规则 | 示例 |
| --- | --- | --- | --- |
| `Market` | `model.Market` | 市场标签，大写字母开头，其后允许大写字母、数字、下划线和连字符 | `model.MarketCN` 对应中国内地 `CN` |
| `Venue` | `model.Venue` | 交易场所标签，格式同市场。沪、深、北及[境内期货和黄金场所](contracts.md)的已知标签要求市场为 `CN` | `model.VenueXSHG` 上海、`model.VenueXSHE` 深圳、`model.VenueBJSE` 北京 |
| `Asset` | `model.AssetClass` | 资产标签，小写字母开头，其后允许小写字母、数字、下划线和连字符 | `model.AssetStock` 股票、`model.AssetIndex` 指数 |
| `Code` | `string` | 非空 UTF-8 本地代码，区分大小写，不允许首尾空白、控制字符或表示解码损坏的替代字符 U+FFFD。保留前导零、标点和内部空格 | `000001`、`Ab.C/2:Q` |

前三个标签限 ASCII。构造和解析要求输入使用规范大小写，不自动修正。代码不转整数，不预设市场的代码长度。零值无效。可选证券字段使用 `*model.InstrumentID`，用 `nil` 表示缺失。

期货、期权和贵金属分别使用 `model.AssetFuture`、`model.AssetOption` 和 `model.AssetMetal`。某些合约代码会跨年复用，查询或持久化具体合约时使用 [derivative.Key](contracts.md) 一并保存品种、合约月和合约类型。

## 编码与比较

所有示例均用于说明身份规则，不证明某证券实际挂牌或某市场可查询。

| 规范文本 | 区分条件 |
| --- | --- |
| `CN:XSHE:stock:000001` | 与下一行的场所不同 |
| `CN:XSHG:stock:000001` | 与下一行的资产类别不同 |
| `CN:XSHG:index:000001` | 同码指数 |
| `CN:BJSE:stock:920001` | 北交所标签 |
| `ZZ:XDEMO:stock:000001` | 与下一行仅市场不同 |
| `YY:XDEMO:stock:000001` | 合成境外市场 |

`MarshalText` 输出 `市场:场所:资产类别:本地代码`。只切分前三个冒号，代码中的后续冒号原样保留。用 `model.ParseInstrumentID` 或 `UnmarshalText` 读回。JSON 值使用相同文本的字符串形式，例如 `"CN:XSHE:stock:000001"`，也支持 `map[model.InstrumentID]T` 的 JSON 对象键。解码无效标识或将 JSON `null` 读入非指针标识会报错，原值不变。遇到错误请停止使用本次结果。

## 新增市场和处理来源别名

可在自己的适配器中声明新的市场、场所和资产标签。以下使用合成市场和代码，调用处已导入 `guanchao` 和 `model`。

```go
const market model.Market = "ZZ"
const venue model.Venue = "XDEMO"
const fundShare model.AssetClass = "fund_share"

id, err := guanchao.NewInstrumentID(market, venue, fundShare, "Ab.C/2:Q")
if err != nil {
    return err
}
// id 的规范文本为 ZZ:XDEMO:fund_share:Ab.C/2:Q
```

适配器负责核对新场所与市场的归属、代码规则和数据覆盖范围。自定义标签通过校验只表示格式有效。按来源和生效期保存原始代码、名称与规范标识之间的对应关系，例如在来源记录中使用以下字段。

```go
type SourceSecurity struct {
    Provider string
    RawCode  string
    Name     string
    ID       model.InstrumentID
}
```

来源把 `000001` 表示成 `000001.SZ` 时，保留原文到 `RawCode`。只有来源规则明确指向深市股票时，才构造 `CN:XSHE:stock:000001`。更名只更新对应期间的名称，不能改变已确认的证券键。

## 裸码和错误判断

`ParseInstrumentID("000001")` 返回 `model.ErrUnqualifiedCode`。如果原始本地代码本身含有冒号，也应直接传给 `ResolveCode`，避免按规范文本拆分。已有明确候选集合时，可用 `model.ResolveCode("000001", candidates)` 精确查找。相同身份重复出现只计一次。例如深市股票与沪市指数同时匹配时，先向用户展示候选或让上层业务按已知场所、资产类别缩小范围，再次调用。

| 用 `errors.Is` 判断 | 含义及处理 |
| --- | --- |
| `model.ErrUnqualifiedCode` | 裸码缺少限定条件。它也是 `ErrInvalidInstrumentID` 的一种，需优先判断 |
| `model.ErrInvalidInstrumentID` | 标签、组合或本地代码无效，核对原始字段 |
| `model.ErrAmbiguousCode` | 至少有两个不同身份匹配，不能按输入顺序选第一个 |
| `model.ErrCodeNotFound` | 给定候选中没有精确匹配项，不能据此推断市场上不存在该证券 |

[身份测试](../model/instrument_test.go) 覆盖表中样本、大小写、歧义、无效组合和 JSON 键往返。[独立消费示例](../examples/consumer/main.go) 演示从根包构造，再把 JSON 读回公开类型。可按 [README](../README.md#开发验证) 在本地复现。

## 跨来源与不同份额

[跨市场示例](../examples/markets/main.go)保留 `source` 和 `raw_code`。两家合成来源把同一证券分别写作 `001234.SZ` 和 `SZ001234`，已核实的规范标识都是 `CN:XSHE:stock:001234`。同一来源中的 `001234.N` 归入另一市场和场所。核对时先检查[目录](directory.md)在业务日及历史截止点的映射，再按[来源实际可用时间](time.md#按来源判断可用时间)选版本，不能直接去前后缀合并。

基金场内交易标识不能替代份额身份。使用 [fund.ShareKey](../fund/identity.go) 的 `Market`、`Product`、`Share` 联合区分。同一产品的 A、C 份额分开，不同产品的同名字母也分开。跨目录前还须核实两边使用相同的稳定身份体系。若来源只给产品层汇总，保留该层级，不能把数值逐份额复制。

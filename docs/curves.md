# 按交易日查询收益率曲线与同期限利差

`bond.ReadCurves(source, files...)` 读取自己有权使用的表。每个 `CurveFile` 对应一种口径，可以有多日和多版。SDK 不请求网络，不含供应商的专有拟合、交易日历、期限插值或历史数据。可查询深度由实际传入的日期和可见版本决定。

```sh
CGO_ENABLED=0 go run ./examples/curves
```

[人民币合成样例](../examples/curves/main.go)先列出一天所有国债节点，再查两个交易日的 5 年期信用债减国债。首日为 60 bp。次日信用曲线仍标注上日观测，原值可查，利差缺失。

## 组织输入

`source` 是此批文件在程序里的公开标识。每个 `CurveKey` 绑定一张表。评级、方法或口径改变须分开，不要把不同列含义拼成一条历史。`Options` 使用 [table](files.md) 的格式、编码、工作表、ZIP 成员和读取上限。`Columns` 留空，由曲线入口按下表列名投影。其他列不作为输入，尤其不能用行内评级覆盖文件身份。调用方负责关闭流。

| 身份 | 内容 |
| --- | --- |
| `Publisher`、`Family` | 发布者与具体曲线系列。保持稳定、可回查，不用相近名称替代 |
| `Market`、`Zone`、`Currency` | 市场、观察地 IANA 时区、债券计价货币。利率本身不带货币单位 |
| `Kind`、`Rating` | `GovernmentCurve` 评级留空。`CreditCurve` 传原始评级或组合的确切分类，包括评级体系和必要版本。不同类别不自动归并 |
| `YieldType`、`Convention` | 即期 `SpotYield`、平价 `ParYield` 或到期 `MaturityYield`。另给经核实的计息基准标识，须区分日数约定、年化、复利频率、名义或实际、报价时段等。只对已核实可比的口径使用同一标识 |

以下九个表头必须齐全，列顺序不限。

| 列 | 含义 |
| --- | --- |
| `date` | 表中指向的交易日，`YYYY-MM-DD`，工作簿也接受整日序号。请先核实相应市场交易日 |
| `observed` | 本节点实际市场观测日，格式同上。早于 `date` 视为未更新，晚于它拒收 |
| `tenor` | 整数期限加单位。`D` 为日、`M` 为月、`Y` 为年。半年写 `6M`。`12M` 可匹配 `1Y`，`365D` 不自动匹配 `1Y` |
| `yield`、`unit` | 原字段和单位。`0.0295` 配 `ratio`，`2.95` 或 `2.95%` 配 `percent`，`295` 配 `basis_point`。按工作簿实际数值选择单位，忽略显示样式。可为负或真零。空格、空字段或 `Placeholders` 指定的占位符均不当零 |
| `published`、`revised` | 该日初次披露和本版更正披露。初版 `revised` 留空。写带偏移的 RFC3339 时刻或当地日期文本，日级披露须过完整个当地日才可确认 |
| `version`、`reference` | 非空文本版号和可回查依据。相同交易日、版号的公开信息和引用必须一致，期限不能重复。每版提交完整快照，不用旧版补入新版删除的期限 |

## 查询和错误处理

- `Curves.Lookup` 接受 `CurveQuery`。`Days` 明列交易日，`AsOf` 是信息截止时刻。`Tenor` 留空取表内全部节点，填入时按固定期限查指定各日。日期升序，同日按期限升序。仅排序时按公历计算年月对应日，月末截到目标月末，同日再按期限编码排序，不转换天数或推算实际兑付日。
- `CurvePoint.Date` 与 `Tenor` 标明所查日和期限。`Edition` 保留已选版本、披露时点和依据。`Node` 保存原始期限、观测日、原字段、带单位的数值和表内行号。跨表同期限写法可能不同，查看两侧的 `Node.Tenor`。
- `Curves.Spreads` 接受 `SpreadQuery`。指定曲线为左侧，`Subtract` 为右侧。只比较一条国债和一条信用曲线，市场、时区、币种、收益率类型和计息报价口径必须相同。两侧均以同一截止时刻选版。**基点差 = (左侧小数收益率 − 右侧小数收益率) × 10,000**。按十进制精确换算。超出表示范围时报告错误。
- 查询全部期限时，利差表取两侧节点的并集。一个期限两侧都没列出时，须显式传入该期限才能检查它。未指定交易日、评级或公历邻近日的数字均不作为替代。
- 缺一侧整版时 `Edition` 为空，缺节点时 `Node` 为空，原表有节点但没数时查 `Node.Yield.Missing`。过期时仍可看到原始值和 `Node.Observed`。任一条件不满足，`BasisPoints` 为空。两侧都无可见版本时该日仅返回失败记录。
- 检查错误、`Result.Completeness` 和 `Failures`，再逐条读取可用字段。`ErrCurveBasis` 表示口径不匹配，`ErrCurveMissing`、`ErrNodeMissing` 和 `ErrCurveStale` 分别表示缺整版、缺节点或值、来源未更新。日期精度不足、版本冲突或缺早期版不会用录入顺序消解。
- 统一客户端使用 `RegisterCurves` 配 `CurveEndpoint()` 和 `model.MethodFile`，`RegisterSpreads` 配 `SpreadEndpoint()` 和 `model.MethodCompute`。注册时的市场范围不保证每个日期及评级均有记录。

### 个人服务器上的自备曲线

原有两个注册方法只声明本机用途。用 `env := guanchao.Server | guanchao.Scheduled` 和 `client := guanchao.NewClient(guanchao.WithEnvironment(env))` 创建客户端后，按许可分别调用 `book.RegisterCurvesFor(client, env)` 和 `book.RegisterSpreadsFor(client, env)`。注册计算不开放原始查询，读取文件也不开放利差计算。利差结果中可能返回两侧的原数及引用，须确认都允许在该环境处理和返回。使用限制不同的曲线应分开建库。

`go run ./examples/curves -server` 仅在内存里读取合成表，分别注册并查询两个端点。两侧同日实报时计算 60 个基点，次日信用曲线仍报上一交易日的观测时保留原值和缺口，不填利差。修订版如果删掉某期限，也不能从前一版补回。示例不启动定时任务，不调用外部数据服务。

## 独立核对

[本地用例](../bond/curve_test.go)覆盖同一张表内不同观测日、混合单位、月末与闰年、修订、单边空缺、负值、零、同版冲突和错配。

另在独立模块按美国财政部 [TNC 月末表](https://home.treasury.gov/data/treasury-coupon-issues-and-corporate-bond-yield-curves/treasury-coupon-issues/) 和 [HQM 月末表](https://home.treasury.gov/data/treasury-coupon-issues-and-corporate-bond-yield-curve/corporate-bond-yield-curve/) 手工提取有限单项，整理成上述长表后核对。选用 2024 年 1 月末与 2 月末的 6 个月、1、2、5、10 年节点，两个方向共 20 个结果与手算一致。以 5 年为例，HQM 减 TNC 分别为 77 和 60 个基点。

依据[方法说明](https://home.treasury.gov/system/files/226/ycds_feb2016.pdf)，比较美元名义、半年复利的月末即期利率。HQM 为 AAA、AA、A 组合，不能当作单一 AAA。历史表的本地可知时点保守取核验取得之后，未验证当年实际首发时刻。这是跨市场计算对照，未提供原始宽表适配、境内供应商历史或自动取数。

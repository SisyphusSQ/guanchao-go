# 按体系和时点核对行业分类

<a id="tickflow"></a>
## TickFlow 申万标的池

用[股票标的池客户端](stock-directory.md#stock-pools)从目录按 `CN_Equity_SW1_`、`CN_Equity_SW2_` 或 `CN_Equity_SW3_` 加数字识别来源标注的层级，以完整 ID 批量查成员。同名池分别保留。按股票反查仅覆盖已选择且完整读取的池，不能根据编号前缀或共同成员构造父子关系。

```sh
go run ./examples/stockpools -pools CN_Equity_SW2_350104,CN_Equity_SW3_640301 -id CN:XSHG:stock:600000
```

示例默认仅预检。2026-12-31 上海 11:08 的匿名协议核对中，以上两池分别有 5 个沪市成员、10 个沪市及 28 个深市成员。来源以 ID 为键，返回顺序与请求相反。该观测不代表两池有隶属关系，也不提供分类版本、历史生效区间或概念归属。其他来源的分类和历史档案分别查询。

[11:23 的独立消费](stock-directory.md#stock-pools)在三个编号层级分别读到 335 个行业池，其中有 122 个名称对应多个 ID。`SW1_640301`、`SW2_640301`、`SW3_640301` 分别有 38 个成员，`SW2_350104` 有 5 个。四池合计 43 个不同证券，38 个出现在多个池中，均在本次 A 股与退市股两池的并集内。同名、同尾号和多重归属都不能用来还原历史迁移。

<a id="quantsonar"></a>
## QuantSonar 当前申万三级行业

2026-12-30（上海）核对[产品说明](https://quantsonar.com/data/reference)、[接口定义](https://quantsonar.com/openapi.json)、[共享频率和截断规则](https://quantsonar.com/docs)及[个人使用条件](sources/quantsonar.md#quantsonar)。只在本人已核实账号、产品及运行环境权限后启用。注册 FREE 也要本人 Key。无密钥时不请求，不自动试用付费端点。原始资料长期存储、第三方展示和转发需另核授权。

在 `quantsonar.Config.Products` 显式选择 `quantsonar.Industries`。客户端以 `X-API-Key` 向 `GET /v1/reference/industries` 查询，只读当前资料。按本人用途选择 Local、Server 或 Server 与 Scheduled。访问前按账号总量留出预算。

- 混用 FREE 和 PRO 时共享单客户端单并发、两秒最小发送间隔及每分钟 30 次、滚动 24 小时 100 次。其他进程和客户端另计，SDK 不读取账户此前消耗。可用 `Config.Windows` 叠加更低额度。重复设置 `WithHTTPQuota` 时拒绝请求。
- [调用示例](../examples/industry/main.go)默认不联网。已获权并安全注入 `QUANTSONAR_API_KEY` 后用 `go run ./examples/industry -online -id CN:XSHG:stock:600000` 核对单股。查成员时将 `-id` 选项及其值换为 `-industry` 加该来源实际提供的行业代码。本人服务器另加 `-server`。示例只输出状态、计数及时间。
- `quantsonar.IndustryEndpoint()` 接收 `IndustryQuery{ID: id}` 或 `IndustryQuery{All: true, Code: code}`。前者要求含场所的股票标识，后者读取来源当前能给出的一页，再在本地匹配一至三级代码。省略 `Code` 则保留该页所有可用路径。沪深仅接受[已核对的 A 股代码段](tdx.md)，北市身份仍需独立核对。来源提供的三层代码按列连接，不按前缀推断。
- `Industry` 保留股票身份、原码、名称、分类体系与 `Nodes`。未报名称保留空串。缺层级代码、同一证券重复或同一行业上级冲突时先隔离相关路径，再按条件筛选。逐项查看 `Failures` 和有效记录。空页或无匹配仅为未覆盖，不能证明不属于某行业。
- 来源未给出整页应有数量，`All` 有效结果保留 `ErrUnverifiedIndustries` 与部分成功，示例此时也会以非零状态结束。常规 6000 行门槛另报 `guanchao.ErrTruncated`。不伪造翻页。401、403、429 停止。未给日期和分类标准版本时，`Key.Version` 留空、精度为未知，`Meta.Collected` 只表示本人取得时间。该页不能自动转换成历史生效区间。

## 以有依据的历史档案双向核对

[自备行业档案](sectors.md)按来源、分类体系、方法版本和披露批次分开。将各批实际取得时间记为 `Header.Collected`，查询可在 `View` 和 `Record.Meta` 追溯。重复取得相同内容只保留最早已知时刻。早于该时刻的历史查询不返回采集时间。业务归属仍按档案和成员调整的披露时间、生效日期确定。旧文件无需填写此字段，Go 代码中的 `sector.Header` 和 `quantsonar.Config` 请使用带字段名的构造。

样本按[证监会 2012 年行业分类指引](https://www.csrc.gov.cn/csrc/c101864/c1024632/content.shtml)区分门类和大类，与申万分开。只拿到季度截面时，按季度末标记单日快照，窗口外不作假定。用 `History` 查稳定证券身份，按同日门类和大类分别反查 `Members`。两种方向均核对股票代码和父子关系。

| 交易所代码 | [2020 年三季度](https://www.csrc.gov.cn/csrc/c100103/c1447171/content.shtml) | [2020 年四季度](https://www.csrc.gov.cn/csrc/c100103/c1447170/content.shtml) | [2021 年一季度](https://www.csrc.gov.cn/csrc/c100103/c29a6845e0d0b4912adcc1cdfa5f679eb/content.shtml) |
| --- | --- | --- | --- |
| 深市 002240 | C20 | C32 | C32 |
| 深市 300125 | M74 | M74 | C38 |

对照协会[三季度表](https://www.capco.org.cn/upload/ueditor/uploadfile/202011/20201109/2020110910021604887324159011975.pdf)、[四季度表](https://www.capco.org.cn/upload/ueditor/uploadfile/202103/20210331/2021033109411617154866213005277.pdf)和[次年一季度表](https://www.capco.org.cn/upload/ueditor/uploadfile/202106/20210623/2021062309461624412773391059486.pdf)。002240 另核[更名](https://static.cninfo.com.cn/finalpage/2020-11-06/1208698802.PDF#page=1)及[分类变更公告](https://static.cninfo.com.cn/finalpage/2021-01-16/1209115784.PDF#page=1)，300125 另核[变更公告](https://static.cninfo.com.cn/finalpage/2021-04-15/1209697480.PDF#page=1)。002240 公告提到的四季度结果公布日早于证监会现网页日期，核对时以现网页日期作为该批材料的保守边界。不能以此断言首次可知日或两期之间的实际调整日。

以上为公开事实的人工交叉核对。未自动下载分类文件，未访问账户产品。申万资料的原始授权、历史版本及成员变更需[单独确认](sources/access.md#s17)。后续应以实际获权账号和独立无本地替换工程，核实沪深北标识、字段类型、空缺、层级、截断、拒权，并取得同体系历史版本后交叉核对调整前后。

# 按披露时间查上市主体

证券代码、证券简称、公司法定名称可能在不同日期变动。`security.Company` 为有境内上市证券的发行主体保留一份可核对的资料。按发行人核定的稳定 `Issuer` 跨名称和代码衔接。`CompanyStock.ID` 对应[证券目录](stock-directory.md)的一种证券。同一主体 A、B 或 H 股分别登记，不能共用证券键。

## 从证券或公司查询

在源码根目录运行 `GOWORK=off CGO_ENABLED=0 go run ./examples/company`。[示例](../examples/company/main.go)从一只证券查到同一公司的两种证券。本人已核实产品与权限时，可选择[股票概况或主营业务构成](sources/quantsonar.md#company)。两条接口都不自动合并公司的身份。

1. 本人获权资料中核实发行主体、名称、业务披露与有效区间。`Updated` 是资料实际更新日，未知可省略。`Notice` 记录公告编号、版本、发布者与可知时间。仅核对过某一天时，`Effective` 首尾填同一天。证券关系发生变化时拆为不同快照。
2. `security.CompanyAt(ctx, source, records, q)` 的 `Day` 指业务日，`AsOf` 指信息截止。按 `Issuer` 或 `Instrument` 二选一查询。主体查询覆盖按 CN 记录，按证券查询则采用其实际市场。先按截止时点筛选主体和资料，再核对当版的证券关系。
3. 同版内容一致时仅保留截止前最早采集时间。若有不同内容或同一证券同时指向不同公司，保留冲突，不能按读取顺序覆盖。日期级披露当天为时间不确定。未覆盖日期不会向前后填充。缺主营业务时保留公司与证券信息，并返回 `partial`、`business` 与 `model.ErrNotCovered`。
4. 主营业务文字使用实际披露，来源的分项销售、成本和利润单独读取，不能从行业字符串补全，也不能以当前快照反推以往营业内容。回退可停用新增产品并沿用旧版证券名录，保留主体映射与公告依据。

## 实际资料核对

2026-12-31 从公开资料逐项核实两个主体、五个日期快照。首次公开时间按所在时区的日期级保守处理。以下只列可复核事实，不附原件。

- 招商局港口集团的[工商变更公告](https://static.cninfo.com.cn/finalpage/2018-12-15/1205672323.PDF#page=1)确认 2018-12-14 完成公司登记变更。[证券变更公告](https://static.cninfo.com.cn/finalpage/2018-12-26/1205690369.PDF#page=1)确认 12-26 启用 001872 和 201872。以 12-13、12-14、12-26 各自核对主体与代码，原 000022 与 200022 不再对应第三个快照。旧日沿革依后来公告核实，不能据此认定当日已知。三次均未补写主营业务。
- 对照[招商港口半年报](https://money.finance.sina.com.cn/corp/view/vCB_AllBulletinDetail.php?id=12573054&stockid=201872)和[中国石化半年报](https://www.hkexnews.hk/listedco/listconews/sehk/2026/0823/2026082300017.pdf#page=4)的证券关系和主营业务，核实 2026-06-30 对应的 A、B 股和 A、H 股，分别为两个稳定证券键。中国石化另参照[公司资料](https://www.sse.com.cn/assortment/stock/list/info/company/index.shtml?COMPANY_CODE=600028&tabActive=1)核对业务范围。

五个快照反查证券十次、主体正查五次，五个披露日盘中均保留不确定，旧码过期一次。属于事实回放，尚未核验授权产品实时覆盖与历史更正能力。

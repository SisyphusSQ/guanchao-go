<a id="fed-rss"></a>
# 美联储理事会新闻稿索引

来源署名为 **Board of Governors of the Federal Reserve System**。理事会的 [RSS 说明](https://www.federalreserve.gov/feeds/feeds.htm)明示可用阅读器和聚合软件订阅。按[使用声明](https://www.federalreserve.gov/disclaimer.htm)注明理事会来源，另有声明的资料和第三方内容须单独核权。不得使用标志暗示背书。

`fed-rss` 只登记美国市场的 `news.fed_press` 事件索引。本人非商业研究可在本机、本人服务器及其定时任务下低频订阅。单次匿名 GET [All Press Releases](https://www.federalreserve.gov/feeds/press_all.xml)，使用可信的单跳传输，关闭重试和跳转。同一客户端单并发、至少间隔一分钟，这是客户端限制。多客户端和多进程由使用者统一安排，请求遇拒权或限流即停，遵守上游等待要求。

## 读取和续读

[示例](../../examples/fed/main.go)默认只检查准入。核实以上条件后才用第二条命令。每次只取当前窗口，切页在内存完成。

```sh
go run ./examples/fed
go run ./examples/fed -online
```

用 `fed.NewClient` 登记传输和环境，选择 `fed.Source`、`model.MethodOnline` 和 `admission.PersonalResearch`，调用 `guanchao.Query(ctx, c, fed.PressEndpoint(), sel, fed.Query{})`。逐条保留原始 GUID、标题、理事会链接、栏目 `Category` 和时间原文 `PubDate`。同一发布时间以 `Published` 表示，按 GMT 精确到秒。实收时间见 `Meta.Collected`。订阅没有给出修订版本和更新时间，不能推断交易时刻、首次可知或传输延迟。不返回摘要、正文，不跟随条目链接。

结果按发布时刻、GUID 升序排列。同秒条目的次序仅用于稳定分页。以 `fed.Page(r, 5, "")` 开始，成功处理一页再保存 `p.Next`，空串表示结束。中断后持原始完整结果和相同页长继续，重新取数后不能复用旧游标。对下一份窗口，调用方可按 GUID 对照新见项和字段变化。不能只用最大时刻过滤，也不能据条目消失认定撤回或据同号变化认定正式修订。

## 覆盖范围

`Complete` 仅表示当前一份订阅内条目均可读取。窗口滚动，不保证两次之间没有漏报，也无历史总量或固定栏目清单。空订阅返回 `NotCovered`。缺栏目、无效时刻、重复 GUID 或带签名参数的链接按原报行号记入 `Failures`，保留其他有效行。有缺口时不能推进分页。响应截断导致 XML 不完整时整份拒收。

2026-12-31 在本人服务器单次匿名核对订阅结构，20 条、17 个发布时间、5 类栏目，均含 GUID 和链接。此记录只证明当次形态，跨时段和独立 SDK 消费另验。

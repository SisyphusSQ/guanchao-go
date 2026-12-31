<a id="hscloud"></a>

# 恒生 LIGHT 云 896 沪深公告

2026-12-31 按[产品目录](https://www.hs.net/wiki/service/896.html)和接口字段复核。当前只验证了合成账户响应和独立 TLS 文件站，未登录、试用、请求业务接口或读取任何实际公告。未证本人账户可订、后台许可、生产响应格式、文件站和真实公告的对应关系。SDK 不代办任何一项。

## 先确认许可和契约

- [用户协议](https://www.hs.net/r/cms/www/iucFront/html/user_agreement.html)第 1.3、2.3、4.2、4.7、6、7.4 条涉及实名、产品资格、账户使用、第三方服务及内容使用限制。平台列有个人客户，不保证此产品对个人开放。需本人核对实名订购、数据提供方及原件权利人、个人研究、后台与定时调用、许可市场、频率、流量及用途。目录、正文、文件地址、文件读取、留存、展示及再分发分别核对。费用以实际报价为准，未核到可据以开通的固定价格。
- 896 产品页给出每月下载上限 1T。计量单位、重置窗口、计费范围、共享主体和超额处置以有效合同为准。`Config.Windows` 要求输入实际账户请求窗口，同一客户端的四种查询共用，单并发，无自动翻页。`MaxResponseBytes` 只限制单次平台响应。`Authorize` 在请求前核算剩余权益和预算，持有人另行统一管理跨客户端、进程和文件站的月流量及并发。许可或余额未核实就停止。
- 接口页将沙箱、核查、仿真和其余生产入口分开。本适配只适用于本人核明确属 `https://open.hscloud.cn/gildataastock/v1/astockinfo/` 的 GET 账户，令牌由 `Config.Token` 提供，依据[授权服务](https://www.hs.net/wiki/api/16_oauth2_oauth2_token.html)的 Bearer 类型。页面标注无需业务登录，仍须确认平台、产品与应用授权。不同网关或认证协议不能套用此路径。
- 896 各页列出了参数和业务字段，未核到完整响应封装。调用方**必须**提供按本人契约实现的 `Config.Decode`，严格核对产品、媒体类型、业务状态、编码、有效载荷、重复字段和无损编号。按接口原字段名映射为字符串行，`info_publ_date` 按契约解析为 `YYYY-MM-DD`，`page_no` 使用十进制页码。不能猜 JSON 结构、成功码、时间、错误含义或其他接口的字段位置。确认缺报用非 nil 空切片，未知结构返回 `model.ErrProtocol`，拒权和限流返回对应的 `model` 错误。解码器可见原始响应，应仅在可信进程内运行，禁止记录正文、地址、凭据或签名。缺少契约时仅可使用合成示例。
- `Authorize` 返回时若已取消，不再发送请求。`Decode` 返回时若已取消，当前响应不交付目录、文字或下载地址。回调同时报告拒权、限流或额度不足时，分别用 `errors.Is` 检查公共分类和取消原因。回调原始错误不向外传递。

## 分别选择单券、跨场所目录和原件

[示例](../../examples/hscloud/main.go)可用 `CGO_ENABLED=0 go run ./examples/hscloud` 运行。示例中的响应标记、有效期、校验值和版本都由本地程序定义，不能用于真实账户。实际接入用 `hscloud.NewClient`，以 `Grant` 分别登记单券、正文、文件地址的许可场所和独立的沪深跨场所目录权限，按许可声明 `Environments`。若不同产品允许的环境不同，分别建立客户端并统一预算。请求用 `guanchao.Selection{Source: hscloud.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}`。在线入口不能混入 `Offline`。

| 产品及来源字段 | 显式入口 | 使用边界 |
| --- | --- | --- |
| [as_stockannori](https://www.hs.net/wiki/api/896_gildataastock_v1_astockinfo_as_stockannori.html) | `Originals`、`DirectoryEndpoint()`、`disclosure.reported_originals` | 只查已核身份的单只沪深股票。传证券代码、公告日期起止、单页页码和每页数量，可选一个公告类别。页码从 1 开始，单页最多 200。 |
| 同一 as_stockannori 的沪深目录 | `MarketOriginals`、`MarketEndpoint()`、`disclosure.reported_market_originals` | 官方说明省略 `secu_code` 时默认返回全部。仅本入口省略该参数，仍传公告日期、页码与单页数量，可选一个类别，页码和页长限制与单券相同。不含北交所。 |
| [as_stockannoritxt](https://www.hs.net/wiki/api/896_gildataastock_v1_astockinfo_as_stockannoritxt.html) | `Texts`、`TextEndpoint()`、`disclosure.reported_text` | 只传 `url_id`。一项已核对的 `content` 经纯文字及已知长度检查后可由 `Text.Read` 读取。服务器未回显身份和版本，不将请求身份当作响应证明。 |
| [as_stockannoriurl](https://www.hs.net/wiki/api/896_gildataastock_v1_astockinfo_as_stockannoriurl.html) | `Locations`、`LocationEndpoint()`、`disclosure.reported_location` | 只传 `tname` 和 `url_id`。读取地址及元数据，不请求文件。不得由此推断 PDF 格式、附件归属、文件站许可或有效期。 |

目录保留来源公告日、证券、表名及最多 19 位无损整数编号。按导入契约读取页内位置和原报 `page_count`，不把后者解释为总页数。满页提示可能截断。短页和零行也没有同一快照及终止保证，不作完整空集，不产生跨页或跨日水位。没有日内发布时间、受信版本和修订关系时，不推断实时性、撤回或替代。`pid` 和 `file_type` 只按原报保留。

## 核对沪深目录与单券

`Grant{Product: hscloud.MarketOriginals}` 要求两地均获权，`Venue` 留空。该标识仅用于 SDK 授权与解码。`Authorize` 在请求前收到 `MarketOriginals`、零值 `Reference` 和 nil 资源，`Decode` 也收到 `MarketOriginals`。两者都必须明确接受沪深跨场所查询。单券查询缺少证券代码会直接失败。即使已经登记两地的单券授权，也不会因此开放沪深目录。反向同样隔离。每次只取一页，超出所选单页数量按协议错误拒绝，不自行切换查询或读取下一页。

`MarketEntry.Code` 为来源原码，未带场所，不能按代码段或简称归属。获准保留两侧结果时，将每页的实际查询和完整返回值分别保存在 `MarketPage` 和 `StockPage`，不得混入其他账户或摘取部分行。`CompareDirectories` 在本地核对，不另取数据。

1. 传相同公告日期区间与分类。每侧各自按页码从小到大，页长固定。单券侧只含一只确定的股票。传入已核实的沪深 `security.Directory`，按公告日和名录截止点分别在沪深两地核对当期 `Codes["hscloud"]`。缺少任一场所的完整身份依据或存在多义映射时不认定匹配。截止点不证明当时已获得该公告。
2. 仅核对本轮单券使用的准确原码。逐项复核当期身份、`tname`、无损 `url_id`、公告日和分类。简称、标题和页内顺序可变。多证券关联的同号公告按各自证券分别核对，换码要按有效期拆窗逐次核查，依名录稳定身份衔接。不能从一个标的推断另一个。
3. `.gap` 表示遗漏页，`.unpaired` 表示这条记录在另一侧未见，`.fields` 表示日期或类别不符，`.identity` 表示名录不能确认归属。任一侧重复同券同号同表会报告 `ErrKeyConflict`，该键不产生匹配。其余可核记录保留双方位置、原报、采集时间和所用名录版次，仍有 `window.coverage` 缺口。不能据此推进续点或判定期间没有其他公告。

## 按件绑定与读取

1. 选择目录中的 `Entry.Reference`。由持有人在目录外确认证券、表名、编号、版本、公开依据和分件对应关系。`DocumentRequest.Resource` 使用同一 `hscloud` 渠道、相同原始编号、经核实的版次及 `Part`，显式设置 `AsOf`。可以用已核权版本的 [disclosure.Item.Resource](../../disclosure/document.go) 生成。`Authorize` 在请求前分别核正文与文件地址，未获准时返回 `model.ErrUnauthorized`。
2. 有效正文或地址仍报告 `model.ErrPartial` 和 `version` 缺口。先检查错误、记录及缺口。详情失败不改写目录。只有单独确认对应关系后，才将这一份正文或目标用于核准用途。序列化只保留元数据。不得把响应正文或签名回填到目录。
3. `Location.Target` 在 [content.RegisterRemoteFor](../content.md#显式直取与隐私) 的逐件授权回调中使用。文件站来源和 HTTPS 根地址须独立核准，不能从响应反推白名单。按实际文件协议复核当前权益、`expirationtime`、`lastmodified`、`filelength`、`hashcode` 和精确版本，无法核实时拒绝。再单独调用 `content.OpenRemote` 读取。文件站不携带平台令牌，不跟随重定向。按可信长度、格式和合同约定算法核对所得字节，及时关闭读取流。没有授权就不读取，不以永久链接替代。

真实验收需补充已核权账户、正式响应契约及脱敏样本，在获准非交互环境核对沪深目录和单券跨日、同日多条、跨页、重复和更名换码的实际编号与归属，再核对正文、主件和附属件的独立授权、有效期、失败边界、文件版本、撤权及预算恢复。北交所、全市场增量和历史撤回需另找证据。

// Package guanchao 提供观潮金融数据 SDK 的公共入口。
// 导入包时不读取凭据、不写文件，也不向数据源发送请求。
package guanchao

import "github.com/SisyphusSQ/guanchao-go/v2/model"

// NewInstrumentID 用明确的市场、交易场所、资产类别和本地代码构造证券标识。
// 市场和场所用大写标签，资产用小写标签。代码区分大小写，保留前导零。
// 标识无效时返回零值，错误可用 errors.Is(err, model.ErrInvalidInstrumentID) 判断。
func NewInstrumentID(market model.Market, venue model.Venue, asset model.AssetClass, code string) (model.InstrumentID, error) {
	id := model.InstrumentID{Market: market, Venue: venue, Asset: asset, Code: code}
	if err := id.Validate(); err != nil {
		return model.InstrumentID{}, err
	}
	return id, nil
}

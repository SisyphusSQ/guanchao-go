package tickflow

import (
	"context"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/quotereport"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow/realtime"
)

// DepthConfig 仅供已获 REST 五档权限的股票。独立核实 QuantityUnit 后可填股或手。
// 每手股数未知留零，不同单位或交易规格的证券须分开配置。
type DepthConfig struct {
	StockAccountConfig
	QuantityUnit model.Unit
	SharesPerLot int64
}

// NewDepthClient 注册一次一只的五档盘口，不开启推送，不读取普通报价补档。
// 单并发，每分钟至多十次，与其他客户端共享账号时须另行合计。
func NewDepthClient(cfg DepthConfig, opts ...guanchao.Option) (*guanchao.Client, error) {
	const prefix = quoteOrigin + "/v1/depth?symbol="
	u := realtime.Units{Depth: cfg.QuantityUnit}
	if u.Validate() != nil || cfg.SharesPerLot < 0 || cfg.SharesPerLot != 0 && cfg.QuantityUnit != model.UnitLot {
		return nil, model.ErrInvalidRequest
	}
	read := func(p singleStock, ctx context.Context, q stock.ReportedBookRequest, cursor string) (guanchao.Page[stock.ReportedBook], error) {
		var page guanchao.Page[stock.ReportedBook]
		data, received, err := p.read(ctx, q.ID, cursor)
		if err != nil {
			return page, err
		}
		if string(data) == "null" {
			return page, model.ErrNotCovered
		}
		m, err := realtime.Decode("depth", data, u)
		if err != nil {
			return page, err
		}
		if m.ID != q.ID || m.Symbol != p.symbols[q.ID] {
			return page, model.ErrProtocol
		}
		b := stock.ReportedBook{Snapshot: stock.ReportedQuote{ID: m.ID, Symbol: m.Symbol, Echoed: true, Version: "tickflow-v1.depth", At: &m.At, Received: received, Delivery: stock.DelayUnknown}}
		if cfg.SharesPerLot > 0 {
			b.Snapshot.Lot = &model.QuantitySpec{Per: model.UnitLot, Unit: model.UnitShare, Multiplier: model.DecimalFromInt(cfg.SharesPerLot)}
		}
		b.Bids, b.Asks = levels(m.Depth.Bids), levels(m.Depth.Asks)
		return quotereport.BookPage(Source, b, model.PrecisionMillisecond)
	}
	return singleStockClient(cfg.StockAccountConfig, "snapshot", prefix, stock.ReportedBookEndpoint(), read, opts)
}

func levels(side []realtime.Level) (out [5]stock.ReportedLevel) {
	for i, l := range side {
		price := stock.ReportedValue(l.Price)
		out[i] = stock.ReportedLevel{Price: &price, Quantity: &stock.ReportedValue{Number: l.Size.Number, Unit: l.Size.Unit, Missing: l.Size.Missing}}
	}
	return out
}

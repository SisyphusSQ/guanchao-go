// Package realtime 解码 TickFlow 的人民币股票报价、五档盘口和人民币 ETF 报价。
// 仅处理调用方已核实的标的。推送、REST 和历史 K 线的数量约定各自独立。
package realtime

import (
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SisyphusSQ/guanchao-go/v2/etf"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/stocklist"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// Units 记录调用方按账户、市场和产品核实的原报单位。空单位表示尚未证实。
// Volume 与 Depth 可填股或手，Amount 可填人民币元、千元或万元。不会自动换算。
type Units struct {
	Volume, Depth, Amount model.Unit
}

// Validate 检查数量和金额维度，保留未知单位。
func (u Units) Validate() error {
	for _, size := range []model.Unit{u.Volume, u.Depth} {
		if size != "" && size != model.UnitShare && size != model.UnitLot {
			return model.ErrInvalidRequest
		}
	}
	switch u.Amount {
	case "", model.UnitCurrency, model.UnitThousand, model.UnitTenThousand:
		return nil
	default:
		return model.ErrInvalidRequest
	}
}

// Reported 保留上游原数及单位证据。Unit 为空时不能用于口径换算。
// Number 为 nil 且 Missing 非空表示产品明确返回空值。
type Reported struct {
	Number   *model.Decimal
	Unit     model.Unit
	Currency model.Currency
	Missing  model.MissingKind
}

// Quote 保留价格、成交量额和可选的扩展列。百分比用小数比率表示。
type Quote struct {
	Last, PreviousClose, Open, High, Low    model.Value
	Volume, Amount                          Reported
	Change, ChangeRate, Amplitude, Turnover *model.Value
}

// Level 是来源原顺序的一档价格及数量。两列不能错位或用零补位。
type Level struct {
	Price model.Value
	Size  Reported
}

// Depth 保留两侧各自实际交付的档数，买卖档从一档起排列。
type Depth struct{ Bids, Asks []Level }

// Message 只承载一种类型。At 是来源的毫秒级时间，未据此推断推送有无延迟。
type Message struct {
	ID     model.InstrumentID
	Symbol string
	At     model.Instant
	Quote  *Quote
	Depth  *Depth
}

// Symbol 仅编码已明确场所的沪深北股票，不据代码推断币种或权益。
func Symbol(id model.InstrumentID) (string, error) {
	var suffix string
	switch id.Venue {
	case model.VenueXSHG:
		suffix = "SH"
	case model.VenueXSHE:
		suffix = "SZ"
	case model.VenueBJSE:
		suffix = "BJ"
	default:
		return "", model.ErrUnsupported
	}
	symbol := id.Code + "." + suffix
	if parsed, err := stocklist.ID(symbol, suffix, id.Code); err != nil || parsed != id {
		return "", model.ErrInvalidRequest
	}
	return symbol, nil
}

type fields = map[string]json.RawMessage

// Decode 读取一条原生频道数据或同结构的 REST 记录。只接受 CN 人民币股票。
// 缺少必需列为协议错误，明示 null 保留缺报。额外列不改变已知列的语义。
func Decode(topic string, raw []byte, units Units) (Message, error) {
	if err := units.Validate(); err != nil {
		return Message{}, err
	}
	return decode(topic, raw, units, model.InstrumentID{})
}

// DecodeETFQuote 仅用于本人已核实为人民币的沪深 ETF，按完整交易标识核实回显。
// volume 可为份或手，amount 可为元、千元或万元，未知留空。不会据此推断每手份数。
func DecodeETFQuote(raw []byte, id model.InstrumentID, volume, amount model.Unit) (Message, error) {
	if err := (etf.QuoteRequest{ID: id, Currency: model.CurrencyCNY}).Validate(); err != nil {
		return Message{}, err
	}
	if volume != "" && volume != model.UnitFundShare && volume != model.UnitLot || (Units{Amount: amount}).Validate() != nil {
		return Message{}, model.ErrInvalidRequest
	}
	return decode("quotes", raw, Units{Volume: volume, Amount: amount}, id)
}

func decode(topic string, raw []byte, units Units, expected model.InstrumentID) (Message, error) {
	var out Message
	var f fields
	if !utf8.Valid(raw) || strictjson.Decode(raw, &f) != nil {
		return out, model.ErrParse
	}
	var symbol, region string
	var ts int64
	if json.Unmarshal(f["region"], &region) != nil || region != "CN" || json.Unmarshal(f["symbol"], &symbol) != nil ||
		json.Unmarshal(f["timestamp"], &ts) != nil || ts <= 0 {
		return out, model.ErrProtocol
	}
	code, venue, _ := strings.Cut(symbol, ".")
	id := expected
	if expected.Asset == model.AssetETF {
		if code != expected.Code || expected.Venue == model.VenueXSHG && venue != "SH" || expected.Venue == model.VenueXSHE && venue != "SZ" {
			return out, model.ErrProtocol
		}
	} else {
		var err error
		id, err = stocklist.ID(symbol, venue, code)
		if err != nil {
			return out, model.ErrProtocol
		}
	}
	at, err := model.ParseInstant(time.UnixMilli(ts).UTC().Format("2006-01-02T15:04:05.000Z"))
	if err != nil {
		return out, model.ErrData
	}
	out = Message{ID: id, Symbol: symbol, At: at}
	switch topic {
	case "quotes":
		out.Quote, err = decodeQuote(f, units)
	case "depth":
		out.Depth, err = decodeDepth(f, units.Depth)
	default:
		err = model.ErrUnsupported
	}
	if err != nil {
		return Message{}, err
	}
	return out, nil
}

func number(raw json.RawMessage, unit model.Unit, currency model.Currency, signed bool) (Reported, error) {
	v := Reported{Unit: unit, Currency: currency}
	if len(raw) == 0 {
		return v, model.ErrProtocol
	}
	if string(raw) == "null" {
		v.Missing = model.MissingEmpty
		return v, nil
	}
	if (raw[0] < '0' || raw[0] > '9') && raw[0] != '-' {
		return v, model.ErrProtocol
	}
	n, err := (table.Cell{Raw: string(raw)}).Decimal()
	if err != nil || !signed && n.Sign() < 0 {
		return v, model.ErrData
	}
	v.Number = &n
	return v, nil
}

func quantity(raw json.RawMessage, unit model.Unit) (Reported, error) {
	if len(raw) > 0 && string(raw) != "null" {
		var n int64
		if json.Unmarshal(raw, &n) != nil {
			return Reported{}, model.ErrProtocol
		}
	}
	return number(raw, unit, "", false)
}

func value(raw json.RawMessage, unit model.Unit, signed bool) (model.Value, error) {
	var currency model.Currency
	if unit == model.UnitCurrency {
		currency = model.CurrencyCNY
	}
	n, err := number(raw, unit, currency, signed)
	return model.Value{Number: n.Number, Unit: unit, Currency: currency, Missing: n.Missing}, err
}

func decodeQuote(f fields, u Units) (*Quote, error) {
	var q Quote
	for _, pair := range []struct {
		key string
		to  *model.Value
	}{
		{"last_price", &q.Last}, {"prev_close", &q.PreviousClose}, {"open", &q.Open}, {"high", &q.High}, {"low", &q.Low},
	} {
		v, err := value(f[pair.key], model.UnitCurrency, false)
		if err != nil {
			return nil, err
		}
		*pair.to = v
	}
	var err error
	if q.Volume, err = quantity(f["volume"], u.Volume); err != nil {
		return nil, err
	}
	if q.Amount, err = number(f["amount"], u.Amount, model.CurrencyCNY, false); err != nil {
		return nil, err
	}
	if f["ext"] != nil && string(f["ext"]) != "null" {
		var ext fields
		if json.Unmarshal(f["ext"], &ext) != nil || string(ext["type"]) != `"cn_equity"` {
			return nil, model.ErrProtocol
		}
		for _, pair := range []struct {
			key    string
			unit   model.Unit
			to     **model.Value
			signed bool
		}{
			{"change_amount", model.UnitCurrency, &q.Change, true}, {"change_pct", model.UnitRatio, &q.ChangeRate, true},
			{"amplitude", model.UnitRatio, &q.Amplitude, false}, {"turnover_rate", model.UnitRatio, &q.Turnover, false},
		} {
			if ext[pair.key] == nil {
				continue
			}
			v, err := value(ext[pair.key], pair.unit, pair.signed)
			if err != nil {
				return nil, err
			}
			*pair.to = &v
		}
	}
	return &q, nil
}

func decodeDepth(f fields, unit model.Unit) (*Depth, error) {
	var d Depth
	for _, side := range []struct {
		prefix string
		dst    *[]Level
	}{{"bid", &d.Bids}, {"ask", &d.Asks}} {
		var prices, sizes []json.RawMessage
		if json.Unmarshal(f[side.prefix+"_prices"], &prices) != nil || json.Unmarshal(f[side.prefix+"_volumes"], &sizes) != nil ||
			prices == nil || sizes == nil || len(prices) != len(sizes) || len(prices) > 5 {
			return nil, model.ErrProtocol
		}
		levels := make([]Level, len(prices))
		var prev *model.Decimal
		for i, price := range prices {
			p, err := value(price, model.UnitCurrency, false)
			if err != nil {
				return nil, err
			}
			n, err := quantity(sizes[i], unit)
			if err != nil {
				return nil, err
			}
			// 原报零价与空值保留，不把占位档作为下一档的比较基准。
			if p.Number != nil && p.Number.Sign() > 0 {
				if prev != nil && (side.prefix == "bid" && p.Number.Cmp(*prev) >= 0 || side.prefix == "ask" && p.Number.Cmp(*prev) <= 0) {
					return nil, model.ErrData
				}
				prev = p.Number
			}
			levels[i] = Level{Price: p, Size: n}
		}
		*side.dst = levels
	}
	return &d, nil
}

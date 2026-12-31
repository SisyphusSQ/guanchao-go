package flow

import (
	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// BlockMoney 保留人民币计价的原数。Unit 为空表示来源未明确数量级，不能直接作为元使用。
type BlockMoney struct {
	Number  *model.Decimal
	Missing model.MissingKind
	Unit    model.Unit
}

// ReportedBlock 为单券、单日内一条交易原报。双方只保留来源披露的名称。
// Row 是响应位置，不能跨页或跨版本充当交易编号。
type ReportedBlock struct {
	TradingRow
	Buyer, Seller string
	Price, Amount *BlockMoney
	Quantity      *model.Value
}

var reportedBlockEP = guanchao.NewEndpoint[TradingDayQuery, ReportedBlock]("flow.reported_block", TradingDayQuery.scope)

// ReportedBlockEndpoint 读取大宗交易原报。按公开时点回放及核对交易身份请用 QueryBlocks。
func ReportedBlockEndpoint() *guanchao.Endpoint[TradingDayQuery, ReportedBlock] {
	ep := *reportedBlockEP
	return &ep
}

// BlockProof 是获权披露的业务日、稳定身份、公开证据和可比口径。
// 仅在独立确认对应产品的单位后填写 PriceUnit、AmountUnit。不能覆盖来源明确的单位。
type BlockProof struct {
	BlockDay
	TradeID, Evidence     string
	Published             model.Publication
	Basis                 stock.PriceBasis
	Trading               security.TradingStatus
	PriceUnit, AmountUnit model.Unit
}

func (v *BlockMoney) value(unit model.Unit) (*model.Value, error) {
	if v == nil {
		return nil, nil
	}
	if v.Unit != "" {
		if unit != "" && unit != v.Unit {
			return nil, model.ErrUnitMismatch
		}
		unit = v.Unit
	}
	if unit == "" {
		return nil, model.ErrInvalidUnit
	}
	return &model.Value{Number: v.Number, Missing: v.Missing, Currency: model.CurrencyCNY, Unit: unit}, nil
}

// BlockInput 转为可供 QueryBlocks 复算的一笔披露。允许没有可靠身份的观察行，
// 汇总时单列 Unidentified，不能用当前 Row 猜测成交号。
func (r ReportedBlock) BlockInput(p BlockProof) (BlockInput, error) {
	if p.ID != r.ID || p.Date != r.Day {
		return BlockInput{}, ErrBlockConflict
	}
	if err := checkDisclosureDate(p.Published, r.Day); err != nil {
		return BlockInput{}, err
	}
	price, err := r.Price.value(p.PriceUnit)
	if err != nil {
		return BlockInput{}, err
	}
	amount, err := r.Amount.value(p.AmountUnit)
	if err != nil {
		return BlockInput{}, err
	}
	b := BlockInput{ID: r.ID, Date: r.Day, TradeID: p.TradeID, Evidence: p.Evidence, Published: p.Published,
		Buyer: r.Buyer, Seller: r.Seller, Basis: p.Basis, Trading: p.Trading, Currency: model.CurrencyCNY,
		Price: price, Quantity: r.Quantity, Amount: amount}
	if _, err := normalizeBlock(b); err != nil {
		return BlockInput{}, err
	}
	return b.clone(), nil
}

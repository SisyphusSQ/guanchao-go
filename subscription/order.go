package subscription

// SequenceState 描述本次到达与同一编号域内已见序号的关系。
type SequenceState string

const (
	Unsequenced   SequenceState = "unsequenced" // 未提供可用的连续序号
	First         SequenceState = "first"       // 建立基线
	NextNumber    SequenceState = "next"
	Replay        SequenceState = "replay"         // 窗口内已见，不能据此丢弃修订数据
	Late          SequenceState = "late"           // 窗口内首次见到的低序号
	OutsideWindow SequenceState = "outside_window" // 无法再判重
	Jump          SequenceState = "jump"           // 高水位跳号，尚不能断言永久丢失
	Restart       SequenceState = "restart"        // 来源明确重置
)

// Ordering 在 Jump 时给出当时尚未看到的闭区间 [From, To]。
type Ordering struct {
	State    SequenceState
	From, To uint64
}

// SequenceWindow 跟踪一个来自供应商、步长为一的连续编号域。
// 同一来源按其协议分频道、分区或证券各持有一个窗口，串行调用。
// 零值可直接使用。最近 64 个序号可判重，保留固定大小的状态。
type SequenceWindow struct {
	high uint64
	seen uint64
}

// Observe 接收原序号（包括零），reset 只能来自协议明确的重置。
// 缺序号时丢弃邻接关系，下一条有序号的消息重新建立基线。
// 不使用时间戳、价格或接收次序推断来源序列，也不丢弃或重排行情。
func (w *SequenceWindow) Observe(number *uint64, reset bool) Ordering {
	if number == nil {
		*w = SequenceWindow{}
		return Ordering{State: Unsequenced}
	}
	n := *number
	if reset || w.seen == 0 {
		w.high, w.seen = n, 1
		if reset {
			return Ordering{State: Restart}
		}
		return Ordering{State: First}
	}
	if n > w.high {
		prev := w.high
		w.seen = w.seen<<(n-prev) | 1
		w.high = n
		if n-prev > 1 {
			return Ordering{State: Jump, From: prev + 1, To: n - 1}
		}
		return Ordering{State: NextNumber}
	}
	offset := w.high - n
	if offset >= 64 {
		return Ordering{State: OutsideWindow}
	}
	bit := uint64(1) << offset
	if w.seen&bit != 0 {
		return Ordering{State: Replay}
	}
	w.seen |= bit
	return Ordering{State: Late}
}

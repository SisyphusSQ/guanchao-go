package indicator

import "math/big"

// moments 记录均值和离均差平方和，同时保留 KDJ 所需的高低点。
// 直接合并中心矩，避免用两个大数之差计算小方差。
type moments struct {
	count     int
	mean, m2  float64
	high, low *big.Rat
}

func (m moments) add(p price) moments {
	if p.gap {
		return m
	}
	return m.merge(moments{count: 1, mean: p.close, high: p.high, low: p.low})
}

func (m moments) merge(b moments) moments {
	if m.count == 0 {
		return b
	}
	if b.count == 0 {
		return m
	}
	delta := b.mean - m.mean
	weight := float64(b.count) / float64(m.count+b.count)
	m.mean += delta * weight
	m.m2 += b.m2 + delta*delta*float64(m.count)*weight
	m.count += b.count
	if m.high != nil {
		if b.high.Cmp(m.high) > 0 {
			m.high = b.high
		}
		if b.low.Cmp(m.low) < 0 {
			m.low = b.low
		}
	}
	return m
}

// 每 n 根分成一块。跨块窗口由上一块的后缀与本块截至当前的前缀合并。
// 每个样本最多加入两次，不反复减去旧值，也不依赖尚未到来的数据。
func windows(input []price, n int, yield func(int, moments, Missing)) {
	var prefix moments
	var suffix []moments
	for i, p := range input {
		pos := i % n
		if pos == 0 && i > 0 {
			prefix = moments{}
			if suffix == nil {
				suffix = make([]moments, n)
			}
			var tail moments
			for j := n - 1; j > 0; j-- {
				tail = tail.add(input[i-n+j])
				suffix[j] = tail
			}
		}
		prefix = prefix.add(p)
		window := prefix
		if pos+1 < n && suffix != nil {
			window = window.merge(suffix[pos+1])
		}
		switch {
		case p.gap:
			yield(i, moments{}, Gap)
		case window.count < n:
			yield(i, moments{}, Warmup)
		default:
			yield(i, window, "")
		}
	}
}

// smooth 以首 n 项均值起步，随后按给定权重递推。
type smooth struct {
	count int
	mean  float64
}

func (s *smooth) add(x float64, n int, weight float64) bool {
	if s.count < n {
		s.count++
		weight = 1 / float64(s.count)
	}
	if weight == 1 {
		s.mean = x
	} else {
		s.mean += weight * (x - s.mean)
	}
	return s.count == n
}

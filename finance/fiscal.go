package finance

import (
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// fiscalQuarter 保留财年首日。只对整月财年做季度切分，不用固定天数跨闰年。
type fiscalQuarter struct {
	start  time.Time
	number int
}

func parseQuarter(period model.DateRange) (fiscalQuarter, error) {
	start, err := time.Parse(time.DateOnly, string(period.Start))
	if err != nil || start.Day() != 1 {
		return fiscalQuarter{}, ErrIncomparable
	}
	for n := 1; n <= 4; n++ {
		f := fiscalQuarter{start, n}
		if f.cumulative().End == period.End {
			return f, nil
		}
	}
	return fiscalQuarter{}, ErrIncomparable
}

func (f fiscalQuarter) previous() fiscalQuarter {
	if f.number == 1 {
		return fiscalQuarter{f.start.AddDate(-1, 0, 0), 4}
	}
	f.number--
	return f
}

func (f fiscalQuarter) priorYear() fiscalQuarter {
	return fiscalQuarter{f.start.AddDate(-1, 0, 0), f.number}
}

func (f fiscalQuarter) cumulative() model.DateRange {
	return model.DateRange{
		Start: model.Date(f.start.Format(time.DateOnly)),
		End:   model.Date(f.start.AddDate(0, f.number*3, -1).Format(time.DateOnly)),
	}
}

func (f fiscalQuarter) single() model.DateRange {
	dates := f.cumulative()
	dates.Start = model.Date(f.start.AddDate(0, (f.number-1)*3, 0).Format(time.DateOnly))
	return dates
}

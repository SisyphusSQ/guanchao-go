package nsdp

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/model"
)

type rawRow struct {
	unit, label       string
	values            [2]string
	layout, duplicate bool
}

type snapshot struct {
	updated model.Date
	rows    map[Series]rawRow
}

type header struct {
	title, units, checked, periods, financial bool
	sector, section                           string
	snapshot
	updateCount int
}

var pageDate = regexp.MustCompile(`dateoflastupdate:?([a-z]{3,9})([0-9]{1,2}),([0-9]{4})`)

func (h *header) visit(cells []column) {
	name := key(cells[0].text)
	if !h.title {
		if strings.Contains(name, "nationalsummarydatapage") && strings.Contains(name, "nsdp") {
			h.title = true
		}
		return
	}
	if !h.units {
		var b strings.Builder
		for _, c := range cells {
			b.WriteString(c.text)
		}
		text := key(b.String())
		h.updateCount += strings.Count(text, "dateoflastupdate")
		if u := pageDate.FindStringSubmatch(text); u != nil {
			for _, layout := range []string{"Jan 2 2006", "January 2 2006"} {
				if d, e := time.Parse(layout, strings.Join(u[1:], " ")); e == nil {
					h.updated = model.Date(d.Format(time.DateOnly))
					break
				}
			}
		}
		if len(cells) >= 3 && key(cells[0].text) == "sddsdatacategoryandcomponent" && key(cells[1].text) == "unitdescription" && key(cells[2].text) == "observations" {
			h.units = true
			h.checked = cells[0].position != 1 || cells[1].position != 2 || cells[2].position != 3
		}
		return
	}
	if !h.periods {
		// 主标题前两列若未跨行，下一行须为它们保留空格。不能借其他部门的表头。
		if !h.checked {
			h.periods = periodHeaders(cells)
			h.checked = true
		}
		return
	}
	switch name {
	case "realsector", "financialsector", "fiscalsector", "externalsector":
		h.sector, h.section = name, ""
		if name == "financialsector" {
			h.financial = len(cells) >= 5 && cells[0].position == 1 && cells[1].position == 2 && key(cells[1].text) == "unitdescription" && periodHeaders(cells[2:])
		}
		return
	case "nationalaccountsaggregates":
		if h.sector == "realsector" {
			h.section = "accounts"
		}
	case "priceindices":
		if h.sector == "realsector" {
			h.section = "prices"
		}
	case "depositorycorporationssurvey—formerlyanalyticalaccountsofthebankingsector":
		if h.sector == "financialsector" {
			h.section = "depository"
		}
	case "centralbanksurvey—formerlyanalyticalaccountsofthecentralbank", "labormarket":
		h.section = ""
	}
	for series, spec := range specs {
		if h.section != spec.section || name != key(spec.label) {
			continue
		}
		if h.rows == nil {
			h.rows = make(map[Series]rawRow)
		}
		_, exists := h.rows[series]
		row := rawRow{duplicate: exists, layout: len(cells) >= 5 && (h.section != "depository" || h.financial)}
		if row.layout {
			for i, cell := range cells[:5] {
				if cell.position != i+1 || cell.rows != 1 || cell.columns != 1 {
					row.layout = false
				}
			}
			row.unit, row.label = cells[1].text, cells[2].text
			row.values = [2]string{cells[3].text, cells[4].text}
		}
		h.rows[series] = row
	}
}

func periodHeaders(cells []column) bool {
	// 主表最前两列可以跨行，或在期标行留空。
	for len(cells) > 0 && cells[0].position > 0 && cells[0].position < 3 && key(cells[0].text) == "" {
		cells = cells[1:]
	}
	if len(cells) < 3 {
		return false
	}
	for i, title := range []string{"dateoflatestdata", "latestdata", "dataforpreviousperiod"} {
		c := cells[i]
		if c.position != i+3 || c.columns != 1 || c.rows != 1 || key(c.text) != title {
			return false
		}
	}
	return true
}

func parse(ctx context.Context, b []byte) (snapshot, error) {
	tables := map[int]*header{}
	err := rows(ctx, b, func(id int, cells []column) {
		if tables[id] == nil {
			tables[id] = new(header)
		}
		tables[id].visit(cells)
	})
	if err != nil {
		return snapshot{}, err
	}
	var main *header
	for _, t := range tables {
		if !t.title {
			continue
		}
		if main != nil {
			return snapshot{}, model.NewError(model.ErrData, guanchao.ErrKeyConflict)
		}
		main = t
	}
	if main == nil || !main.periods || main.updateCount != 1 || main.updated == "" {
		return snapshot{}, model.ErrProtocol
	}
	return main.snapshot, nil
}

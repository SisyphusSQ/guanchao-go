package sector

import (
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

// Directory 保存一个自备来源和与其匹配的证券目录，构建后只读。
type Directory struct {
	source     string
	securities *security.Directory
	windows    []window
}

type window struct {
	key      Key
	dates    model.DateRange
	snapshot bool
	releases []release
}

type release struct {
	Header
	nodes  []Node
	byCode map[string]Node
	byID   map[security.ID][]numbered
}

type numbered struct {
	Assignment
	row int
}

type fileArchive struct{ Archive }

func (a *fileArchive) UnmarshalJSON(raw []byte) error {
	return strictjson.Decode(raw, &a.Archive)
}

// Read 读取自备 []Archive JSON。同一体系版本、同一日期窗口的后续档案整版替代旧版。
// 证券 ID 必须沿用 securities 的命名空间，不从公司名字生成任何标签。
func Read(source string, input io.Reader, securities *security.Directory) (*Directory, error) {
	if input == nil || securities == nil {
		return nil, model.ErrInvalidRequest
	}
	dec := json.NewDecoder(input)
	var files []fileArchive
	if err := dec.Decode(&files); err != nil {
		return nil, model.NewError(model.ErrParse, err)
	}
	if dec.Decode(new(json.RawMessage)) != io.EOF {
		return nil, model.ErrParse
	}
	d := &Directory{source: source, securities: securities}
	if len(files) == 0 || d.meta(files[0].Key.Market, files[0].Dates).Validate() != nil {
		return nil, model.ErrInvalidRequest
	}
	for i, f := range files {
		if err := d.add(f.Archive); err != nil {
			return nil, model.NewError(model.ErrData, fmt.Errorf("archive %d: %w", i+1, err))
		}
	}
	return d, nil
}

func (d *Directory) add(a Archive) error {
	if !a.Key.valid() || a.Key.Version == "" || a.Dates.Validate() != nil || a.Snapshot && a.Dates.Start != a.Dates.End ||
		strings.TrimSpace(a.Edition) == "" || strings.TrimSpace(a.Scope) == "" || len(a.Nodes) == 0 || a.Complete && a.Rows == nil || !validTime(a.Published) ||
		a.Collected != nil && a.Collected.String() == "" {
		return ErrInvalidArchive
	}
	r := release{Header: a.Header, nodes: a.Nodes, byCode: make(map[string]Node, len(a.Nodes)), byID: map[security.ID][]numbered{}}
	for _, n := range a.Nodes {
		_, duplicate := r.byCode[n.Code]
		if duplicate || strings.TrimSpace(n.Code) == "" || n.Level < 1 || (n.Level == 1) != (n.Parent == "") {
			return ErrInvalidArchive
		}
		r.byCode[n.Code] = n
	}
	// 父级必须存在且严格下降一级，既防止成环，也不从代码前缀猜层级。
	for _, n := range a.Nodes {
		if n.Parent != "" && r.byCode[n.Parent].Level != n.Level-1 {
			return ErrInvalidArchive
		}
	}
	for i, row := range a.Rows {
		if strings.TrimSpace(string(row.ID)) == "" || !a.validChange(row.Enter) ||
			row.Leave != nil && (row.Leave.Day <= row.Enter.Day || !a.validChange(*row.Leave)) {
			return fmt.Errorf("%w: row %d", ErrInvalidArchive, i+1)
		}
		r.byID[row.ID] = append(r.byID[row.ID], numbered{Assignment: row, row: i + 1})
	}
	for i := range d.windows {
		w := &d.windows[i]
		if w.key != a.Key || a.Dates.Start > w.dates.End || w.dates.Start > a.Dates.End {
			continue
		}
		if a.Dates != w.dates || w.snapshot != a.Snapshot || a.Scope != w.releases[0].Scope {
			return model.ErrVersionConflict
		}
		// 相同批次重复取得时保留最早已知时刻。字典、归属或公开信息改变仍须独立选版。
		for j, old := range w.releases {
			if old.Edition != r.Edition {
				continue
			}
			old.Collected = r.Collected
			if !reflect.DeepEqual(old, r) {
				continue
			}
			at := w.releases[j].Collected
			if r.Collected != nil && (at == nil || r.Collected.Time().Before(at.Time())) {
				w.releases[j].Collected = r.Collected
			}
			return nil
		}
		w.releases = append(w.releases, r)
		return nil
	}
	d.windows = append(d.windows, window{a.Key, a.Dates, a.Snapshot, []release{r}})
	return nil
}

func validTime(p model.Publication) bool {
	_, err := model.LatestPublished([]model.VersionTimes{{Published: p}})
	return err == nil
}

func (a Archive) validChange(c Change) bool {
	return c.Day.Validate() == nil && a.Dates.Contains(c.Day) && validTime(c.Published)
}

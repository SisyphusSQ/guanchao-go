package capabilities_test

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type row map[string]string

func readCSV(t *testing.T, file string) []row {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(bytes.NewReader(data)).ReadAll()
	if err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	if len(records) < 2 {
		t.Fatalf("%s: 缺少数据行", file)
	}
	var rows []row
	for i, record := range records[1:] {
		r := row{}
		for j, key := range records[0] {
			if _, ok := r[key]; ok || key == "" {
				t.Fatalf("%s: 列名为空或重复 %q", file, key)
			}
			if strings.TrimSpace(record[j]) != record[j] {
				t.Errorf("%s:%d: %s 含首尾空白", file, i+2, key)
			}
			r[key] = record[j]
		}
		rows = append(rows, r)
	}
	return rows
}

// M1 子卡归属独立于矩阵。一个 Execution 可以交付多种能力，反向只能有一个主责。
func taskOwners() map[string]string {
	groups := map[string]string{
		"TOO-812": "829",
		"TOO-813": "833 834 835 836 837 838",
		"TOO-814": "839 840 841 842 843 844",
		"TOO-816": "845 848 854 856 857",
		"TOO-815": "846 849 850 851 852",
		"TOO-817": "847 853 855 858 859",
		"TOO-818": "860 862 863 864",
		"TOO-819": "861 865 866 867 868 869",
		"TOO-820": "870 871 872 873 875",
		"TOO-822": "874 877 880 882 884",
		"TOO-821": "876 878 879 881",
		"TOO-823": "883 885 886 887 888 890",
		"TOO-824": "889 891 892 893 894",
		"TOO-825": "895 897 898 899",
		"TOO-827": "896 900 901 903 904 905",
		"TOO-826": "902 906 907 908 909",
	}
	owners := map[string]string{}
	for master, numbers := range groups {
		for _, n := range strings.Fields(numbers) {
			owners["TOO-"+n] = master
		}
	}
	return owners
}

func checkStatus(r row) error {
	for key, values := range map[string]string{
		"kind":           "task support archive",
		"plan":           "sdk file online data index compute disabled",
		"review":         "pending approved local disabled",
		"implementation": "planned partial implemented excluded",
		"verification":   "unrun blocked failed verified excluded",
		"supported":      "yes no",
	} {
		if !slices.Contains(strings.Fields(values), r[key]) {
			return fmt.Errorf("%s 取值未知 %q", key, r[key])
		}
	}
	if r["kind"] == "archive" {
		if r["plan"] != "disabled" || r["review"] != "disabled" || r["implementation"] != "excluded" || r["verification"] != "excluded" || r["supported"] != "no" {
			return fmt.Errorf("历史处置不能计入实现或支持范围")
		}
		return nil
	}
	if r["plan"] == "disabled" || r["implementation"] == "excluded" || r["verification"] == "excluded" {
		return fmt.Errorf("排除项应单列归档")
	}
	if r["review"] == "local" && r["plan"] != "compute" && r["plan"] != "sdk" {
		return fmt.Errorf("外部资料需要独立准入")
	}
	if r["implementation"] != "planned" && (r["api"] == "" || r["version"] == "" || r["evidence"] == "") {
		return fmt.Errorf("实现缺少 API、版本或证据")
	}
	if r["verification"] != "unrun" && r["evidence"] == "" {
		return fmt.Errorf("缺少验收或阻塞记录")
	}
	if r["verification"] == "verified" && r["implementation"] != "implemented" {
		return fmt.Errorf("未完整实现就已验证")
	}
	if r["supported"] == "yes" && (r["verification"] != "verified" || (r["review"] != "approved" && r["review"] != "local")) {
		return fmt.Errorf("没有通过准入或验收就声明支持")
	}
	return nil
}

func TestTasks(t *testing.T) {
	owners := taskOwners()
	byID := map[string]row{}
	counts := map[string]int{}
	for i, r := range readCSV(t, "tasks.csv") {
		id := r["id"]
		if id == "" || byID[id] != nil {
			t.Errorf("tasks.csv:%d: 任务 ID 为空或重复 %q", i+2, id)
		}
		byID[id] = r
		counts[r["kind"]]++
		if r["master"] == "" || owners[r["execution"]] != r["master"] {
			t.Errorf("%s: 主责缺失、多重或与领域不符 %q / %q", id, r["master"], r["execution"])
		}
		for _, key := range []string{"goal", "scope", "acceptance"} {
			if r[key] == "" {
				t.Errorf("%s: 缺少 %s", id, key)
			}
		}
		if err := checkStatus(r); err != nil {
			t.Errorf("%s: %v", id, err)
		}
	}
	for _, r := range byID {
		delete(owners, r["execution"])
	}
	if len(owners) > 0 {
		t.Errorf("未关联的 M1 执行卡 %v", owners)
	}
	t.Logf("共 %d 个独立条目，用户任务 %d、支撑 %d、归档 %d", len(byID), counts["task"], counts["support"], counts["archive"])
}

// 原表第 11 行与第 10 行共用入口，第 18 行是本地历史，第 55 行拆成两个入口。
func TestReferenceCoverage(t *testing.T) {
	tasks := map[string]row{}
	for _, r := range readCSV(t, "tasks.csv") {
		tasks[r["id"]] = r
	}
	sources := map[string]bool{}
	for i := 1; i <= 37; i++ {
		sources[fmt.Sprintf("s%02d", i)] = false
	}
	for _, source := range strings.Fields("local x-search x-news x-pools x-watch x-moves x-heat x-notice") {
		sources[source] = false
	}
	domains := map[string]int{}
	primary := map[string]bool{}
	roles := map[string]int{}
	refs := readCSV(t, "references.csv")
	if len(refs) != 108 {
		t.Fatalf("107 原行含一条拆分，期望 108 条记录，得到 %d", len(refs))
	}
	entry, prevLine := 0, 0
	for i, r := range refs {
		pos := i + 1
		if pos > 55 {
			pos--
		}
		if r["row"] != strconv.Itoa(pos) {
			t.Errorf("references.csv:%d: 原行号应为 %d", i+2, pos)
		}
		line, err := strconv.Atoi(r["line"])
		if err != nil || line < 162 || line > 372 || (i == 55 && line != prevLine) || (i != 55 && line <= prevLine) {
			t.Errorf("原行 %d: 上游行号错误 %q", pos, r["line"])
		}
		prevLine = line
		if r["name"] == "" || r["rationale"] == "" || !slices.Contains([]string{"review", "metadata", "file", "calculate", "disabled"}, r["decision"]) {
			t.Errorf("原行 %d: 名称、处置或依据缺失", pos)
		}
		task := r["task"]
		if tasks[task] == nil {
			t.Errorf("原行 %d: 无主责任务 %q", pos, task)
		}
		if r["related"] != "" {
			for _, id := range strings.Split(r["related"], "|") {
				if tasks[id] == nil || id == task {
					t.Errorf("原行 %d: 无效的协作项 %q", pos, id)
				}
			}
		}
		for _, source := range strings.Split(r["sources"], "|") {
			if _, ok := sources[source]; !ok {
				t.Errorf("原行 %d: 来源未知 %q", pos, source)
			}
			sources[source] = true
		}

		role := "primary"
		switch {
		case pos == 11:
			role = "alias"
		case pos == 18:
			role = "local"
		case pos >= 96:
			role = "backup"
		}
		roles[r["role"]]++
		if r["role"] != role {
			t.Errorf("原行 %d: 角色应为 %s", pos, role)
		}
		if role == "alias" || role == "local" {
			if r["entry"] != "" || task != refs[i-1]["task"] {
				t.Errorf("原行 %d: 须并入上一行任务且不编号", pos)
			}
			continue
		}
		entry++
		if r["entry"] != strconv.Itoa(entry) {
			t.Errorf("原行 %d: 入口编号应为 %d", pos, entry)
		}
		domains[tasks[task]["master"]]++
		if role == "primary" {
			primary[task] = true
		} else if !primary[task] {
			t.Errorf("原行 %d: 备用路径没有对应主任务 %q", pos, task)
		}
	}
	for id, ok := range sources {
		if !ok {
			t.Errorf("来源 %s 未关联", id)
		}
	}
	if entry != 106 || roles["primary"] != 94 || roles["backup"] != 12 {
		t.Errorf("入口计数错误 %d %v", entry, roles)
	}
	want := map[string]int{
		"TOO-812": 1, "TOO-815": 1, "TOO-816": 6, "TOO-817": 7, "TOO-818": 6, "TOO-819": 4, "TOO-820": 14,
		"TOO-821": 10, "TOO-822": 6, "TOO-823": 16, "TOO-824": 8, "TOO-825": 2, "TOO-826": 15, "TOO-827": 10,
	}
	if !maps.Equal(domains, want) {
		t.Errorf("与 TOO-829 初始归属不符 %v", domains)
	}
	if refs[8]["decision"] != "disabled" || tasks[refs[8]["task"]]["kind"] != "archive" {
		t.Error("失效行情须保持停用归档")
	}
	if refs[17]["sources"] != "local" || refs[17]["decision"] != "file" {
		t.Error("北向历史限自有文件")
	}
	if refs[54]["task"] != "signal.moves" || refs[55]["task"] != "signal.count" {
		t.Error("异动明细与统计应分别归属")
	}
	t.Logf("107 个原行，%d 个入口，角色分布 %v，归并后 %d 个主责条目", entry, roles, len(primary))
}

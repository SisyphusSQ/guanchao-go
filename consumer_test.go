package guanchao_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// TestExternalConsumer 在仓库外生成独立模块，防止 go.work 或仓库私有包掩盖接入问题。
func TestExternalConsumer(t *testing.T) {
	testConsumer(t, "consumer", false, []string{"CN XSHE stock 000001", "partial", "unauthorized", "not_covered", "canceled", "timeout"})
}

// TestExternalDailyProvider 在消费方模块运行公开契约测试及日线示例。
func TestExternalDailyProvider(t *testing.T) {
	testConsumer(t, "customdaily", true, []string{
		"my-ledger 000007 2024-04-01 12.30 CNY",
		"my-ledger 000007 2024-04-02 12.50 CNY",
		"partial 2024-04-03 2024-04-03 data",
		"empty true", "minute unsupported", "stop canceled",
	})
}

// TestExternalPagination 在独立模块中从批量子项恢复未确认页。
func TestExternalPagination(t *testing.T) {
	testConsumer(t, "pagination", true, []string{"恢复后共 2 页，3 条记录", "第一项 3 条记录，第二项拒权"})
}

// TestExternalClientWorkflow 在独立模块串联能力检查、账号、重试、分页、续取、切换与对比。
func TestExternalClientWorkflow(t *testing.T) {
	testConsumer(t, "fallback", true, []string{
		"primary timeout", "standby 2024-04-01 2024-04-02",
		"2024-04-01 1230 cent = 12.30 CNY", "2024-04-02 missing control",
	})
}

// TestExternalPublicDaily 确认免注册示例能在仓库外构建，默认不联网或打开文件。
func TestExternalPublicDaily(t *testing.T) {
	testConsumer(t, "publicdaily", false, []string{"未联网", "-research", "-sh1"})
}

// TestExternalPublicMinutes 从独立模块引入分钟读取器。默认运行不访问档案或写入行情。
func TestExternalPublicMinutes(t *testing.T) {
	testConsumer(t, "publicminutes", false, []string{"未联网", "-research", "-symbol"})
}

// TestExternalTradeDetails 检查无序号文件的消费结果和在线示例的默认行为。
func TestExternalTradeDetails(t *testing.T) {
	testConsumer(t, "tradedetails", false, []string{"共 4 行", "缺源序号 4 行", "缺成交量 1 行", "市场覆盖已验证 false", "独立汇总已核对 false"})
	testConsumer(t, "publictrades", false, []string{"未联网", "-research", "-symbol"})
}

// TestExternalReconciliation 用仓库外模块核对合成字段，并单独确认可选扩展的预检结果。
func TestExternalReconciliation(t *testing.T) {
	testConsumer(t, "reconcile", true, []string{"合成输入", "synthetic-decimal", "synthetic-binary", "equal=5", "binary32=1"})
}

func testConsumer(t *testing.T, name string, contract bool, expected []string) {
	t.Helper()
	sdk, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	paths, err := filepath.Glob(filepath.Join("examples", name, "*.go"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("示例文件 %s: %v", name, err)
	}
	dir := t.TempDir()
	// 临时模块不继承被替换模块的校验和。离线验证也要核对已锁定的依赖。
	for _, path := range append(paths, "go.sum") {
		source, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, filepath.Base(path)), source, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	runGo := func(args ...string) {
		t.Helper()
		cmd := exec.Command(filepath.Join(runtime.GOROOT(), "bin", "go"), args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOWORK=off", "CGO_ENABLED=0", "GOTOOLCHAIN=local",
			"GOPROXY=off", "GONOPROXY=none")
		out, err := cmd.CombinedOutput()
		out = bytes.ReplaceAll(out, []byte(sdk), []byte("[local]"))
		out = bytes.ReplaceAll(out, []byte(dir), []byte("[consumer]"))
		if err != nil {
			t.Fatalf("go %s failed\n%s", args[0], out)
		}
		if len(out) > 0 {
			t.Logf("%s", out)
		}
	}
	const path = "github.com/SisyphusSQ/guanchao-go/v2"
	runGo("version")
	runGo("mod", "init", "example.org/"+name)
	runGo("mod", "edit", "-require="+path+"@v2.0.0", "-replace="+path+"="+sdk)
	runGo("mod", "download", "all")
	// 文件适配器会引入间接依赖。只整理临时工程，再用只读模式验证真实消费路径。
	runGo("mod", "tidy")
	runGo("list", "-m", "-f", "{{.Path}}{{if .Version}} {{.Version}}{{end}}{{if .Replace}} => [local]{{end}}", "all")
	if contract {
		runGo("test", "-mod=readonly", "-v", ".")
	}
	runGo("build", "-mod=readonly", "-o", "consumer", ".")

	// 在空工作目录执行，避免继承个人账号、文件和其他运行环境配置。
	cmd := exec.Command(filepath.Join(dir, "consumer"))
	cmd.Dir = t.TempDir()
	cmd.Env = []string{"HOME=" + cmd.Dir}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("consumer: %v\n%s", err, out)
	}
	for _, want := range expected {
		if !bytes.Contains(out, []byte(want)) {
			t.Fatalf("consumer missing %q in output:\n%s", want, out)
		}
	}
	t.Logf("consumer: %s", out)
	files, err := os.ReadDir(cmd.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 0 {
		t.Errorf("consumer created files: %v", files)
	}
}

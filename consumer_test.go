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
	sdk, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.ReadFile("examples/consumer/main.go")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), source, 0o600); err != nil {
		t.Fatal(err)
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
	const path = "github.com/SisyphusSQ/guanchao-go"
	runGo("version")
	runGo("mod", "init", "example.org/consumer")
	runGo("mod", "edit", "-require="+path+"@v0.0.0", "-replace="+path+"="+sdk)
	runGo("mod", "download")
	runGo("list", "-m", "-f", "{{.Path}}{{if .Version}} {{.Version}}{{end}}{{if .Replace}} => [local]{{end}}", "all")
	runGo("build", "-mod=readonly", "-o", "consumer", ".")

	// 在空工作目录执行，避免继承个人账号、文件和其他运行环境配置。
	cmd := exec.Command(filepath.Join(dir, "consumer"))
	cmd.Dir = t.TempDir()
	cmd.Env = []string{"HOME=" + cmd.Dir}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("consumer: %v\n%s", err, out)
	}
	for _, want := range []string{"CN XSHE stock 000001", "partial", "unauthorized", "not_covered", "canceled", "timeout"} {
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

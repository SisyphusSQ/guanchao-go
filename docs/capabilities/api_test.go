package capabilities_test

import (
	"go/ast"
	"go/build"
	"go/doc"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPublicEntries 检查任务表中实际列出的入口，不把只有内部实现的名称当作公共 API。
// 这里只核对符号是否存在，签名和调用行为由独立消费测试检查。
func TestPublicEntries(t *testing.T) {
	root := filepath.Join("..", "..")
	names := publicNames(t, root)
	for _, r := range readCSV(t, "tasks.csv") {
		if r["api"] == "" {
			continue
		}
		for _, api := range strings.Split(r["api"], "|") {
			if names[api] {
				continue
			}
			if strings.HasPrefix(api, "scripts/") && fs.ValidPath(api) {
				info, err := os.Stat(filepath.Join(root, api))
				if err == nil && info.Mode().IsRegular() {
					continue
				}
			}
			t.Errorf("%s 的公开入口 %q 不存在", r["id"], api)
		}
	}
}

func publicNames(t *testing.T, root string) map[string]bool {
	t.Helper()
	byDir := make(map[string][]*ast.File)
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := entry.Name()
		if entry.IsDir() {
			if path != root && (strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") ||
				name == "internal" || name == "vendor" || name == "testdata" || name == "examples") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		dir := filepath.Dir(path)
		ok, err := build.Default.MatchFile(dir, name)
		if err != nil || !ok {
			return err
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		if file.Name.Name != "main" {
			byDir[dir] = append(byDir[dir], file)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	names := make(map[string]bool)
	for dir, files := range byDir {
		pkg, err := doc.NewFromFiles(fset, files, dir)
		if err != nil {
			t.Fatal(err)
		}
		prefix := pkg.Name + "."
		for _, f := range pkg.Funcs {
			names[prefix+f.Name] = true
		}
		for _, typ := range pkg.Types {
			names[prefix+typ.Name] = true
			for _, f := range typ.Funcs {
				names[prefix+f.Name] = true
			}
			for _, m := range typ.Methods {
				names[prefix+typ.Name+"."+m.Name] = true
			}
		}
	}
	return names
}

package tests

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const module = "github.com/everfid-ever/pnl-engine/"

func TestArchitectureBoundaries(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	// Match psych-core-api's generated-contract and field-injection baseline.
	allowed := map[string][]string{
		"biz/adaptor/controller/":  {"biz/application/dto/", "provider", "pkg/httpx"},
		"biz/adaptor/router/":      {"biz/adaptor/controller/", "biz/adaptor/router/"},
		"biz/adaptor/httpcompat/":  {"biz/adaptor/router", "provider", "pkg/"},
		"biz/adaptor/csvimport/":   {"pkg/"},
		"biz/application/dto/":     {"biz/application/dto/"},
		"biz/application/service/": {"biz/application/", "biz/domain/", "biz/infra/", "pkg/"},
		"biz/domain/pnl/":          {},
		"biz/domain/portfolio/":    {"biz/domain/pnl", "biz/application/dto/", "biz/infra/", "pkg/errorx"},
		"biz/infra/mapper/mysql/":  {"biz/domain/"},
		"biz/conf/":                {"biz/domain/pnl", "pkg/"},
		"cmd/":                     {"biz/application/", "biz/domain/pnl", "biz/conf", "biz/adaptor/", "pkg/", "provider"},
		"pkg/":                     {"pkg/", "biz/application/dto/"},
	}

	err = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if strings.HasPrefix(rel, "internal/") {
			t.Errorf("legacy parallel implementation: %s", rel)
		}
		fs := token.NewFileSet()
		file, err := parser.ParseFile(fs, path, nil, 0)
		if err != nil {
			return err
		}
		imports := map[string]string{}
		for _, imp := range file.Imports {
			dependency, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return err
			}
			name := filepath.Base(dependency)
			if imp.Name != nil {
				name = imp.Name.Name
			}
			imports[name] = dependency
			if strings.HasPrefix(dependency, module+"tests/") && !strings.HasPrefix(rel, "tests/") {
				t.Errorf("test fixture imported by production: %s", rel)
			}
			if strings.HasPrefix(dependency, module) {
				target := strings.TrimPrefix(dependency, module)
				for layer, prefixes := range allowed {
					if strings.HasPrefix(rel, layer) {
						ok := false
						for _, prefix := range prefixes {
							if strings.HasPrefix(target, prefix) {
								ok = true
							}
						}
						if !ok {
							t.Errorf("%s imports forbidden %s", rel, target)
						}
					}
				}
			}
			if strings.HasPrefix(rel, "biz/domain/") || strings.HasPrefix(rel, "biz/application/service/") {
				if dependency == "os" || (strings.HasPrefix(dependency, "net/") && dependency != "net/url") || strings.HasPrefix(dependency, "database/") {
					t.Errorf("I/O dependency %s in %s", dependency, rel)
				}
			}
			if (strings.HasPrefix(rel, "biz/domain/") || strings.HasPrefix(rel, "biz/application/service/")) && strings.HasPrefix(dependency, "github.com/cloudwego/hertz/") {
				t.Errorf("framework dependency in business layer: %s", rel)
			}
		}
		ast.Inspect(file, func(node ast.Node) bool {
			if strings.HasPrefix(rel, "biz/application/dto/") {
				if spec, ok := node.(*ast.TypeSpec); ok && spec.Assign.IsValid() {
					t.Errorf("DTO type alias: %s in %s", spec.Name, rel)
				}
			}
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			dep := imports[id.Name]
			if dep == module+"provider" && sel.Sel.Name == "Get" && len(call.Args) != 0 {
				t.Errorf("Provider lookup must use Get(): %s", rel)
			}
			if dep == module+"provider" && sel.Sel.Name == "Init" && !strings.HasPrefix(rel, "cmd/") && !strings.HasPrefix(rel, "tests/") {
				t.Errorf("Provider reinitialized outside startup: %s", rel)
			}
			if dep == module+"provider" && (strings.HasPrefix(rel, "biz/application/") || strings.HasPrefix(rel, "biz/domain/")) {
				t.Errorf("Provider lookup in business layer: %s", rel)
			}
			if strings.HasPrefix(rel, "cmd/") && dep == module+"biz/application/service" && strings.HasPrefix(sel.Sel.Name, "New") {
				t.Errorf("application service constructed outside Provider: %s", rel)
			}
			if dep == module+"biz/infra/mapper/mysql" && sel.Sel.Name == "Open" && !strings.HasPrefix(rel, "provider/") {
				t.Errorf("database constructed outside Provider: %s", rel)
			}
			if strings.HasPrefix(rel, "biz/infra/mapper/mysql/") && dep == module+"biz/domain/pnl" && sel.Sel.Name != "ParseDecimal" && sel.Sel.Name != "CheckpointDigest" {
				t.Errorf("financial call in mapper: %s %s", rel, sel.Sel.Name)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

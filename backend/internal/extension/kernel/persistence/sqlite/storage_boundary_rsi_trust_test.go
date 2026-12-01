//go:build rsi_trust

package sqlite

import (
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/migration"
)

func rsiStorage(t *testing.T) (*Store, *ExtensionStateStoreRepository) {
	t.Helper()
	store, err := NewStore(filepath.Join(t.TempDir(), "rsi-storage.db"))
	if err != nil {
		t.Fatalf("打开临时库失败: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := Migrate(t.Context(), store.DB()); err != nil {
		t.Fatalf("迁移临时库失败: %v", err)
	}
	return store, NewExtensionStateStore(store.DB())
}

func rsiDDL(t *testing.T, store *Store, table string) string {
	t.Helper()
	var ddl string
	if err := store.DB().QueryRowContext(t.Context(), `SELECT sql FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&ddl); err != nil {
		t.Fatalf("读取 %s 建表语句失败: %v", table, err)
	}
	return ddl
}

func TestRSITrustStorageNamespaceIsolation(t *testing.T) {
	store, repo := rsiStorage(t)
	ddl := rsiDDL(t, store, "extension_kv_state")
	if !strings.Contains(ddl, "PRIMARY KEY (extension_id, module_id, key)") {
		t.Fatalf("extension_kv_state 主键不是扩展命名空间复合键: %s", ddl)
	}
	if _, err := repo.Set(t.Context(), "alpha", "mod", "k", json.RawMessage(`{"v":1}`)); err != nil {
		t.Fatalf("写入 alpha 失败: %v", err)
	}
	if _, err := repo.Set(t.Context(), "beta", "mod", "k", json.RawMessage(`{"v":2}`)); err != nil {
		t.Fatalf("写入 beta 失败: %v", err)
	}
	alphaValue, alphaVersion, alphaFound, err := repo.Get(t.Context(), "alpha", "mod", "k")
	if err != nil || !alphaFound {
		t.Fatalf("读取 alpha 失败: found=%t err=%v", alphaFound, err)
	}
	betaValue, _, betaFound, err := repo.Get(t.Context(), "beta", "mod", "k")
	if err != nil || !betaFound {
		t.Fatalf("读取 beta 失败: found=%t err=%v", betaFound, err)
	}
	if string(alphaValue) != `{"v":1}` || string(betaValue) != `{"v":2}` {
		t.Fatalf("跨扩展命名空间串写: alpha=%s beta=%s", alphaValue, betaValue)
	}
	if alphaVersion != 0 {
		t.Fatalf("首个版本号应为 0，实际 %d", alphaVersion)
	}
	if err := repo.Delete(t.Context(), "beta", "mod", "k"); err != nil {
		t.Fatalf("删除 beta 失败: %v", err)
	}
	if _, _, stillFound, err := repo.Get(t.Context(), "alpha", "mod", "k"); err != nil || !stillFound {
		t.Fatalf("删除 beta 波及 alpha: found=%t err=%v", stillFound, err)
	}
}

func TestRSITrustStorageCASRejectsStaleVersion(t *testing.T) {
	_, repo := rsiStorage(t)
	if _, err := repo.Set(t.Context(), "alpha", "mod", "cas", json.RawMessage(`{"v":1}`)); err != nil {
		t.Fatalf("写入基线失败: %v", err)
	}
	ok, next, err := repo.CAS(t.Context(), "alpha", "mod", "cas", 0, json.RawMessage(`{"v":2}`))
	if err != nil || !ok || next != 1 {
		t.Fatalf("正确版本 CAS 失败: ok=%t version=%d err=%v", ok, next, err)
	}
	ok, stale, err := repo.CAS(t.Context(), "alpha", "mod", "cas", 0, json.RawMessage(`{"v":3}`))
	if err != nil || ok || stale != 1 {
		t.Fatalf("陈旧版本 CAS 未被拒绝: ok=%t version=%d err=%v", ok, stale, err)
	}
	value, version, found, err := repo.Get(t.Context(), "alpha", "mod", "cas")
	if err != nil || !found || version != 1 || string(value) != `{"v":2}` {
		t.Fatalf("陈旧 CAS 改写了数据: value=%s version=%d found=%t err=%v", value, version, found, err)
	}
	ok, missing, err := repo.CAS(t.Context(), "alpha", "mod", "absent", 5, json.RawMessage(`{"v":9}`))
	if err != nil || ok || missing != 0 {
		t.Fatalf("缺失键的非零版本 CAS 未被拒绝: ok=%t version=%d err=%v", ok, missing, err)
	}
}

func TestRSITrustStorageRejectsForeignNamespaceMigration(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    string
	}{
		{"own-namespace", "CREATE TABLE ext_alpha_notes(id TEXT)", ""},
		{"foreign-namespace", "CREATE TABLE ext_beta_notes(id TEXT)", "does not belong to namespace"},
		{"no-prefix", "CREATE TABLE notes(id TEXT)", "must use ext_ prefix"},
		{"host-table", "DROP TABLE extension_kv_state", "references host table"},
		{"system-table", "DROP TABLE sqlite_master", "references system table"},
		{"attach", "ATTACH DATABASE '/tmp/rsi.db' AS rsi", "forbidden command"},
		{"trigger", "CREATE TRIGGER ext_alpha_trig AFTER INSERT ON ext_alpha_notes BEGIN SELECT 1; END", "forbidden command"},
	}
	for _, testCase := range cases {
		_, err := migration.ValidateRawStatements(testCase.content, "alpha")
		if testCase.want == "" {
			if err != nil {
				t.Fatalf("%s 本应放行: %v", testCase.name, err)
			}
			continue
		}
		if err == nil {
			t.Fatalf("%s 未被拒绝: %s", testCase.name, testCase.content)
		}
		if !errors.Is(err, migration.ErrNamespaceViolation) {
			t.Fatalf("%s 未归类为命名空间违规: %v", testCase.name, err)
		}
		if !strings.Contains(err.Error(), testCase.want) {
			t.Fatalf("%s 拒绝原文丢失: %v", testCase.name, err)
		}
	}
}

func rsiReceiverName(expr ast.Expr) string {
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	if ident, ok := expr.(*ast.Ident); ok {
		return ident.Name
	}
	return "?"
}

func rsiReturnsSQLDB(results *ast.FieldList) bool {
	if results == nil {
		return false
	}
	for _, field := range results.List {
		star, ok := field.Type.(*ast.StarExpr)
		if !ok {
			continue
		}
		selector, ok := star.X.(*ast.SelectorExpr)
		if !ok || selector.Sel.Name != "DB" {
			continue
		}
		if ident, ok := selector.X.(*ast.Ident); ok && ident.Name == "sql" {
			return true
		}
	}
	return false
}

func TestRSITrustStorageNoRawSQLSurface(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("读取包目录失败: %v", err)
	}
	fset := token.NewFileSet()
	rawSQL := []string{}
	dbAccessors := []string{}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, parseErr := parser.ParseFile(fset, name, nil, 0)
		if parseErr != nil {
			t.Fatalf("解析 %s 失败: %v", name, parseErr)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || !ast.IsExported(fn.Name.Name) {
				continue
			}
			label := fn.Name.Name
			if fn.Recv != nil && len(fn.Recv.List) > 0 {
				label = rsiReceiverName(fn.Recv.List[0].Type) + "." + fn.Name.Name
			}
			if rsiReturnsSQLDB(fn.Type.Results) {
				dbAccessors = append(dbAccessors, label)
			}
			params := map[string]bool{}
			for _, field := range fn.Type.Params.List {
				for _, ident := range field.Names {
					params[ident.Name] = true
				}
			}
			ast.Inspect(fn, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				selector, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				sqlIndex := -1
				switch selector.Sel.Name {
				case "Exec", "Query", "QueryRow":
					sqlIndex = 0
				case "ExecContext", "QueryContext", "QueryRowContext":
					sqlIndex = 1
				default:
					return true
				}
				if len(call.Args) <= sqlIndex {
					return true
				}
				ident, ok := call.Args[sqlIndex].(*ast.Ident)
				if ok && params[ident.Name] {
					rawSQL = append(rawSQL, label+"→"+selector.Sel.Name)
				}
				return true
			})
		}
	}
	if len(rawSQL) > 0 {
		t.Fatalf("包内出现以入参作为 SQL 文本的导出函数: %v", rawSQL)
	}
	if len(dbAccessors) != 1 || dbAccessors[0] != "Store.DB" {
		t.Fatalf("返回 *sql.DB 的导出方法必须只有内核装配用 Store.DB，实际 %v", dbAccessors)
	}
}

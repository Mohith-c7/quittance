// Package internal_test enforces the module boundaries of ARCHITECTURE.md, sections 3 and 4, by reading
// the source. Parsing covers files behind every build tag, which compiling would not.
package internal_test

import (
	"errors"
	"fmt"
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const module = "github.com/Mohith-c7/quittance/"

// layers lists the packages in import order: a package may import only its own layer and those before it.
// Go itself rejects cycles within a layer. A new package must be added here on purpose.
var layers = [][]string{
	{"internal/config", "internal/clock", "internal/httpx", "internal/evidence", "internal/evidence/rules", "internal/secrets"},
	{"internal/store"},
	{"internal/ledger", "internal/audit", "internal/policy"},
	{"internal/auth", "internal/tenancy"},
	{"internal/recipes", "internal/recipes/netguard"},
	{"internal/checks", "internal/vantage"},
	{"internal/assets"},
	{"internal/cases"},
	{"internal/actions"},
	{"internal/packs"},
	{"internal/scheduler"},
	{"cmd/quittance"},
}

// Packages outside the order: the embedded web files, the offline verifier, the evidence builder for tests and the
// test of the API documents.
var allowedImports = map[string][]string{
	"web":          {},
	"pkg/verifier": {"internal/evidence", "internal/evidence/rules"},
	evidencetest:   {"internal/evidence", "internal/evidence/rules"},
	// Only a test, which checks the contract and its examples.
	"docs/api": {"internal/evidence", "internal/evidence/rules"},
}

// evidencetest is outside internal/testutil because the tests of the verifier use it, and the verifier must
// stay independent of everything else. Only tests may import it.
const evidencetest = "internal/evidence/evidencetest"

// devOnly lists the packages for tests that `quittance dev` uses too.
var devOnly = []string{"internal/testutil/localpg", "internal/testutil/devlab"}

// systemTxUsers may reach the global tables.
var systemTxUsers = []string{
	"internal/store", "internal/auth", "internal/tenancy", "internal/vantage", "internal/checks", "internal/scheduler",
}

// pureFiles lists the files of internal/cases that read, map and judge findings, and those that decide what happens to a
// case. The first work on what strangers upload, so they get no way to store, send or log any of it; the second must
// depend on nothing but their arguments. They may import only pureImports. The SQL and the handlers of the package are in
// other files.
var pureFiles = map[string][]string{
	"internal/cases": {"finding.go", "target.go", "nuclei.go", "mapping.go", "fingerprint.go", "effect.go",
		"facts.go", "schedule.go", "conclude.go", "act.go", "view.go"},
}

var pureImports = []string{
	"bufio", "bytes", "cmp", "context", "crypto/sha256", "encoding/binary", "encoding/json", "encoding/json/jsontext", "encoding/json/v2",
	"errors", "fmt", "io", "net", "net/netip", "slices", "strconv", "strings", "time", "unicode", "unicode/utf8",
	module + "internal/evidence", module + "internal/evidence/rules", module + "internal/recipes", module + "internal/recipes/netguard",
}

const (
	pgxPath      = "github.com/jackc/pgx/v5"
	pgconnPath   = pgxPath + "/pgconn"
	embeddedPath = "github.com/fergusstrange/embedded-postgres"
)

func layerOf(pkg string) int {
	return slices.IndexFunc(layers, func(l []string) bool { return slices.Contains(l, pkg) })
}

func isTestutil(pkg string) bool {
	return pkg == "internal/testutil" || strings.HasPrefix(pkg, "internal/testutil/")
}

// violations returns the rules that one file breaks. pkg is its directory relative to the repository.
func violations(pkg, filename string, file *ast.File) []string {
	var out []string
	report := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }

	isTest, isDev := strings.HasSuffix(filename, "_test.go"), requiresDevTag(file)
	mayUsePool := pkg == "internal/store" || isTestutil(pkg)
	layer, known := layerOf(pkg), true
	exceptions, isException := allowedImports[pkg]
	if layer < 0 && !isException && !isTestutil(pkg) && pkg != "internal" {
		known = false
		report("package %s is not in the import order", pkg)
	}

	// Names under which the packages with Connect functions are imported. The packages themselves stay
	// importable: everyone needs pgx.ErrNoRows and pgconn.PgError.
	connectors := map[string]string{}
	for _, spec := range file.Imports {
		imported, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			report("import %s: %v", spec.Path.Value, err)
			continue
		}
		if slices.Contains(pureFiles[pkg], path.Base(filename)) && !slices.Contains(pureImports, imported) {
			report("import of %s: this file must stay free of storage, network and logging", imported)
		}
		switch {
		case imported == pgxPath, imported == pgconnPath:
			base := "pgx"
			if imported == pgconnPath {
				base = "pgconn"
			}
			name := base
			if spec.Name != nil {
				name = spec.Name.Name
			}
			if name == "." && !mayUsePool {
				report("dot import of %s", base)
			}
			connectors[name] = base
		case imported == "database/sql", imported == pgxPath+"/pgxpool", imported == pgxPath+"/stdlib":
			if !mayUsePool {
				report("import of %s: only internal/store may open database connections", imported)
			}
		case strings.HasPrefix(imported, embeddedPath):
			if pkg != "internal/testutil/localpg" {
				report("import of embedded PostgreSQL outside internal/testutil/localpg")
			}
		}

		target, inModule := strings.CutPrefix(imported, module)
		switch {
		case !inModule || isTestutil(pkg):
		case target == evidencetest:
			if !isTest {
				report("import of %s from code that is not a test", target)
			}
		case isTestutil(target):
			// Only the development server and tests may contain the embedded database and the lab.
			if !isTest && !(isDev && slices.Contains(devOnly, target) && pkg == "cmd/quittance") {
				report("import of %s from code that is neither a test nor behind the dev build tag", target)
			}
		case isException:
			// An external test package imports the package it tests.
			if !slices.Contains(exceptions, target) && !(isTest && target == pkg) {
				report("%s must not import %s", pkg, target)
			}
		case known && target == "web":
			if pkg != "cmd/quittance" {
				report("%s must not import web", pkg)
			}
		case target == "internal/store" && isRecipes(pkg) && !isTest:
			report("%s must not use the database", pkg)
		case known && target != "pkg/verifier" && layerOf(target) > layer:
			report("%s must not import %s, which is above it", pkg, target)
		case known && target == "pkg/verifier" && pkg != "cmd/quittance" && !isTest:
			report("%s must not import the offline verifier", pkg)
		}
	}

	// The recipes have no access to the database, see above. Their Query asks a name server.
	mayContainSQL := mayUsePool || isTest || path.Base(filename) == "store.go" || isRecipes(pkg)
	ast.Inspect(file, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok && !mayContainSQL && runsSQL(call) {
			report("%s runs SQL, which belongs in store.go of the package", path.Base(filename))
		}
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if x, ok := sel.X.(*ast.Ident); ok && strings.HasPrefix(sel.Sel.Name, "Connect") && !mayUsePool {
			if base, ok := connectors[x.Name]; ok {
				report("use of %s.%s: only internal/store may open database connections", base, sel.Sel.Name)
			}
		}
		if sel.Sel.Name == "SystemTx" && !isTest && !slices.Contains(systemTxUsers, pkg) {
			report("%s must not use SystemTx", pkg)
		}
		return true
	})
	return out
}

// runsSQL recognises the methods of store.Tx by their name and their two or more arguments, a context and the
// statement. Query of a URL has none.
func runsSQL(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && len(call.Args) >= 2 && slices.Contains([]string{"Exec", "Query", "QueryRow"}, sel.Sel.Name)
}

// requiresDevTag reports whether the file is compiled only with the dev build tag.
func requiresDevTag(file *ast.File) bool {
	for _, group := range file.Comments {
		if group.Pos() > file.Package {
			break
		}
		for _, c := range group.List {
			if !constraint.IsGoBuild(c.Text) {
				continue
			}
			expr, err := constraint.Parse(c.Text)
			if err == nil && !expr.Eval(func(tag string) bool { return tag != "dev" }) {
				return true
			}
		}
	}
	return false
}

func TestModuleBoundaries(t *testing.T) {
	const root = ".."
	checked := map[string]int{}
	files := map[string]bool{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if p != root && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(p) != ".go" {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		file, err := parser.ParseFile(token.NewFileSet(), p, nil, parser.ParseComments)
		if err != nil {
			return err
		}
		checked[path.Dir(rel)]++
		files[rel] = true
		for _, v := range violations(path.Dir(rel), rel, file) {
			t.Errorf("%s: %s", rel, v)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, pkg := range []string{"cmd/quittance", "internal/store", "internal/testutil/localpg", "internal/testutil/devlab"} {
		if checked[pkg] == 0 {
			t.Errorf("no file of %s was checked", pkg)
		}
	}
	// A renamed file must not escape its rule.
	for pkg, names := range pureFiles {
		for _, name := range names {
			if !files[pkg+"/"+name] {
				t.Errorf("%s/%s is in pureFiles but does not exist", pkg, name)
			}
		}
	}
}

func isRecipes(pkg string) bool {
	return pkg == "internal/recipes" || strings.HasPrefix(pkg, "internal/recipes/")
}

func TestBoundaryRulesDetectViolations(t *testing.T) {
	const m = `"` + module
	tests := []struct {
		name, pkg, filename, src string
		want                     bool
	}{
		{"lower layer", "internal/cases", "a.go", `import ` + m + `internal/store"`, false},
		{"same layer", "internal/recipes", "a.go", `import ` + m + `internal/recipes/netguard"`, false},
		{"higher layer", "internal/store", "a.go", `import ` + m + `internal/ledger"`, true},
		{"higher layer in a test", "internal/store", "a_test.go", `import ` + m + `internal/ledger"`, true},
		{"higher layer behind a tag", "internal/store", "a.go", "//go:build windows\n\npackage p\n" + `import ` + m + `internal/ledger"`, true},
		{"unknown package", "internal/misc", "a.go", ``, true},
		{"verifier imports evidence", "pkg/verifier", "a.go", `import ` + m + `internal/evidence"`, false},
		{"verifier imports store", "pkg/verifier", "a.go", `import ` + m + `internal/store"`, true},
		{"verifier test imports the verifier", "pkg/verifier", "a_test.go", `import ` + m + `pkg/verifier"`, false},
		{"verifier test imports store", "pkg/verifier", "a_test.go", `import ` + m + `internal/store"`, true},
		{"verifier test imports evidencetest", "pkg/verifier", "a_test.go", `import ` + m + `internal/evidence/evidencetest"`, false},
		{"verifier imports evidencetest", "pkg/verifier", "a.go", `import ` + m + `internal/evidence/evidencetest"`, true},
		{"package imports evidencetest", "internal/ledger", "a.go", `import ` + m + `internal/evidence/evidencetest"`, true},
		{"evidencetest imports store", evidencetest, "a.go", `import ` + m + `internal/store"`, true},
		{"command imports verifier", "cmd/quittance", "a.go", `import ` + m + `pkg/verifier"`, false},
		{"package imports web", "internal/auth", "a.go", `import ` + m + `web"`, true},

		{"pool in store", "internal/store", "a.go", `import "github.com/jackc/pgx/v5/pgxpool"`, false},
		{"pool elsewhere", "internal/cases", "a.go", `import "github.com/jackc/pgx/v5/pgxpool"`, true},
		{"pool in a test elsewhere", "internal/cases", "a_test.go", `import "github.com/jackc/pgx/v5/pgxpool"`, true},
		{"database/sql", "internal/cases", "a.go", `import "database/sql"`, true},
		{"pgx.Connect", "internal/cases", "a.go", `import "github.com/jackc/pgx/v5"; var _ = pgx.Connect`, true},
		{"renamed pgx.ConnectConfig", "internal/cases", "a.go", `import x "github.com/jackc/pgx/v5"; var _ = x.ConnectConfig`, true},
		{"dot import of pgx", "internal/cases", "a.go", `import . "github.com/jackc/pgx/v5"`, true},
		{"pgconn.Connect", "internal/cases", "a.go", `import "github.com/jackc/pgx/v5/pgconn"; var _ = pgconn.Connect`, true},
		{"pgconn.ConnectConfig", "internal/cases", "a.go", `import "github.com/jackc/pgx/v5/pgconn"; var _ = pgconn.ConnectConfig`, true},
		{"renamed pgconn.Connect next to pgx", "internal/cases", "a.go", `import ("github.com/jackc/pgx/v5"; x "github.com/jackc/pgx/v5/pgconn"); var _, _ = pgx.ErrNoRows, x.Connect`, true},
		{"dot import of pgconn", "internal/cases", "a.go", `import . "github.com/jackc/pgx/v5/pgconn"`, true},
		{"pgconn.Connect in store", "internal/store", "a.go", `import "github.com/jackc/pgx/v5/pgconn"; var _ = pgconn.Connect`, false},
		{"pgconn.PgError", "internal/cases", "a.go", `import "github.com/jackc/pgx/v5/pgconn"; var _ pgconn.PgError`, false},
		{"pgx.ErrNoRows", "internal/cases", "a.go", `import "github.com/jackc/pgx/v5"; var _ = pgx.ErrNoRows`, false},

		{"SystemTx allowed", "internal/auth", "a.go", `var _ = s.SystemTx`, false},
		{"SystemTx denied", "internal/cases", "a.go", `var _ = s.SystemTx`, true},

		{"DNS query of a recipe", "internal/recipes", "internal/recipes/a.go", `var _, _ = guard.Query(ctx, "example.com")`, false},
		{"recipe with a database", "internal/recipes", "internal/recipes/a.go", `import _ "github.com/Mohith-c7/quittance/internal/store"`, true},
		{"netguard with a database", "internal/recipes/netguard", "internal/recipes/netguard/a.go", `import _ "github.com/Mohith-c7/quittance/internal/store"`, true},
		{"SQL in store.go", "internal/audit", "internal/audit/store.go", `var _, _ = tx.Exec(ctx, "insert")`, false},
		{"SQL in another file", "internal/audit", "internal/audit/audit.go", `var _, _ = tx.Exec(ctx, "insert")`, true},
		{"SQL query in another file", "internal/audit", "internal/audit/audit.go", `var _, _ = tx.Query(ctx, "select", 1)`, true},
		{"SQL row in another file", "internal/audit", "internal/audit/audit.go", `var _ = tx.QueryRow(ctx, "select")`, true},
		{"SQL in a test", "internal/audit", "internal/audit/audit_test.go", `var _, _ = tx.Exec(ctx, "insert")`, false},
		{"query of a URL", "internal/audit", "internal/audit/http.go", `var _ = r.URL.Query()`, false},

		{"pure file imports a recipe", "internal/cases", "internal/cases/mapping.go", `import ` + m + `internal/recipes"`, false},
		{"pure file imports store", "internal/cases", "internal/cases/mapping.go", `import ` + m + `internal/store"`, true},
		{"pure file imports pgx", "internal/cases", "internal/cases/nuclei.go", `import "github.com/jackc/pgx/v5"`, true},
		{"pure file logs", "internal/cases", "internal/cases/nuclei.go", `import "log/slog"`, true},
		{"pure file uses the file system", "internal/cases", "internal/cases/nuclei.go", `import "os"`, true},
		{"pure file speaks HTTP", "internal/cases", "internal/cases/target.go", `import "net/http"`, true},
		{"other file of the package imports store", "internal/cases", "internal/cases/store.go", `import ` + m + `internal/store"`, false},
		{"file of the same name in another package", "internal/actions", "internal/actions/target.go", `import "log/slog"`, false},
		{"decision imports the clock", "internal/cases", "internal/cases/schedule.go", `import ` + m + `internal/clock"`, true},
		{"cases imports actions", "internal/cases", "a.go", `import ` + m + `internal/actions"`, true},

		{"testutil in a test", "internal/cases", "a_test.go", `import ` + m + `internal/testutil"`, false},
		{"testutil in shipped code", "internal/cases", "a.go", `import ` + m + `internal/testutil"`, true},
		{"localpg behind dev", "cmd/quittance", "a.go", "//go:build dev\n\npackage p\n" + `import ` + m + `internal/testutil/localpg"`, false},
		{"devlab behind dev", "cmd/quittance", "a.go", "//go:build dev\n\npackage p\n" + `import ` + m + `internal/testutil/devlab"`, false},
		{"devlab without a tag", "cmd/quittance", "a.go", `import ` + m + `internal/testutil/devlab"`, true},
		{"localpg behind !dev", "cmd/quittance", "a.go", "//go:build !dev\n\npackage p\n" + `import ` + m + `internal/testutil/localpg"`, true},
		{"localpg behind dev or linux", "cmd/quittance", "a.go", "//go:build dev || linux\n\npackage p\n" + `import ` + m + `internal/testutil/localpg"`, true},
		{"embedded PostgreSQL directly", "cmd/quittance", "a_test.go", `import "github.com/fergusstrange/embedded-postgres/v2"`, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := tt.src
			if !strings.Contains(src, "package p") {
				src = "package p\n" + src
			}
			file, err := parser.ParseFile(token.NewFileSet(), tt.filename, src, parser.ParseComments)
			if err != nil {
				t.Fatal(err)
			}
			if got := violations(tt.pkg, tt.filename, file); (len(got) > 0) != tt.want {
				t.Errorf("violations = %q, want any = %v", got, tt.want)
			}
		})
	}
}

// An ignored package would be missing from every commit while the build on this machine stays green.
func TestGitIgnoresNoPackage(t *testing.T) {
	if _, err := os.Stat("../.git"); err != nil {
		t.Skip("not a Git working tree")
	}
	pkgs := append([]string{"internal/store/migrations"}, devOnly...)
	for _, layer := range layers {
		pkgs = append(pkgs, layer...)
	}
	for pkg := range allowedImports {
		pkgs = append(pkgs, pkg)
	}
	for _, pkg := range pkgs {
		cmd := exec.Command("git", "check-ignore", "--no-index", "--quiet", pkg+"/a.go")
		cmd.Dir = ".."
		// Exit code 1 means "not ignored", 0 "ignored", and anything else a failure.
		var exit *exec.ExitError
		if err := cmd.Run(); !errors.As(err, &exit) || exit.ExitCode() != 1 {
			t.Errorf("%s: git check-ignore: %v, want exit status 1 (not ignored)", pkg, err)
		}
	}
	// The exception for internal/secrets must not let real secrets in.
	for _, file := range []string{"secrets/master.txt", "deploy/secrets/master.txt", "internal/secrets/master.key", ".env"} {
		cmd := exec.Command("git", "check-ignore", "--no-index", "--quiet", file)
		cmd.Dir = ".."
		if err := cmd.Run(); err != nil {
			t.Errorf("%s is not ignored: %v", file, err)
		}
	}
}

// Four documents state the licence rule. One that lags behind makes a dependency look forbidden or allowed.
func TestLicenceRuleIsTheSameEverywhere(t *testing.T) {
	rule := regexp.MustCompile(`MIT,\s+BSD,\s+Apache-2\.0,\s+ISC,\s+0BSD(?:\s+\([^)]*\))?\s+or\s+MPL-2\.0`)
	for _, name := range []string{
		"AGENTS.md", "ARCHITECTURE.md", "docs/requirements/PRODUCT_REQUIREMENTS.md", "docs/architecture/dependencies.md",
	} {
		doc, err := os.ReadFile("../" + name)
		if err != nil {
			t.Fatal(err)
		}
		if n := len(rule.FindAll(doc, -1)); n != 1 {
			t.Errorf("%s states the licence rule %d times, want once", name, n)
		}
	}
}

// scripts/check.sh runs with the dev tag only the tests that the tag adds and those that can fail because of the code
// behind it. Which these are was found by breaking that code and running every test with the tag. Whoever changes a
// function that has two versions, or adds one, must do that again.
func TestDevTagChangesOnlyWhatTheGateTests(t *testing.T) {
	dev, production := map[string]bool{}, map[string]bool{} // Functions, with their package.
	var files []string
	err := filepath.WalkDir("..", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && p != ".." && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
			return filepath.SkipDir
		}
		if filepath.Ext(p) != ".go" {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), p, nil, parser.ParseComments)
		if err != nil {
			return err
		}
		withTag, without := compiles(file, true), compiles(file, false)
		if withTag == without {
			return nil
		}
		files = append(files, filepath.ToSlash(p))
		functions := production
		if withTag {
			functions = dev
		}
		for _, decl := range file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok {
				functions[filepath.ToSlash(filepath.Dir(p))+"."+fn.Name.Name] = true
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{
		"../cmd/quittance/dev.go", "../cmd/quittance/dev_absent.go", "../cmd/quittance/dev_lab_test.go", "../cmd/quittance/dev_test.go", "../cmd/quittance/privileged_test.go",
	}; !slices.Equal(files, want) {
		t.Errorf("files that depend on the dev tag = %q, want %q", files, want)
	}
	var both []string
	for name := range production {
		if dev[name] {
			both = append(both, name)
		}
	}
	slices.Sort(both)
	if want := []string{"../cmd/quittance.allowPrivilegedRole", "../cmd/quittance.devCommands"}; !slices.Equal(both, want) {
		t.Errorf("functions with a version for each tag = %q, want %q", both, want)
	}
	script, err := os.ReadFile("../scripts/check.sh")
	if err != nil {
		t.Fatal(err)
	}
	const list = `tests_changed_by_dev_tag="TestReadinessFollowsTheDatabase TestRunCommandLine TestServerStartFailures"`
	if !strings.Contains(string(script), "\n"+list+"\n") {
		t.Errorf("scripts/check.sh does not contain %s", list)
	}
}

// compiles reports whether the build constraint of the file is met with or without the dev tag, on this system.
func compiles(file *ast.File, dev bool) bool {
	for _, group := range file.Comments {
		if group.Pos() > file.Package {
			break
		}
		for _, c := range group.List {
			if !constraint.IsGoBuild(c.Text) {
				continue
			}
			if expr, err := constraint.Parse(c.Text); err == nil {
				return expr.Eval(func(tag string) bool { return tag == runtime.GOOS || tag == "dev" && dev })
			}
		}
	}
	return true
}

// The threat model promises a named test for every delivered control. Renaming a test must not leave the
// document pointing at nothing.
func TestThreatModelNamesExistingTests(t *testing.T) {
	doc, err := os.ReadFile("../docs/security/threat-model.md")
	if err != nil {
		t.Fatal(err)
	}
	named := regexp.MustCompile("`(Test[A-Za-z0-9_]+)`").FindAllStringSubmatch(string(doc), -1)
	if len(named) == 0 {
		t.Fatal("the threat model names no test")
	}
	defined := map[string]bool{}
	for _, root := range []string{"../cmd", "../internal", "../pkg"} {
		if _, err := os.Stat(root); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		err := filepath.WalkDir(root, func(p string, _ fs.DirEntry, err error) error {
			if err != nil || !strings.HasSuffix(p, "_test.go") {
				return err
			}
			file, err := parser.ParseFile(token.NewFileSet(), p, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			for _, decl := range file.Decls {
				if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil {
					defined[fn.Name.Name] = true
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, m := range named {
		if !defined[m[1]] {
			t.Errorf("docs/security/threat-model.md names %s, which does not exist", m[1])
		}
	}
}

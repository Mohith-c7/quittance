package netguard

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// forbidden lists, by import path, the names that reach the network past netguard. "*" is every name.
var forbidden = map[string][]string{
	"net": {
		"Dial", "DialTimeout", "DialTCP", "DialUDP", "DialIP", "DialUnix", "Dialer", "Resolver", "DefaultResolver",
		"LookupAddr", "LookupCNAME", "LookupHost", "LookupIP", "LookupMX", "LookupNS", "LookupPort", "LookupSRV", "LookupTXT",
		"ResolveIPAddr", "ResolveTCPAddr", "ResolveUDPAddr",
		// An unconnected socket can send to any address. The server's own listener needs only net.Listen.
		"ListenPacket", "ListenUDP", "ListenMulticastUDP", "ListenIP", "ListenUnixgram", "ListenConfig",
	},
	"net/http":                 {"Client", "Transport", "Get", "Head", "Post", "PostForm", "DefaultClient", "DefaultTransport"},
	"net/http/httputil":        {"ReverseProxy", "NewSingleHostReverseProxy", "NewClientConn", "NewProxyClientConn"},
	"crypto/tls":               {"Dial", "DialWithDialer", "Dialer"},
	"net/smtp":                 {"*"},
	"net/rpc":                  {"*"},
	"net/rpc/jsonrpc":          {"*"},
	"syscall":                  socketCalls,
	"golang.org/x/sys/unix":    socketCalls,
	"golang.org/x/sys/windows": socketCalls,
	"github.com/miekg/dns":     {"*"},
}

var socketCalls = []string{
	"Connect", "ConnectEx", "Socket", "WSASocket", "Sendto", "SendtoInet4", "SendtoInet6",
	"Sendmsg", "SendmsgN", "SendmsgNInet4", "SendmsgNInet6", "SendmsgBuffers", "WSASendto", "WSASendtoInet4", "WSASendtoInet6", "WSASendMsg",
}

// allowedXNet lists the packages of golang.org/x/net that open no connection. The others include HTTP/2,
// WebSocket, SOCKS and ICMP clients, and new ones may come.
var allowedXNet = []string{"golang.org/x/net/publicsuffix", "golang.org/x/net/idna"}

// pointerTypes may appear as *T: that names a client which netguard has made.
var pointerTypes = []string{"Client", "Transport"}

// testHooksFile defines the hooks for tests, which refer to each other.
const testHooksFile = "internal/recipes/netguard/testhooks.go"

// networkViolations returns the uses in one file that rule 1 of netguard.md forbids. rel is its path from
// the root of the repository.
func networkViolations(rel string, file *ast.File) []string {
	pkg := path.Dir(rel)
	if strings.HasSuffix(rel, "_test.go") || pkg == "internal/testutil" || strings.HasPrefix(pkg, "internal/testutil/") {
		return nil
	}
	var out []string
	report := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }

	mayDial := pkg == "internal/recipes/netguard" || pkg == "internal/store"
	names := map[string]string{} // local name -> import path
	for _, spec := range file.Imports {
		imported, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			report("import %s: %v", spec.Path.Value, err)
			continue
		}
		if spec.Name != nil && spec.Name.Name == "." {
			// Names from it could not be told from those of the package itself.
			report("dot import of %s", imported)
			continue
		}
		if strings.HasPrefix(imported, "golang.org/x/net/") && !slices.Contains(allowedXNet, imported) && !mayDial {
			report("import of %s", imported)
			continue
		}
		list, listed := forbidden[imported]
		if !listed || mayDial {
			continue
		}
		name := path.Base(imported)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		if slices.Contains(list, "*") {
			report("import of %s", imported)
			continue
		}
		names[name] = imported
	}

	allowed := map[*ast.SelectorExpr]bool{}
	constructible, declared := map[ast.Expr]bool{}, map[*ast.Ident]bool{}
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		// The element type of an array, slice or map is no mere mention: []*http.Client{{}} makes a client. Nor
		// is a type declaration: after type c = *http.Client, []c{{}} does.
		case *ast.TypeSpec:
			constructible[ast.Unparen(n.Type)] = true
		case *ast.ArrayType:
			constructible[ast.Unparen(n.Elt)] = true
		case *ast.MapType:
			constructible[ast.Unparen(n.Key)], constructible[ast.Unparen(n.Value)] = true, true
		case *ast.StarExpr:
			if sel, ok := n.X.(*ast.SelectorExpr); ok && !constructible[n] && slices.Contains(pointerTypes, sel.Sel.Name) {
				allowed[sel] = true
			}
		case *ast.FuncDecl:
			declared[n.Name] = true
		case *ast.Ident:
			if strings.HasSuffix(n.Name, "ForTest") && !declared[n] && rel != testHooksFile {
				report("use of %s, which is for tests", n.Name)
			}
		case *ast.SelectorExpr:
			x, ok := n.X.(*ast.Ident)
			if !ok || allowed[n] {
				break
			}
			if imported, ok := names[x.Name]; ok && slices.Contains(forbidden[imported], n.Sel.Name) {
				report("use of %s.%s", imported, n.Sel.Name)
			}
		}
		return true
	})
	return out
}

// walkSource applies networkViolations to every Go file below root.
func walkSource(root string) (violations []string, files int, err error) {
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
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
		// Parsing sees files behind every build tag, which compiling would not.
		file, err := parser.ParseFile(token.NewFileSet(), p, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		files++
		for _, v := range networkViolations(filepath.ToSlash(rel), file) {
			violations = append(violations, filepath.ToSlash(rel)+": "+v)
		}
		return nil
	})
	return violations, files, err
}

func TestSourceWalk(t *testing.T) {
	const root = "../../.."
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatal(err)
	}
	violations, files, err := walkSource(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range violations {
		t.Error(v)
	}
	if files < 20 {
		t.Errorf("only %d files were checked", files)
	}
}

// The fixture is a source tree with one allowed file and files that break the rule.
func TestSourceWalkFindsForbiddenCalls(t *testing.T) {
	got, files, err := walkSource("testdata/sourcewalk")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"internal/cases/dial.go: use of net.Dial",
		"internal/cases/dial.go: use of net/http.Get",
		"internal/cases/dial.go: use of net/http.Client",
		"internal/cases/hook.go: use of HooksForTest, which is for tests",
		"internal/cases/hook.go: use of WithHooksForTest, which is for tests",
	}
	slices.Sort(got)
	slices.Sort(want)
	if files != 5 || !slices.Equal(got, want) {
		t.Errorf("%d files, violations:\n%s\nwant 5 files and:\n%s", files, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestSourceWalkRules(t *testing.T) {
	for _, tt := range []struct {
		name, file, src string
		want            bool
	}{
		{"net.Dial", "internal/cases/a.go", `import "net"; var _ = net.Dial`, true},
		{"net.Dialer", "cmd/quittance/a.go", `import "net"; var _ net.Dialer`, true},
		{"pointer to a dialer", "internal/cases/a.go", `import "net"; func f(d *net.Dialer) {}`, true},
		{"renamed import", "internal/cases/a.go", `import x "net"; var _ = x.DialTimeout`, true},
		{"dot import", "internal/cases/a.go", `import . "net"`, true},
		{"system resolver", "internal/recipes/a.go", `import "net"; var _ = net.LookupHost`, true},
		{"http.DefaultClient", "internal/cases/a.go", `import "net/http"; var _ = http.DefaultClient`, true},
		{"http.DefaultTransport", "internal/cases/a.go", `import "net/http"; var _ = http.DefaultTransport`, true},
		{"http.Post", "internal/cases/a.go", `import "net/http"; var _ = http.Post`, true},
		{"http.Transport", "internal/cases/a.go", `import "net/http"; var _ = &http.Transport{}`, true},
		{"new(http.Client)", "internal/cases/a.go", `import "net/http"; var _ = new(http.Client)`, true},
		{"tls.Dialer", "internal/cases/a.go", `import "crypto/tls"; var _ tls.Dialer`, true},
		{"tls.Dial", "internal/cases/a.go", `import "crypto/tls"; var _ = tls.Dial`, true},
		{"reverse proxy", "internal/cases/a.go", `import "net/http/httputil"; var _ httputil.ReverseProxy`, true},
		{"smtp", "internal/cases/a.go", `import _ "net/smtp"`, true},
		{"DNS library", "internal/recipes/a.go", `import _ "github.com/miekg/dns"`, true},
		{"test hook", "internal/recipes/a.go", `import "x/netguard"; var _ = netguard.AllowForTest`, true},
		{"test hook in store", "internal/store/a.go", `import "x/netguard"; var _ = netguard.AllowForTest`, true},
		{"test hook by dot import", "internal/recipes/a.go", `import . "x/netguard"; var _ = AllowForTest`, true},
		{"dot import of anything", "internal/store/a.go", `import . "x/netguard"`, true},
		{"test hook in its own package", "internal/recipes/netguard/a.go", `var _ = AllowForTest`, true},
		{"HTTP/2", "internal/cases/a.go", `import "golang.org/x/net/http2"; var _ = &http2.Transport{}`, true},
		{"WebSocket", "internal/cases/a.go", `import "golang.org/x/net/websocket"; var _ = websocket.Dial`, true},
		{"SOCKS", "internal/cases/a.go", `import _ "golang.org/x/net/proxy"`, true},
		{"unix.Connect", "internal/cases/a.go", `import "golang.org/x/sys/unix"; var _ = unix.Connect`, true},
		{"windows.Connect", "internal/cases/a.go", `import "golang.org/x/sys/windows"; var _ = windows.Connect`, true},
		{"syscall.Sendto", "internal/cases/a.go", `import "syscall"; var _ = syscall.Sendto`, true},
		{"net.ListenPacket", "internal/cases/a.go", `import "net"; var _ = net.ListenPacket`, true},
		{"net.ListenUDP", "internal/cases/a.go", `import "net"; var _ = net.ListenUDP`, true},
		{"net.ListenMulticastUDP", "internal/cases/a.go", `import "net"; var _ = net.ListenMulticastUDP`, true},
		{"net.ListenConfig", "internal/cases/a.go", `import "net"; var _ net.ListenConfig`, true},
		{"elided literal in a named type", "internal/cases/a.go", `import "net/http"; type l [][]*http.Client; var _ = l{{{}}}`, true},
		{"elided literal by an alias", "internal/cases/a.go", `import "net/http"; type C = *http.Client; var _ = []C{{}}`, true},
		{"elided literal by a defined type", "internal/cases/a.go", `import "net/http"; type c *http.Transport; var _ = []c{{}}`, true},
		{"alias in parentheses", "internal/cases/a.go", `import "net/http"; type c = (*http.Client)`, true},
		{"alias in a function", "internal/cases/a.go", `import "net/http"; func f() { type c = *http.Client }`, true},
		{"name for a client", "internal/cases/a.go", `import "net/http"; type c http.Client`, true},
		{"elided literal in parentheses", "internal/cases/a.go", `import "net/http"; var _ = map[string](*http.Client){"x": {}}`, true},
		{"behind a build tag", "cmd/quittance/a.go", "//go:build dev\n\npackage p\nimport \"net\"; var _ = net.Dial", true},

		{"pointer to a client", "internal/vantage/a.go", `import "net/http"; type c struct{ http *http.Client }`, false},
		{"function type with a client", "internal/vantage/a.go", `import "net/http"; type f func() *http.Client`, false},
		{"alias in netguard", "internal/recipes/netguard/a.go", `import "net/http"; type c = *http.Client`, false},
		{"list of functions with a client", "internal/vantage/a.go", `import "net/http"; var _ []func(*http.Client)`, false},
		{"public suffix list", "internal/assets/a.go", `import _ "golang.org/x/net/publicsuffix"`, false},
		{"declaration of a test hook", "internal/recipes/a.go", `type e struct{}; func (e) WithTimeoutsForTest() {}`, false},
		{"signals", "cmd/quittance/a.go", `import "syscall"; var _ = syscall.SIGTERM`, false},
		{"handler", "internal/cases/a.go", `import "net/http"; var _ http.Handler = http.NotFoundHandler()`, false},
		{"listener", "cmd/quittance/a.go", `import "net"; var _ = net.Listen`, false},
		{"netguard", "internal/recipes/netguard/a.go", `import "net"; var _ net.Dialer`, false},
		{"store", "internal/store/a.go", `import "net"; var _ net.Dialer`, false},
		{"testutil", "internal/testutil/fakenet/a.go", `import "net"; var _ net.Dialer`, false},
		{"test file", "internal/cases/a_test.go", `import "net/http"; var _ = http.Get`, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := tt.src
			if !strings.Contains(src, "package p") {
				src = "package p\n" + src
			}
			file, err := parser.ParseFile(token.NewFileSet(), tt.file, src, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			if got := networkViolations(tt.file, file); (len(got) > 0) != tt.want {
				t.Errorf("violations = %q, want any = %v", got, tt.want)
			}
		})
	}
}

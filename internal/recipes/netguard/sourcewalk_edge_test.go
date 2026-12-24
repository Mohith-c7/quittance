package netguard

import (
	"go/parser"
	"go/token"
	"testing"
)

// Rule 1 forbids constructing an http.Client or http.Transport outside netguard. A composite literal with an
// elided element type constructs one although the source mentions only a pointer type.
func TestSourceWalkFindsElidedLiterals(t *testing.T) {
	for _, src := range []string{
		`import "net/http"; var c = []*http.Client{{}}`,
		`import "net/http"; var c = map[string]*http.Transport{"x": {}}`,
	} {
		file, err := parser.ParseFile(token.NewFileSet(), "a.go", "package p\n"+src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		if got := networkViolations("internal/cases/a.go", file); len(got) == 0 {
			t.Errorf("not found: %s", src)
		}
	}
}

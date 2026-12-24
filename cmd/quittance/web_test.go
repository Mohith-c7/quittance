package main

import (
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/config"
	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/web"
)

var (
	scriptTag = regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script>`)
	localFile = regexp.MustCompile(`(?i)\b(?:src|href)="(/[^"]+)"`)
	// Only what the browser would load: a comment may contain any URL.
	foreignInCSS = regexp.MustCompile(`(?i)(?:url\(\s*["']?|@import\s+["'])\s*(?:data:|blob:|https?:|//)[^"')\s]*`)
	inlineCode   = regexp.MustCompile(`(?i)<style\b|\sstyle=|\son[a-z]+=|javascript:|data:`)
)

// Checks what this binary really embeds, which depends on whether `pnpm build` ran before compilation.
// scripts/check.sh builds the web application before it compiles anything; CI runs this after a build too.
func TestEmbeddedWebApp(t *testing.T) {
	app, err := httpx.WebApp(web.Assets())
	if err != nil {
		t.Fatal(err)
	}
	router := routesWithoutDatabase().Router()
	router.SetFallback(app)
	h := newHandler(config.Server{}, slog.New(slog.DiscardHandler), clock.Real{}, router)
	fetch := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	page := fetch("/")

	_, err = os.Stat("../../web/dist/index.html")
	if errors.Is(err, fs.ErrNotExist) {
		if page.Code != http.StatusServiceUnavailable || !strings.Contains(page.Body.String(), httpx.CodeWebAppNotBuilt) {
			t.Errorf("/ without a build = %d %s", page.Code, page.Body)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}

	html := page.Body.String()
	if page.Code != http.StatusOK || !strings.Contains(html, "<title>Quittance</title>") {
		t.Fatalf("/ = %d %s", page.Code, html)
	}
	// The Content-Security-Policy blocks inline code, so the page would not work with any.
	scripts := scriptTag.FindAllStringSubmatch(html, -1)
	if len(scripts) == 0 {
		t.Error("the page has no script")
	}
	for _, s := range scripts {
		// The build bundles every script except the small one that sets the theme before the first paint.
		own := strings.Contains(s[1], `src="/assets/`) || strings.Contains(s[1], `src="/theme.js"`)
		if !own || strings.TrimSpace(s[2]) != "" {
			t.Errorf("inline or foreign script: %s", s[0])
		}
	}
	if found := inlineCode.FindString(html); found != "" {
		t.Errorf("the page contains %q, which the Content-Security-Policy blocks", found)
	}
	styles, err := fs.Glob(web.Assets(), "assets/*.css")
	if err != nil {
		t.Fatal(err)
	}
	if len(styles) == 0 {
		t.Error("the build has no stylesheet")
	}
	for _, name := range styles {
		if found := foreignInCSS.FindString(fetch("/" + name).Body.String()); found != "" {
			t.Errorf("%s loads %q, which the Content-Security-Policy blocks", name, found)
		}
	}
	for _, m := range localFile.FindAllStringSubmatch(html, -1) {
		if w := fetch(m[1]); w.Code != http.StatusOK || strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
			t.Errorf("%s = %d %s", m[1], w.Code, w.Header().Get("Content-Type"))
		}
	}
}

func TestForeignInCSSFindsWhatThePolicyBlocks(t *testing.T) {
	for css, want := range map[string]bool{
		`body{background:url("data:image/png;base64,AAAA")}`: true,
		`body{background:url(data:image/png;base64,AAAA)}`:   true,
		`a{src:URL( 'https://cdn.example/f.woff2' )}`:        true,
		`a{src:url(//cdn.example/f.woff2)}`:                  true,
		`@import "https://cdn.example/x.css";`:               true,
		`@import url(https://cdn.example/x.css);`:            true,
		`body{background:url(/assets/a.png)}`:                false,
		`body{background:url("./a.png")}`:                    false,
		`/*! tailwindcss | MIT | https://tailwindcss.com */`: false,
	} {
		if got := foreignInCSS.MatchString(css); got != want {
			t.Errorf("%s: found = %v, want %v", css, got, want)
		}
	}
}

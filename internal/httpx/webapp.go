package httpx

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

const (
	webIndex = "index.html"
	// The build puts a hash of the content into the name of every file in this directory.
	webHashedPrefix = "assets/"

	webContentSecurityPolicy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; " +
		"connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
)

// webContentTypes is used instead of the mime package, whose answers depend on the machine: on Windows
// they come from the registry, where .js is sometimes text/plain and browsers then refuse to run it.
var webContentTypes = map[string]string{
	".css":   "text/css; charset=utf-8",
	".html":  "text/html; charset=utf-8",
	".ico":   "image/x-icon",
	".js":    "text/javascript; charset=utf-8",
	".png":   "image/png",
	".svg":   "image/svg+xml",
	".woff2": "font/woff2",
}

type webAsset struct {
	content      []byte
	contentType  string
	cacheControl string
	etag         string
}

// WebApp serves a built single-page application. Paths that are not files get index.html, because they are
// routes inside the application. If there is no index.html every request gets a 503 problem document.
func WebApp(files fs.FS) (http.Handler, error) {
	assets := map[string]webAsset{}
	err := fs.WalkDir(files, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || strings.HasPrefix(path.Base(name), ".") {
			return nil
		}
		contentType, ok := webContentTypes[path.Ext(name)]
		if !ok {
			return fmt.Errorf("%s: no content type is defined for this kind of file", name)
		}
		content, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(content)
		asset := webAsset{
			content:     content,
			contentType: contentType,
			// Stored by the browser, but used only after the server has confirmed the ETag.
			cacheControl: "no-cache",
			etag:         `"` + hex.EncodeToString(sum[:16]) + `"`,
		}
		if strings.HasPrefix(name, webHashedPrefix) {
			asset.cacheControl = "public, max-age=31536000, immutable"
		}
		assets[name] = asset
		return nil
	})
	if err != nil {
		return nil, err
	}
	index, built := assets[webIndex]
	if !built && len(assets) > 0 {
		return nil, errors.New("the build output has no " + webIndex)
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			WriteProblem(w, r, http.StatusMethodNotAllowed, CodeMethodNotAllowed, "The resource does not support this method.")
			return
		}
		if !built {
			WriteProblem(w, r, http.StatusServiceUnavailable, CodeWebAppNotBuilt,
				"This server was compiled without the web application. Run `pnpm build` in web/ and compile it again.")
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
		asset, found := assets[name]
		if !found {
			// A page from before an upgrade may ask for a file that is gone. HTML would be a confusing answer.
			if strings.HasPrefix(name, webHashedPrefix) {
				WriteProblem(w, r, http.StatusNotFound, CodeNotFound, "The resource does not exist.")
				return
			}
			asset = index
		}
		h := w.Header()
		h.Set("Content-Type", asset.contentType)
		h.Set("Cache-Control", asset.cacheControl)
		h.Set("ETag", asset.etag)
		h.Set("Content-Security-Policy", webContentSecurityPolicy)
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(asset.content))
	}), nil
}

package netguard_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/x509"
	"errors"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/recipes/netguard"
	"github.com/Mohith-c7/quittance/internal/testutil/fakenet"
)

const maxBody = 1000

var limits = netguard.Limits{
	ConnectTimeout: 3 * time.Second, TLSHandshakeTimeout: 3 * time.Second, ResponseHeaderTimeout: 3 * time.Second,
	MaxResponseBytes: maxBody, MaxDecompressedBytes: maxBody,
}

func get(t *testing.T, c *http.Client, url string, timeout time.Duration) (*http.Response, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(deadline(t, timeout), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Do(req)
	if err == nil {
		t.Cleanup(func() { _ = resp.Body.Close() })
	}
	return resp, err
}

func client(t *testing.T, g *netguard.Guard, target netip.AddrPort, mode netguard.CertificateMode) *http.Client {
	t.Helper()
	c, err := g.HTTPClient(target, "www.example.com", limits, mode)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestHTTPClientReturnsRedirects(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	other := n.HTTP(fakenet.Any(3), fakenet.HTTPReply{Body: "followed"})
	for _, location := range []string{
		"http://" + other.Addr().String() + "/", "http://169.254.169.254/latest/meta-data/", "/elsewhere", "http://[bad/%zz", "",
	} {
		srv := n.HTTP(fakenet.Any(2), fakenet.HTTPReply{Status: 302, Header: http.Header{"Location": {location}}})
		resp, err := get(t, client(t, n.Guard(), srv.Addr(), 0), "http://www.example.com/", 5*time.Second)
		if err != nil || resp.StatusCode != 302 {
			t.Errorf("%q: %v, %v", location, resp, err)
		}
		if len(srv.Requests()) != 1 {
			t.Errorf("%q: %d requests", location, len(srv.Requests()))
		}
	}
	if len(other.Requests()) != 0 {
		t.Error("the redirect was followed")
	}
}

func TestHTTPClientIsPinned(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	srv := n.HTTP(fakenet.Any(2), fakenet.HTTPReply{Body: "pinned"})
	other := n.HTTP(fakenet.Any(3), fakenet.HTTPReply{Body: "other"})
	c := client(t, n.Guard(), srv.Addr(), 0)
	for _, u := range []string{"http://" + other.Addr().String() + "/", "http://localhost:1/", "http://10.0.0.1/"} {
		resp, err := get(t, c, u, 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if body, _ := io.ReadAll(resp.Body); string(body) != "pinned" {
			t.Errorf("%s: %q", u, body)
		}
	}
	if n.Dialled(srv.Addr()) != 3 {
		t.Errorf("%d connections for 3 requests: connections are reused", n.Dialled(srv.Addr()))
	}
	if len(n.Resolver().Queries()) != 0 {
		t.Error("the client resolved a name")
	}
	if _, err := n.Guard().HTTPClient(netip.MustParseAddrPort("10.0.0.1:80"), "x", limits, 0); err == nil {
		t.Error("a client for a denied address was made")
	}
	if _, err := n.Guard().HTTPClient(srv.Addr(), "x", netguard.Limits{}, 0); err == nil {
		t.Error("a client without limits was made")
	}
	if _, err := c.Get("http://www.example.com/"); !errors.Is(err, netguard.ErrNoDeadline) {
		t.Errorf("request without a deadline: %v", err)
	}
}

func TestProxyEnvironmentIsIgnored(t *testing.T) {
	n := fakenet.New(t)
	proxy := n.HTTP(fakenet.Any(4), fakenet.HTTPReply{Body: "proxy"})
	for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"} {
		t.Setenv(name, "http://"+proxy.Addr().String())
	}
	t.Setenv("NO_PROXY", "")
	cfg, _ := n.Certificate("www.example.com")
	plain := n.HTTP(fakenet.Any(2), fakenet.HTTPReply{Body: "direct"})
	secure := n.HTTPS(fakenet.Any(2), cfg, fakenet.HTTPReply{Body: "direct"})
	g := n.Guard()

	serverURL, err := url.Parse("http://" + plain.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	vantage, err := netguard.NewVantageServerClient(serverURL, limits)
	if err != nil {
		t.Fatal(err)
	}
	for u, c := range map[string]*http.Client{
		"http://www.example.com/":  client(t, g, plain.Addr(), 0),
		"https://www.example.com/": client(t, g, secure.Addr(), 0),
		serverURL.String() + "/":   vantage,
	} {
		resp, err := get(t, c, u, 5*time.Second)
		if err != nil {
			t.Fatalf("%s: %v", u, err)
		}
		if body, _ := io.ReadAll(resp.Body); string(body) != "direct" {
			t.Errorf("%s: %q", u, body)
		}
	}
	if len(proxy.Requests()) != 0 || n.Dialled(proxy.Addr()) != 0 {
		t.Error("the proxy was used")
	}
}

func TestResponseSizeLimits(t *testing.T) {
	t.Parallel()
	const compressible = 50 * maxBody
	noise := make([]byte, 0, 2*maxBody)
	for i := uint32(1); len(noise) < cap(noise); i++ { // Does not compress below the limit.
		noise = append(noise, byte(i*2654435761>>24), byte(i*2654435761>>13))
	}
	for _, tt := range []struct {
		name     string
		reply    fakenet.HTTPReply
		wantRead int
		want     error
	}{
		{"at the limit", fakenet.HTTPReply{Body: strings.Repeat("a", maxBody)}, maxBody, nil},
		{"above the limit", fakenet.HTTPReply{Body: strings.Repeat("a", maxBody+1)}, maxBody, netguard.ErrResponseTooLarge},
		{"gzip at the limit", fakenet.HTTPReply{Body: strings.Repeat("a", maxBody), Gzip: true}, maxBody, nil},
		{"gzip that expands", fakenet.HTTPReply{Body: strings.Repeat("a", compressible), Gzip: true}, maxBody, netguard.ErrResponseTooLarge},
		{"gzip above the limit as sent", fakenet.HTTPReply{Body: string(noise), Gzip: true}, -1, netguard.ErrResponseTooLarge},
		{"empty", fakenet.HTTPReply{Status: 204}, 0, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			srv := n.HTTP(fakenet.Any(2), tt.reply)
			resp, err := get(t, client(t, n.Guard(), srv.Addr(), 0), "http://www.example.com/", 5*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(resp.Body)
			if !errors.Is(err, tt.want) || len(body) > maxBody || (tt.wantRead >= 0 && len(body) != tt.wantRead) {
				t.Errorf("read %d bytes, err = %v; want %d, %v", len(body), err, tt.wantRead, tt.want)
			}
		})
	}
	t.Run("headers", func(t *testing.T) {
		t.Parallel()
		n := fakenet.New(t)
		srv := n.HTTP(fakenet.Any(2), fakenet.HTTPReply{Header: http.Header{"X-Big": {strings.Repeat("a", 100<<10)}}})
		if _, err := get(t, client(t, n.Guard(), srv.Addr(), 0), "http://www.example.com/", 5*time.Second); err == nil {
			t.Error("100 KiB of headers were accepted")
		}
	})
}

func TestContentCodings(t *testing.T) {
	t.Parallel()
	const text = "twelve bytes"
	for _, tt := range []struct {
		name    string
		lines   []string
		decoded bool
		left    string
	}{
		{"one", []string{"gzip"}, true, ""},
		{"other name and case", []string{" X-GZIP "}, true, ""},
		{"identity on another line", []string{"identity", "", "gzip"}, true, ""},
		{"twice", []string{"gzip", "gzip"}, false, "gzip gzip"},
		{"second coding on another line", []string{"gzip", "br"}, false, "gzip br"},
		{"second coding in the list", []string{"identity, BR,gzip"}, false, "br gzip"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			var compressed bytes.Buffer
			z := gzip.NewWriter(&compressed)
			if _, err := io.WriteString(z, text); err != nil {
				t.Fatal(err)
			}
			if err := z.Close(); err != nil {
				t.Fatal(err)
			}
			srv := n.HTTP(fakenet.Any(2), fakenet.HTTPReply{Body: compressed.String(), Header: http.Header{"Content-Encoding": tt.lines}})
			resp, err := get(t, client(t, n.Guard(), srv.Addr(), 0), "http://www.example.com/", 5*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(resp.Body)
			if left := strings.Join(netguard.ContentCodings(resp.Header), " "); err != nil || (string(body) == text) != tt.decoded || left != tt.left {
				t.Errorf("body %q, %v; codings left: %q", body, err, left)
			}
		})
	}
}

func TestCertificateModes(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	good, _ := n.Certificate("www.example.com")
	wrongName, _ := n.Certificate("other.example.com")
	expired, _ := n.CertificateFor(&x509.Certificate{DNSNames: []string{"www.example.com"},
		NotBefore: time.Now().Add(-2 * time.Hour), NotAfter: time.Now().Add(-time.Hour)})
	stranger, _ := fakenet.New(t).Certificate("www.example.com")
	goodAddr := n.HTTPS(fakenet.Any(2), good, fakenet.HTTPReply{Body: "x"}).Addr()
	bad := map[string]netip.AddrPort{
		"wrong name":        n.HTTPS(fakenet.Any(3), wrongName, fakenet.HTTPReply{Body: "x"}).Addr(),
		"expired":           n.HTTPS(fakenet.Any(4), expired, fakenet.HTTPReply{Body: "x"}).Addr(),
		"unknown authority": n.HTTPS(fakenet.Any(5), stranger, fakenet.HTTPReply{Body: "x"}).Addr(),
	}
	g := n.Guard()
	const u = "https://www.example.com/"
	for _, mode := range []netguard.CertificateMode{netguard.RequireValidCertificate, netguard.ObserveCertificate} {
		resp, err := get(t, client(t, g, goodAddr, mode), u, 5*time.Second)
		if err != nil || resp.TLS == nil || len(resp.TLS.VerifiedChains) == 0 {
			t.Errorf("valid certificate, mode %d: %+v, %v", mode, resp, err)
		}
	}
	for name, addr := range bad {
		var tlsErr *netguard.TLSError
		if _, err := get(t, client(t, g, addr, netguard.RequireValidCertificate), u, 5*time.Second); !errors.As(err, &tlsErr) {
			t.Errorf("%s: err = %v", name, err)
		} else if strings.Contains(err.Error(), "other.example.com") {
			t.Errorf("%s: the error quotes the certificate: %v", name, err)
		}
		resp, err := get(t, client(t, g, addr, netguard.ObserveCertificate), u, 5*time.Second)
		if err != nil || len(resp.TLS.PeerCertificates) == 0 || len(resp.TLS.VerifiedChains) != 0 {
			t.Errorf("%s, observed: %v", name, err)
		}
	}
	plain := n.HTTP(fakenet.Any(6), fakenet.HTTPReply{})
	var tlsErr *netguard.TLSError
	if _, err := get(t, client(t, n.Guard(), plain.Addr(), netguard.ObserveCertificate), u, 5*time.Second); !errors.As(err, &tlsErr) {
		t.Errorf("plain HTTP: err = %v", err)
	}
}

// Whatever a server sends in place of a proper response must not come back in an error or a log line.
func TestErrorsAndLogsDoNotQuoteTheResponse(t *testing.T) {
	const canary = "canary-7f3a"
	var logged bytes.Buffer
	defer func(w io.Writer, l *slog.Logger) { log.SetOutput(w); slog.SetDefault(l) }(log.Writer(), slog.Default())
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	log.SetOutput(&logged)

	n := fakenet.New(t)
	servers := map[string]netip.AddrPort{
		"status line":     n.Raw(fakenet.Any(2), "HTTP/1.1 "+canary+"\r\n\r\n"),
		"not HTTP":        n.Raw(fakenet.Any(2), canary+"\r\n\r\n"),
		"header":          n.Raw(fakenet.Any(2), "HTTP/1.1 200 OK\r\n"+canary+"\r\n\r\n"),
		"chunk":           n.Raw(fakenet.Any(2), "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n"+canary+"\r\n"),
		"encoding":        n.Raw(fakenet.Any(2), "HTTP/1.1 200 OK\r\nTransfer-Encoding: "+canary+"\r\n\r\n"),
		"content length":  n.Raw(fakenet.Any(2), "HTTP/1.1 200 OK\r\nContent-Length: "+canary+"\r\n\r\n"),
		"short body":      n.Raw(fakenet.Any(2), "HTTP/1.1 200 OK\r\nContent-Length: 999\r\n\r\n"+canary),
		"not gzip":        n.Raw(fakenet.Any(2), "HTTP/1.1 200 OK\r\nContent-Encoding: gzip\r\n\r\n"+canary),
		"speaks first":    n.TCP(fakenet.Any(2), func(c net.Conn) { _, _ = io.WriteString(c, canary); _, _ = c.Read(make([]byte, 1)) }),
		"after the end":   n.Raw(fakenet.Any(2), "HTTP/1.1 204 No Content\r\n\r\n"+canary),
		"broken location": n.Raw(fakenet.Any(2), "HTTP/1.1 302 Found\r\nContent-Length: 0\r\nLocation: http://["+canary+"\r\n\r\n"),
	}
	g := n.Guard()
	succeeds := map[string]bool{"after the end": true, "broken location": true}
	for name, addr := range servers {
		for range 5 { // The transport's log line depends on a race.
			resp, err := get(t, client(t, g, addr, 0), "http://www.example.com/", 5*time.Second)
			if err == nil {
				_, err = io.ReadAll(resp.Body)
			}
			if (err == nil) != succeeds[name] {
				t.Errorf("%s: err = %v", name, err)
			}
			if err != nil && strings.Contains(err.Error(), canary) {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
	time.Sleep(50 * time.Millisecond) // For goroutines of the transport that still have something to log.
	log.SetOutput(io.Discard)
	if strings.Contains(logged.String(), canary) {
		t.Errorf("log: %s", logged.String())
	}
}

func TestResponseTimeouts(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	slowHeader := n.HTTP(fakenet.Any(2), fakenet.HTTPReply{HeaderDelay: time.Minute})
	slowBody := n.HTTP(fakenet.Any(2), fakenet.HTTPReply{Body: "slow body", BodyDelay: time.Minute})
	silent := n.Accept(fakenet.Any(2))
	g := n.Guard()
	short := limits
	short.ResponseHeaderTimeout, short.TLSHandshakeTimeout = 100*time.Millisecond, 100*time.Millisecond

	c, err := g.HTTPClient(slowHeader.Addr(), "www.example.com", short, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := get(t, c, "http://www.example.com/", 20*time.Second); !errors.Is(err, netguard.ErrResponseTimeout) {
		t.Errorf("headers: %v", err)
	}
	if c, err = g.HTTPClient(silent, "www.example.com", short, 0); err != nil {
		t.Fatal(err)
	}
	var tlsErr *netguard.TLSError
	if _, err := get(t, c, "https://www.example.com/", 20*time.Second); !errors.As(err, &tlsErr) {
		t.Errorf("TLS: %v", err)
	}
	resp, err := get(t, client(t, g, slowBody.Addr(), 0), "http://www.example.com/", 500*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadAll(resp.Body); !errors.Is(err, netguard.ErrResponseTimeout) {
		t.Errorf("body: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://www.example.com/", nil)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	if _, err := client(t, g, slowHeader.Addr(), 0).Do(req); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

func TestVantageServerClient(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	other := n.HTTP(fakenet.Any(3), fakenet.HTTPReply{Body: "other"})
	server := n.HTTP(fakenet.Any(2), fakenet.HTTPReply{Status: 307, Header: http.Header{"Location": {"http://" + other.Addr().String()}}})
	u, err := url.Parse("http://" + server.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	c, err := netguard.NewVantageServerClient(u, limits)
	if err != nil {
		t.Fatal(err)
	}
	// Loopback is denied by every guard but fine for the operator's own server.
	resp, err := get(t, c, u.String()+"/vantage/v1/jobs", 5*time.Second)
	if err != nil || resp.StatusCode != 307 {
		t.Errorf("%v, %v", resp, err)
	}
	if _, err := get(t, c, "http://"+other.Addr().String()+"/", 5*time.Second); err == nil {
		t.Error("a request to another origin was sent")
	}
	if len(other.Requests()) != 0 {
		t.Error("another server was contacted")
	}
	cfg, _ := n.Certificate("127.0.0.4")
	untrusted := n.HTTPS(fakenet.Any(4), cfg, fakenet.HTTPReply{})
	secureURL := &url.URL{Scheme: "https", Host: untrusted.Addr().String()}
	if c, err = netguard.NewVantageServerClient(secureURL, limits); err != nil {
		t.Fatal(err)
	}
	var tlsErr *netguard.TLSError
	if _, err := get(t, c, secureURL.String()+"/", 5*time.Second); !errors.As(err, &tlsErr) {
		t.Errorf("untrusted certificate: %v", err)
	}
	for _, good := range []string{"http://localhost:8080", "http://127.0.0.1", "http://[::1]:8080", "https://10.0.0.1"} {
		u, err := url.Parse(good)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := netguard.NewVantageServerClient(u, limits); err != nil {
			t.Errorf("%s: %v", good, err)
		}
	}
	for _, bad := range []string{"", "server.example.com", "ftp://server.example.com", "https://user:pw@server.example.com", "https:///x",
		// Without TLS the credential would be readable on the way.
		"http://server.example.com", "http://10.0.0.1", "http://localhost.example.com", "http://[2606:4700::1]:8080"} {
		u, err := url.Parse(bad)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := netguard.NewVantageServerClient(u, limits); err == nil {
			t.Errorf("%q was accepted", bad)
		} else if strings.Contains(err.Error(), "pw") {
			t.Errorf("the error quotes the URL: %v", err)
		}
	}
}

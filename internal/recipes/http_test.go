package recipes_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/testutil/fakenet"
)

// httpParams returns valid parameters with changes. A nil value removes the member.
func httpParams(port uint16, changes map[string]any) string {
	p := map[string]any{
		"scheme": "http", "port": port, "path": "/x", "expectStatus": []int{200},
		"matcher": map[string]string{"id": "m", "kind": "contains", "pattern": "p"}, "controlPorts": []int{},
	}
	for k, v := range changes {
		p[k] = v
		if v == nil {
			delete(p, k)
		}
	}
	return canonical(p)
}

var gitConfig = map[string]any{
	"path": "/.git/config", "matcher": map[string]string{"id": "git-config", "kind": "contains", "pattern": "[core]"},
}

const gitBody = "[core]\n\trepositoryformatversion = 0\n"

func httpFacts(t *testing.T, res recipes.Result) *recipes.HTTPFacts {
	t.Helper()
	if len(res.Facts.PerAddress) != 1 || res.Facts.PerAddress[0].HTTP == nil {
		t.Fatalf("no HTTP facts: %s", canonical(res))
	}
	return res.Facts.PerAddress[0].HTTP
}

func TestHTTPStatusOutcomes(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		status  int
		body    string
		outcome recipes.Outcome
		reason  recipes.Reason
	}{
		{200, gitBody, recipes.Exposed, recipes.ReasonContentMatched},
		{200, "<html>welcome</html>", recipes.NotExposed, recipes.ReasonMarkerAbsent},
		{200, "", recipes.NotExposed, recipes.ReasonMarkerAbsent},
		{401, gitBody, recipes.NotExposed, recipes.ReasonAccessDenied},
		{403, gitBody, recipes.NotExposed, recipes.ReasonAccessDenied},
		{404, gitBody, recipes.NotExposed, recipes.ReasonNotFound},
		{410, gitBody, recipes.NotExposed, recipes.ReasonNotFound},
		{301, gitBody, recipes.NotExposed, recipes.ReasonRedirect},
		{304, "", recipes.NotExposed, recipes.ReasonRedirect},
		{399, gitBody, recipes.NotExposed, recipes.ReasonRedirect},
		{201, gitBody, recipes.NotExposed, recipes.ReasonStatusMismatch},
		{204, "", recipes.NotExposed, recipes.ReasonStatusMismatch},
		{400, gitBody, recipes.NotExposed, recipes.ReasonStatusMismatch},
		{451, gitBody, recipes.NotExposed, recipes.ReasonStatusMismatch},
		{429, gitBody, recipes.Inconclusive, recipes.ReasonRateLimited},
		{500, gitBody, recipes.Inconclusive, recipes.ReasonServerError},
		{503, gitBody, recipes.Inconclusive, recipes.ReasonServerError},
		{600, gitBody, recipes.Inconclusive, recipes.ReasonProtocolError},
	} {
		t.Run(canonical(tt.status)+" "+string(tt.reason), func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			srv := n.HTTP(fakenet.Any(2), fakenet.HTTPReply{Status: tt.status, Body: tt.body})
			n.Resolver().SetHost(target, "127.0.0.2")
			res := run(t, n.Env(fakenet.EnvOptions{}), "http.path_exposed", httpParams(srv.Addr().Port(), gitConfig))
			want(t, res, tt.outcome, tt.reason)
			f := httpFacts(t, res)
			if f.Status != tt.status || (f.Body != nil) != (tt.status == 200) {
				t.Errorf("facts: %s", canonical(f))
			}
			if len(srv.Requests()) != 1 {
				t.Errorf("%d requests", len(srv.Requests()))
			}
		})
	}
}

func TestHTTPConnectionOutcomes(t *testing.T) {
	t.Parallel()
	at := fakenet.On(2, 8080)
	speak := func(response string) func(*fakenet.Network) uint16 {
		return func(n *fakenet.Network) uint16 { return n.Raw(fakenet.Any(2), response).Port() }
	}
	reply := func(r fakenet.HTTPReply) func(*fakenet.Network) uint16 {
		return func(n *fakenet.Network) uint16 { return n.HTTP(fakenet.Any(2), r).Addr().Port() }
	}
	https := map[string]any{"scheme": "https"}
	for _, tt := range []struct {
		name    string
		script  func(*fakenet.Network) (port uint16)
		changes map[string]any
		outcome recipes.Outcome
		reason  recipes.Reason
	}{
		{"refused", func(n *fakenet.Network) uint16 { return n.Refuse(at).Port() }, nil,
			recipes.NotExposed, recipes.ReasonConnectionRefused},
		{"timeout, path control succeeds", func(n *fakenet.Network) uint16 {
			n.Accept(fakenet.On(2, 8081))
			return n.Drop(at).Port()
		}, map[string]any{"controlPorts": []int{8081}}, recipes.NotExposed, recipes.ReasonFiltered},
		{"timeout, path control fails", func(n *fakenet.Network) uint16 {
			n.Drop(fakenet.On(2, 8081))
			return n.Drop(at).Port()
		}, map[string]any{"controlPorts": []int{8081}}, recipes.Inconclusive, recipes.ReasonHostUnreachable},
		{"unreachable", func(n *fakenet.Network) uint16 { return n.Unreachable(at).Port() }, nil,
			recipes.Inconclusive, recipes.ReasonHostUnreachable},
		{"local error", func(n *fakenet.Network) uint16 { return n.Fail(at, syscall.EMFILE).Port() }, nil,
			recipes.Inconclusive, recipes.ReasonProtocolError},
		{"TLS to a plain server", reply(fakenet.HTTPReply{Body: gitBody}), https, recipes.Inconclusive, recipes.ReasonTLSError},
		{"TLS handshake without an answer", func(n *fakenet.Network) uint16 { return n.Accept(fakenet.Any(2)).Port() }, https,
			recipes.Inconclusive, recipes.ReasonTLSError},
		{"not HTTP", speak("SSH-2.0-OpenSSH_9.9\r\n"), nil, recipes.Inconclusive, recipes.ReasonProtocolError},
		{"connection closed without a response", speak(""), nil, recipes.Inconclusive, recipes.ReasonProtocolError},
		{"body shorter than announced", speak("HTTP/1.1 200 OK\r\nContent-Length: 99\r\n\r\n[core]"), nil,
			recipes.Inconclusive, recipes.ReasonProtocolError},
		{"headers too large", reply(fakenet.HTTPReply{Header: http.Header{"X": {strings.Repeat("a", 100<<10)}}}), nil,
			recipes.Inconclusive, recipes.ReasonProtocolError},
		// The connection was accepted, so the port is not filtered, whatever the control ports say.
		{"no response in time", func(n *fakenet.Network) uint16 {
			n.Accept(fakenet.On(2, 8082))
			return n.HTTP(fakenet.Any(2), fakenet.HTTPReply{HeaderDelay: time.Minute}).Addr().Port()
		}, map[string]any{"controlPorts": []int{8082}}, recipes.Inconclusive, recipes.ReasonProtocolError},
		{"unknown encoding", reply(fakenet.HTTPReply{Header: http.Header{"Content-Encoding": {"br"}}, Body: "x"}), nil,
			recipes.Inconclusive, recipes.ReasonProtocolError},
		{"broken gzip", reply(fakenet.HTTPReply{Header: http.Header{"Content-Encoding": {"gzip"}}, Body: gitBody}), nil,
			recipes.Inconclusive, recipes.ReasonProtocolError},
		{"gzip that was not asked for", reply(fakenet.HTTPReply{Body: gitBody, Gzip: true}), nil,
			recipes.Exposed, recipes.ReasonContentMatched},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			n.Resolver().SetHost(target, "127.0.0.2")
			changes := map[string]any{"matcher": gitConfig["matcher"]}
			for k, v := range tt.changes {
				changes[k] = v
			}
			port := tt.script(n)
			timeouts := fakenet.DefaultTimeouts
			if strings.Contains(tt.name, "no response") || strings.Contains(tt.name, "without an answer") {
				timeouts.ResponseHeader, timeouts.TLSHandshake = 300*time.Millisecond, 300*time.Millisecond
			}
			res := run(t, n.Env(fakenet.EnvOptions{Timeouts: timeouts}), "http.path_exposed", httpParams(port, changes))
			want(t, res, tt.outcome, tt.reason)
			if n.Dialled(fakenet.On(2, port)) != 1 {
				t.Errorf("%d attempts", n.Dialled(fakenet.On(2, port)))
			}
		})
	}
}

func TestHTTPBodyLimit(t *testing.T) {
	t.Parallel()
	const limit = 1 << 20
	padding := strings.Repeat("a", limit)
	for _, tt := range []struct {
		name      string
		body      string
		gzip      bool
		truncated bool
		outcome   recipes.Outcome
		reason    recipes.Reason
	}{
		{"marker at the end of 1 MiB", padding[:limit-6] + "[core]", false, false, recipes.Exposed, recipes.ReasonContentMatched},
		{"exactly 1 MiB without marker", padding, false, false, recipes.NotExposed, recipes.ReasonMarkerAbsent},
		{"marker within the limit of a longer body", "[core]" + padding, false, true, recipes.Exposed, recipes.ReasonContentMatched},
		{"marker after the limit", padding + "[core]", false, true, recipes.Inconclusive, recipes.ReasonProtocolError},
		{"compressed body that expands", strings.Repeat(padding, 20), true, true, recipes.Inconclusive, recipes.ReasonProtocolError},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			srv := n.HTTP(fakenet.Any(2), fakenet.HTTPReply{Body: tt.body, Gzip: tt.gzip})
			n.Resolver().SetHost(target, "127.0.0.2")
			res := run(t, n.Env(fakenet.EnvOptions{}), "http.path_exposed", httpParams(srv.Addr().Port(), gitConfig))
			want(t, res, tt.outcome, tt.reason)
			sum := sha256.Sum256([]byte(tt.body[:limit]))
			b := httpFacts(t, res).Body
			if b == nil || b.Length != limit || b.Truncated != tt.truncated || b.SHA256 != hex.EncodeToString(sum[:]) {
				t.Errorf("body: %+v", b)
			}
		})
	}
}

func TestHTTPRequest(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	srv := n.HTTP(fakenet.Any(2), fakenet.HTTPReply{Header: http.Header{"Set-Cookie": {"a=b"}}})
	n.Resolver().SetHost(target, "127.0.0.2")
	env := n.Env(fakenet.EnvOptions{})
	paths := map[string]string{
		"/.git/config": "/.git/config", "/a b": "/a%20b", "/a%20b%2Fc d": "/a%20b%2Fc%20d", "//a//b/": "//a//b/", "/\u00fc": "/%C3%BC",
		"/!$&'()*+,;=:@[]~": "/!$&'()*+,;=:@[]~", "/%2e/x": "/%2e/x", `/"<>^{|}` + "`": "/%22%3C%3E%5E%7B%7C%7D%60",
	}
	var wantURIs []string
	for path, uri := range paths {
		run(t, env, "http.path_exposed", httpParams(srv.Addr().Port(), map[string]any{"path": path}))
		wantURIs = append(wantURIs, uri)
	}
	requests := srv.Requests()
	if len(requests) != len(paths) {
		t.Fatalf("%d requests", len(requests))
	}
	for i, r := range requests {
		if r.RequestURI != wantURIs[i] {
			t.Errorf("request for %q, want %q", r.RequestURI, wantURIs[i])
		}
		_, port, _ := net.SplitHostPort(srv.Addr().String())
		if r.Method != "GET" || r.Host != target+":"+port || r.ContentLength != 0 {
			t.Errorf("%s, host %q, length %d", r.Method, r.Host, r.ContentLength)
		}
		for name := range r.Header {
			if name != "User-Agent" && name != "Accept" && name != "Connection" {
				t.Errorf("unexpected header %s: %q", name, r.Header[name])
			}
		}
		if ua := r.UserAgent(); ua != "Quittance/v0.0.0-test (+https://github.com/Mohith-c7/quittance)" || r.Header.Get("Accept") != "*/*" {
			t.Errorf("headers: %v", r.Header)
		}
	}
}

func TestHTTPFacts(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("s", 300)
	n := fakenet.New(t)
	srv := n.HTTP(fakenet.Any(2), fakenet.HTTPReply{Body: gitBody, Header: http.Header{
		"Content-Type": {"text/plain"}, "Server": {long}, "X-Secret": {"canary"}, "Set-Cookie": {"canary=1"},
	}})
	n.Resolver().SetHost(target, "127.0.0.2")
	res := run(t, n.Env(fakenet.EnvOptions{}), "http.path_exposed", httpParams(srv.Addr().Port(), gitConfig))
	sum := sha256.Sum256([]byte(gitBody))
	wantFacts := `{"addresses":["127.0.0.2"],"perAddress":[{"address":"127.0.0.2","outcome":"exposed","reason":"content_matched",` +
		`"http":{"status":200,"contentType":"text/plain","contentLength":"36","server":"` + long[:200] + `",` +
		`"body":{"length":36,"sha256":"` + hex.EncodeToString(sum[:]) + `","truncated":false,"matcherId":"git-config","matched":true}}}]}`
	if got := canonical(res.Facts); got != wantFacts {
		t.Errorf("got  %s\nwant %s", got, wantFacts)
	}
}

func TestHTTPRedirectFacts(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	n.Resolver().SetHost(target, "127.0.0.2")
	followed := n.HTTP(fakenet.Any(3), fakenet.HTTPReply{Body: gitBody})
	for location, wantHost := range map[string]string{
		"http://" + followed.Addr().String() + "/canary?token=canary#canary": "http " + followed.Addr().String(),
		"https://user:canary@login.example.net/canary":                       "https login.example.net",
		"/canary":        "http " + target,
		"canary:canary":  " ",
		"http://[canary": " ",
		"":               " ",
	} {
		srv := n.HTTP(fakenet.Any(2), fakenet.HTTPReply{Status: 302, Header: http.Header{"Location": {location}}})
		res := run(t, n.Env(fakenet.EnvOptions{}), "http.path_exposed", httpParams(srv.Addr().Port(), gitConfig))
		want(t, res, recipes.NotExposed, recipes.ReasonRedirect)
		f := httpFacts(t, res)
		got := strings.TrimSuffix(f.LocationScheme+" "+f.LocationHost, ":"+canonical(srv.Addr().Port()))
		if got != wantHost {
			t.Errorf("%q: %q, want %q", location, got, wantHost)
		}
		if strings.Contains(canonical(res), "canary") {
			t.Errorf("%q: %s", location, canonical(res))
		}
	}
	if len(followed.Requests()) != 0 {
		t.Error("a redirect was followed")
	}
}

func TestHTTPS(t *testing.T) {
	t.Parallel()
	n := fakenet.New(t)
	n.Resolver().SetHost(target, "127.0.0.2")
	for _, names := range [][]string{{target}, {"other.example.com"}} {
		cfg, leaf := n.Certificate(names...)
		srv := n.HTTPS(fakenet.Any(2), cfg, fakenet.HTTPReply{Body: gitBody})
		params := httpParams(srv.Addr().Port(), map[string]any{"scheme": "https", "path": "/.git/config", "matcher": gitConfig["matcher"]})
		res := run(t, n.Env(fakenet.EnvOptions{}), "http.path_exposed", params)
		want(t, res, recipes.Exposed, recipes.ReasonContentMatched)
		sum := sha256.Sum256(leaf.Raw)
		wantTLS := recipes.TLSFacts{Version: "TLS 1.3", LeafSHA256: hex.EncodeToString(sum[:]), ChainValidated: names[0] == target}
		if f := httpFacts(t, res); f.TLS == nil || *f.TLS != wantTLS {
			t.Errorf("%v: %+v, want %+v", names, f.TLS, wantTLS)
		}
		if r := srv.Requests(); r[0].TLS.ServerName != target {
			t.Errorf("SNI %q", r[0].TLS.ServerName)
		}
	}
}

func TestHTTPSeveralAddresses(t *testing.T) {
	t.Parallel()
	clean, exposed, broken := fakenet.HTTPReply{Status: 404}, fakenet.HTTPReply{Body: gitBody}, fakenet.HTTPReply{Status: 500}
	for _, tt := range []struct {
		name    string
		replies []fakenet.HTTPReply
		outcome recipes.Outcome
		reason  recipes.Reason
	}{
		{"one exposed", []fakenet.HTTPReply{clean, broken, exposed}, recipes.Exposed, recipes.ReasonContentMatched},
		{"all clean", []fakenet.HTTPReply{clean, clean}, recipes.NotExposed, recipes.ReasonNotFound},
		{"mixed", []fakenet.HTTPReply{clean, broken}, recipes.Inconclusive, recipes.ReasonServerError},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			n := fakenet.New(t)
			var port uint16
			var names []string
			for i, reply := range tt.replies {
				srv := n.HTTP(fakenet.On(byte(i+2), port), reply)
				port = srv.Addr().Port()
				names = append(names, srv.Addr().Addr().String())
			}
			n.Resolver().SetHost(target, names...)
			res := run(t, n.Env(fakenet.EnvOptions{}), "http.path_exposed", httpParams(port, gitConfig))
			want(t, res, tt.outcome, tt.reason)
			if len(res.Facts.PerAddress) != len(tt.replies) {
				t.Errorf("facts: %s", canonical(res.Facts))
			}
		})
	}
}

// What a target serves must appear nowhere but in the memory of the matcher.
func TestSecretHygiene(t *testing.T) {
	const canary = "CANARY-9b1f"
	var logged bytes.Buffer
	defer func(w io.Writer, l *slog.Logger) { log.SetOutput(w); slog.SetDefault(l) }(log.Writer(), slog.Default())
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
	log.SetOutput(&logged)

	n := fakenet.New(t)
	n.Resolver().SetHost(target, "127.0.0.2")
	secret := http.Header{
		"Set-Cookie": {"session=" + canary}, "Authorization": {"Bearer " + canary}, "X-Api-Key": {canary},
		"Www-Authenticate": {`Bearer realm="` + canary + `"`},
	}
	secretWithRedirect := secret.Clone()
	secretWithRedirect.Set("Location", "https://login.example.net/"+canary+"?t="+canary)
	body := "[core]\npassword = " + canary + "\n"
	cfg, _ := n.Certificate(target)
	plain := map[string]netip.AddrPort{
		"match":           n.HTTP(fakenet.Any(2), fakenet.HTTPReply{Body: body, Header: secret}).Addr(),
		"match, gzip":     n.HTTP(fakenet.Any(2), fakenet.HTTPReply{Body: body, Header: secret, Gzip: true}).Addr(),
		"denied":          n.HTTP(fakenet.Any(2), fakenet.HTTPReply{Status: 401, Body: body, Header: secret}).Addr(),
		"redirect":        n.HTTP(fakenet.Any(2), fakenet.HTTPReply{Status: 302, Header: secretWithRedirect}).Addr(),
		"server error":    n.HTTP(fakenet.Any(2), fakenet.HTTPReply{Status: 500, Body: body, Header: secret}).Addr(),
		"not HTTP":        n.Raw(fakenet.Any(2), canary+"\r\n\r\n"),
		"bad header":      n.Raw(fakenet.Any(2), "HTTP/1.1 200 OK\r\n"+canary+"\r\n\r\n"),
		"short body":      n.Raw(fakenet.Any(2), "HTTP/1.1 200 OK\r\nContent-Length: 999\r\n\r\n"+body),
		"speaks first":    n.TCP(fakenet.Any(2), func(c net.Conn) { _, _ = io.WriteString(c, canary); _, _ = c.Read(make([]byte, 1)) }),
		"broken location": n.Raw(fakenet.Any(2), "HTTP/1.1 302 Found\r\nContent-Length: 0\r\nLocation: http://["+canary+"\r\n\r\n"),
	}
	secure := n.HTTPS(fakenet.Any(2), cfg, fakenet.HTTPReply{Body: body, Header: secret}).Addr()
	env := n.Env(fakenet.EnvOptions{})
	check := func(name, params string) recipes.Result {
		res, err := lookup(t, "http.path_exposed").Run(t.Context(), env, target, []byte(params))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		slog.Info("result", "result", res) // What a careless caller would log.
		if text := canonical(res); strings.Contains(text, canary) {
			t.Errorf("%s: %s", name, text)
		}
		return res
	}
	for name, addr := range plain {
		res := check(name, httpParams(addr.Port(), gitConfig))
		if strings.HasPrefix(name, "match") {
			want(t, res, recipes.Exposed, recipes.ReasonContentMatched)
		}
	}
	want(t, check("https", httpParams(secure.Port(), map[string]any{"scheme": "https", "path": "/.git/config", "matcher": gitConfig["matcher"]})),
		recipes.Exposed, recipes.ReasonContentMatched)
	speaks := plain["speaks first"]
	if _, err := lookup(t, "tcp.port_open").Run(t.Context(), env, target, []byte(tcpParams(speaks.Port()))); err != nil {
		t.Error(err)
	}
	time.Sleep(50 * time.Millisecond) // For goroutines of the transport that still have something to log.
	log.SetOutput(io.Discard)
	slog.SetDefault(slog.New(slog.DiscardHandler))
	if strings.Contains(logged.String(), canary) {
		t.Errorf("log: %s", logged.String())
	}
	if !strings.Contains(logged.String(), "content_matched") {
		t.Error("the log was not captured")
	}
}

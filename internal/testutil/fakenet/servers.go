package fakenet

import (
	"bytes"
	"compress/gzip"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"sync"
	"testing"
	"time"
)

// Accept opens a TCP port that accepts connections, sends nothing and closes when the client does.
func (n *Network) Accept(addr netip.AddrPort) netip.AddrPort {
	n.t.Helper()
	return n.TCP(addr, func(conn net.Conn) { _, _ = io.Copy(io.Discard, conn) })
}

// TCP opens a port that passes each connection to serve and closes it afterwards. When the test ends, open
// connections are closed.
func (n *Network) TCP(addr netip.AddrPort, serve func(net.Conn)) netip.AddrPort {
	n.t.Helper()
	ln := n.listen(addr)
	bound := addrPort(ln.Addr())
	n.allow(bound)

	var mu sync.Mutex
	conns, stopping := map[net.Conn]bool{}, false
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return // The listener was closed.
			}
			mu.Lock()
			if stopping {
				mu.Unlock()
				_ = conn.Close()
				return
			}
			conns[conn] = true
			mu.Unlock()
			wg.Go(func() {
				serve(conn)
				_ = conn.Close() // The client may have closed it already.
				mu.Lock()
				defer mu.Unlock()
				delete(conns, conn)
			})
		}
	})
	n.t.Cleanup(func() {
		_ = ln.Close()
		mu.Lock()
		stopping = true
		for conn := range conns {
			_ = conn.Close()
		}
		mu.Unlock()
		wg.Wait()
	})
	return bound
}

// Raw opens a port that reads a request and answers with the given bytes, which need not be HTTP.
func (n *Network) Raw(addr netip.AddrPort, response string) netip.AddrPort {
	n.t.Helper()
	return n.TCP(addr, func(conn net.Conn) {
		if _, err := conn.Read(make([]byte, 4096)); err != nil {
			return
		}
		_, _ = io.WriteString(conn, response)
	})
}

// HTTPReply is a scripted response.
type HTTPReply struct {
	Status int // 200 if zero
	Header http.Header
	Body   string
	// Gzip compresses the body and says so, whether or not the client asked for it.
	Gzip bool
	// HeaderDelay is the time before the status line, BodyDelay the time in the middle of the body.
	HeaderDelay, BodyDelay time.Duration
}

// HTTPServer is a fake web server.
type HTTPServer struct {
	addr     netip.AddrPort
	mu       sync.Mutex
	requests []*http.Request
}

// Addr returns the address of the server.
func (s *HTTPServer) Addr() netip.AddrPort { return s.addr }

// Requests returns the requests that the server received. Their bodies are closed.
func (s *HTTPServer) Requests() []*http.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*http.Request(nil), s.requests...)
}

// HTTP starts a web server that gives the reply to every request.
func (n *Network) HTTP(addr netip.AddrPort, reply HTTPReply) *HTTPServer {
	n.t.Helper()
	return n.HTTPHandler(addr, nil, reply.handler())
}

// HTTPS starts a web server with TLS. Certificate gives usable configurations.
func (n *Network) HTTPS(addr netip.AddrPort, cfg *tls.Config, reply HTTPReply) *HTTPServer {
	n.t.Helper()
	return n.HTTPHandler(addr, cfg, reply.handler())
}

// HTTPHandler starts a web server with any handler. A nil configuration means plain HTTP.
func (n *Network) HTTPHandler(addr netip.AddrPort, cfg *tls.Config, h http.Handler) *HTTPServer {
	n.t.Helper()
	s := &HTTPServer{}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.requests = append(s.requests, r)
		s.mu.Unlock()
		h.ServeHTTP(w, r)
	}))
	if err := srv.Listener.Close(); err != nil {
		n.t.Fatal(err)
	}
	srv.Listener = n.listen(addr)
	// Clients that give up on purpose would fill the output of the test.
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.addr = addrPort(srv.Listener.Addr())
	n.allow(s.addr)
	if cfg != nil {
		srv.TLS = cfg
		srv.StartTLS()
	} else {
		srv.Start()
	}
	n.t.Cleanup(srv.Close)
	return s
}

func (r HTTPReply) handler() http.Handler {
	body := []byte(r.Body)
	if r.Gzip {
		var buf bytes.Buffer
		z := gzip.NewWriter(&buf)
		_, writeErr := z.Write(body)
		if err := z.Close(); err != nil || writeErr != nil {
			panic("fakenet: writing to memory failed")
		}
		body = buf.Bytes()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		wait := func(d time.Duration) {
			select {
			case <-time.After(d):
			case <-req.Context().Done():
			}
		}
		if r.HeaderDelay > 0 {
			wait(r.HeaderDelay)
		}
		for name, values := range r.Header {
			w.Header()[name] = values
		}
		if r.Gzip {
			w.Header().Set("Content-Encoding", "gzip")
		}
		status := r.Status
		if status == 0 {
			status = http.StatusOK
		}
		if len(body) > 0 {
			w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		}
		w.WriteHeader(status)
		if r.BodyDelay > 0 {
			_, _ = w.Write(body[:len(body)/2]) // The client may have gone; so in the lines below.
			_ = http.NewResponseController(w).Flush()
			wait(r.BodyDelay)
			_, _ = w.Write(body[len(body)/2:])
			return
		}
		_, _ = w.Write(body)
	})
}

// authority signs the certificates of a network.
type authority struct {
	t    testing.TB
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	pool *x509.CertPool
}

func newAuthority(t testing.TB) *authority {
	t.Helper()
	ca := &authority{t: t, pool: x509.NewCertPool()}
	ca.key = newKey(t)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "fakenet CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &ca.key.PublicKey, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	if ca.cert, err = x509.ParseCertificate(der); err != nil {
		t.Fatal(err)
	}
	ca.pool.AddCert(ca.cert)
	return ca
}

func newKey(t testing.TB) *ecdsa.PrivateKey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// Certificate returns a server configuration with a certificate for the names, which guards of this network
// trust, and the certificate itself.
func (n *Network) Certificate(names ...string) (*tls.Config, *x509.Certificate) {
	n.t.Helper()
	return n.CertificateFor(&x509.Certificate{DNSNames: names})
}

// CertificateFor is like Certificate for a template of the caller, for example an expired one. Missing
// members are filled in.
func (n *Network) CertificateFor(template *x509.Certificate) (*tls.Config, *x509.Certificate) {
	n.t.Helper()
	c := *template
	if c.SerialNumber == nil {
		c.SerialNumber = big.NewInt(2)
	}
	if c.NotBefore.IsZero() {
		c.NotBefore = time.Now().Add(-time.Hour)
	}
	if c.NotAfter.IsZero() {
		c.NotAfter = time.Now().Add(time.Hour)
	}
	key := newKey(n.t)
	der, err := x509.CreateCertificate(rand.Reader, &c, n.ca.cert, &key.PublicKey, n.ca.key)
	if err != nil {
		n.t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		n.t.Fatal(err)
	}
	return &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}, leaf
}

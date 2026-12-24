package netguard

import (
	"compress/gzip"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"
)

// maxHeaderBytes bounds the status line and headers of a response.
const maxHeaderBytes = 64 << 10

// Limits bounds a request. Every member is required.
type Limits struct {
	ConnectTimeout, TLSHandshakeTimeout, ResponseHeaderTimeout time.Duration
	// MaxResponseBytes bounds the body as received, MaxDecompressedBytes the body as read by the caller.
	MaxResponseBytes, MaxDecompressedBytes int64
}

func (l Limits) validate() error {
	if l.ConnectTimeout <= 0 || l.TLSHandshakeTimeout <= 0 || l.ResponseHeaderTimeout <= 0 ||
		l.MaxResponseBytes <= 0 || l.MaxDecompressedBytes <= 0 {
		return errors.New("netguard: every limit must be positive")
	}
	return nil
}

// CertificateMode says what an invalid certificate means. The zero value is the safe one.
type CertificateMode int

const (
	// RequireValidCertificate fails the handshake if the chain or the name is wrong.
	RequireValidCertificate CertificateMode = iota
	// ObserveCertificate continues, because an exposure behind an invalid certificate is still one. The
	// VerifiedChains of the response's TLS state are set only if the chain and the name are valid. Never
	// send anything confidential in this mode.
	ObserveCertificate
)

// HTTPClient returns a client that can connect only to target, whatever URL it is asked for. serverName is
// used for TLS. The client ignores proxies, does not follow redirects and does not reuse connections; its
// errors never quote the response. Each request needs a context with a deadline.
//
// It asks for no compression. If the server sends gzip anyway, the body is decompressed within the limits;
// a body in any other coding, or in several, is left as it is, together with its header; see ContentCodings.
func (g *Guard) HTTPClient(target netip.AddrPort, serverName string, limits Limits, mode CertificateMode) (*http.Client, error) {
	if err := limits.validate(); err != nil {
		return nil, err
	}
	if _, err := g.policy.check(target); err != nil {
		return nil, err
	}
	dial := func(ctx context.Context) (net.Conn, error) { return g.DialTCP(ctx, target) }
	return newClient(dial, serverName, g.roots, limits, mode, nil), nil
}

// NewVantageServerClient returns the client with which a vantage talks to the Quittance server. It is the
// one client that is exempt from the address policy: its destination comes from the operator's
// configuration, and the server may be in the operator's own network. It refuses requests to any other
// origin, because they would carry the vantage's credential there, and for the same reason a server URL
// without TLS unless the server is on this machine. Everything else is as for HTTPClient.
func NewVantageServerClient(server *url.URL, limits Limits) (*http.Client, error) {
	if err := limits.validate(); err != nil {
		return nil, err
	}
	port := server.Port()
	switch {
	case server.Hostname() == "" || server.User != nil:
		return nil, errors.New("netguard: the server URL must have a host and no credentials")
	case server.Scheme == "https" && port == "":
		port = "443"
	case server.Scheme == "http" && port == "":
		port = "80"
	case server.Scheme != "https" && server.Scheme != "http":
		return nil, errors.New("netguard: the server URL must start with https:// or http://")
	}
	if server.Scheme == "http" && !isLoopback(server.Hostname()) {
		return nil, errors.New("netguard: the server URL must start with https:// unless the host is this machine, " +
			"because requests carry the vantage's credential")
	}
	roots, err := systemRoots()
	if err != nil {
		return nil, fmt.Errorf("netguard: load root certificates: %w", err)
	}
	address := net.JoinHostPort(server.Hostname(), port)
	dial := func(ctx context.Context) (net.Conn, error) {
		conn, err := new(net.Dialer).DialContext(ctx, "tcp", address)
		if err != nil {
			return nil, &DialError{Failure: classifyDial(err), Err: err}
		}
		return conn, nil
	}
	return newClient(dial, server.Hostname(), roots, limits, RequireValidCertificate, server), nil
}

func isLoopback(host string) bool {
	if addr, err := netip.ParseAddr(host); err == nil {
		return addr.Unmap().IsLoopback()
	}
	return strings.EqualFold(host, "localhost")
}

func newClient(dial func(context.Context) (net.Conn, error), serverName string, roots *x509.CertPool,
	limits Limits, mode CertificateMode, onlyOrigin *url.URL) *http.Client {
	connect := func(ctx context.Context) (net.Conn, error) {
		ctx, cancel := context.WithTimeout(ctx, limits.ConnectTimeout)
		defer cancel()
		return dial(ctx)
	}
	base := &http.Transport{
		Proxy: nil, // Not the default: http.ProxyFromEnvironment is a choice of http.DefaultTransport.
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			conn, err := connect(ctx)
			if err != nil {
				return nil, err
			}
			return newQuietConn(conn, nil), nil
		},
		DialTLSContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			conn, err := connect(ctx)
			if err != nil {
				return nil, err
			}
			tlsConn, state, err := handshake(ctx, conn, serverName, roots, limits.TLSHandshakeTimeout, mode)
			if err != nil {
				_ = conn.Close() // The handshake error is the one that matters.
				return nil, err
			}
			return newQuietConn(tlsConn, state), nil
		},
		ResponseHeaderTimeout:  limits.ResponseHeaderTimeout,
		MaxResponseHeaderBytes: maxHeaderBytes,
		DisableKeepAlives:      true,
		DisableCompression:     true, // The transport would decompress without a limit.
	}
	return &http.Client{
		Transport:     &transport{base: base, limits: limits, onlyOrigin: onlyOrigin},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func handshake(ctx context.Context, conn net.Conn, serverName string, roots *x509.CertPool,
	timeout time.Duration, mode CertificateMode) (net.Conn, *tls.ConnectionState, error) {
	cfg := &tls.Config{ServerName: serverName, RootCAs: roots, MinVersion: tls.VersionTLS12}
	if mode == ObserveCertificate {
		cfg.InsecureSkipVerify = true // Verified below, without ending the connection.
		cfg.MinVersion = tls.VersionTLS10
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	tlsConn := tls.Client(conn, cfg)
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		reason := "protocol error"
		var certErr *tls.CertificateVerificationError
		switch {
		case errors.As(err, &certErr):
			reason = "the certificate is not valid for the host"
		case isTimeout(err):
			reason = "timeout"
		}
		return nil, nil, &TLSError{Reason: reason}
	}
	state := tlsConn.ConnectionState()
	if mode == ObserveCertificate {
		state.VerifiedChains = verifyChain(state.PeerCertificates, serverName, roots, time.Time{})
	}
	return tlsConn, &state, nil
}

// verifyChain judges the chain at the given time, or now if that is the zero time. An empty name is not checked.
func verifyChain(certs []*x509.Certificate, serverName string, roots *x509.CertPool, at time.Time) [][]*x509.Certificate {
	if len(certs) == 0 {
		return nil
	}
	intermediates := x509.NewCertPool()
	for _, c := range certs[1:] {
		intermediates.AddCert(c)
	}
	chains, err := certs[0].Verify(x509.VerifyOptions{
		DNSName: serverName, Roots: roots, Intermediates: intermediates, CurrentTime: at,
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	})
	if err != nil {
		return nil // "Not valid" is the observation; the caller records it.
	}
	return chains
}

// quietConn holds back what the peer sends before we have sent anything. If a server speaks first,
// http.Transport writes its bytes to the standard logger, where they must never appear.
type quietConn struct {
	net.Conn
	state *tls.ConnectionState
	once  sync.Once
	open  chan struct{}
}

func newQuietConn(c net.Conn, state *tls.ConnectionState) *quietConn {
	return &quietConn{Conn: c, state: state, open: make(chan struct{})}
}

func (c *quietConn) release() { c.once.Do(func() { close(c.open) }) }

func (c *quietConn) Read(p []byte) (int, error) {
	<-c.open
	return c.Conn.Read(p)
}

func (c *quietConn) Write(p []byte) (int, error) {
	defer c.release()
	return c.Conn.Write(p)
}

func (c *quietConn) Close() error {
	defer c.release()
	return c.Conn.Close()
}

// transport adds to http.Transport what this package promises about errors and sizes.
type transport struct {
	base       *http.Transport
	limits     Limits
	onlyOrigin *url.URL
}

func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	refuse := func(err error) (*http.Response, error) {
		if req.Body != nil {
			_ = req.Body.Close() // Required of a RoundTripper; the request was not sent.
		}
		return nil, err
	}
	if _, ok := req.Context().Deadline(); !ok {
		return refuse(ErrNoDeadline)
	}
	if o := t.onlyOrigin; o != nil && (req.URL.Scheme != o.Scheme || req.URL.Host != o.Host) {
		return refuse(errors.New("netguard: request to an origin other than the configured server"))
	}

	var conn *quietConn
	trace := &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) { conn, _ = info.Conn.(*quietConn) }}
	resp, err := t.base.RoundTrip(req.WithContext(httptrace.WithClientTrace(req.Context(), trace)))
	if err != nil {
		return nil, safeError(req.Context(), err)
	}
	if conn != nil {
		resp.TLS = conn.state
	}
	// http.Client quotes a Location it cannot parse in its error. Without one it returns the response.
	if _, err := req.URL.Parse(resp.Header.Get("Location")); err != nil {
		resp.Header.Del("Location")
	}
	t.limitBody(req.Context(), resp)
	return resp, nil
}

func safeError(ctx context.Context, err error) error {
	var dialErr *DialError
	var tlsErr *TLSError
	switch {
	case errors.As(err, &dialErr):
		return dialErr
	case errors.As(err, &tlsErr):
		return tlsErr
	case errors.Is(err, ErrResponseTooLarge):
		return ErrResponseTooLarge
	case ctx.Err() != nil && !errors.Is(ctx.Err(), context.DeadlineExceeded):
		return ctx.Err()
	case ctx.Err() != nil, isTimeout(err):
		return ErrResponseTimeout
	}
	return ErrMalformedResponse
}

// ContentCodings returns the codings that are applied to a body according to all Content-Encoding lines of
// its header, without "identity". For a response from HTTPClient, it is empty if the body can be read as is.
func ContentCodings(h http.Header) []string {
	var out []string
	for _, line := range h.Values("Content-Encoding") {
		for coding := range strings.SplitSeq(line, ",") {
			if coding = strings.ToLower(strings.TrimSpace(coding)); coding != "" && coding != "identity" {
				out = append(out, coding)
			}
		}
	}
	return out
}

func (t *transport) limitBody(ctx context.Context, resp *http.Response) {
	body := &limitedBody{ctx: ctx, raw: resp.Body, r: &cappedReader{r: resp.Body, left: t.limits.MaxResponseBytes}}
	if codings := ContentCodings(resp.Header); len(codings) == 1 && (codings[0] == "gzip" || codings[0] == "x-gzip") {
		body.r = &cappedReader{r: &gzipReader{src: body.r}, left: t.limits.MaxDecompressedBytes}
		resp.Header.Del("Content-Encoding")
		resp.ContentLength, resp.Uncompressed = -1, true
	}
	resp.Body = body
}

type limitedBody struct {
	ctx context.Context
	raw io.Closer
	r   io.Reader
}

func (b *limitedBody) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	if err != nil && err != io.EOF {
		err = safeError(b.ctx, err)
	}
	return n, err
}

func (b *limitedBody) Close() error { return b.raw.Close() }

// cappedReader returns at most left bytes and then ErrResponseTooLarge if there are more. Unlike
// io.LimitReader it does not present a cut-off body as a complete one.
type cappedReader struct {
	r    io.Reader
	left int64
}

func (c *cappedReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if c.left == 0 {
		var probe [1]byte
		n, err := io.ReadFull(c.r, probe[:])
		if n > 0 {
			return 0, ErrResponseTooLarge
		}
		return 0, err
	}
	if int64(len(p)) > c.left {
		p = p[:c.left]
	}
	n, err := c.r.Read(p)
	c.left -= int64(n)
	return n, err
}

// gzipReader reads the gzip header on first use, so that a bad one is an error of the body.
type gzipReader struct {
	src io.Reader
	z   *gzip.Reader
}

func (g *gzipReader) Read(p []byte) (int, error) {
	if g.z == nil {
		z, err := gzip.NewReader(g.src)
		if err != nil {
			return 0, err
		}
		g.z = z
	}
	return g.z.Read(p)
}

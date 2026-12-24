package netguard

import (
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"testing"
	"time"
)

// net/http reads the proxy variables once per process, so a test that sets them could pass for the wrong
// reason. This one looks at the setting itself, and at the others that rules 5 to 8 require.
func TestEveryClientHasTheRequiredSettings(t *testing.T) {
	resolver, err := NewResolver([]netip.AddrPort{netip.MustParseAddrPort("8.8.8.8:53")})
	if err != nil {
		t.Fatal(err)
	}
	guard, err := New(Strict(), resolver)
	if err != nil {
		t.Fatal(err)
	}
	limits := Limits{time.Second, time.Second, time.Second, 1, 1}
	pinned, err := guard.HTTPClient(netip.MustParseAddrPort("8.8.8.8:443"), "example.com", limits, RequireValidCertificate)
	if err != nil {
		t.Fatal(err)
	}
	vantage, err := NewVantageServerClient(&url.URL{Scheme: "https", Host: "example.com"}, limits)
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]*http.Client{"pinned": pinned, "vantage": vantage} {
		base := c.Transport.(*transport).base
		if base.Proxy != nil || !base.DisableKeepAlives || !base.DisableCompression ||
			base.DialContext == nil || base.DialTLSContext == nil ||
			base.ResponseHeaderTimeout != time.Second || base.MaxResponseHeaderBytes != maxHeaderBytes || c.Jar != nil {
			t.Errorf("%s: unexpected settings", name)
		}
		if err := c.CheckRedirect(nil, nil); err != http.ErrUseLastResponse {
			t.Errorf("%s: redirects: %v", name, err)
		}
	}
}

// If http.Transport reads before it has sent a request, it logs what it reads. Whether it does depends on a
// race, so the connection is tested by itself.
func TestQuietConnReadsNothingBeforeTheFirstWrite(t *testing.T) {
	client, server := net.Pipe()
	defer func() { _ = server.Close() }()
	c := newQuietConn(client, nil)
	go func() { _, _ = server.Write([]byte("banner")) }()

	read := make(chan string, 1)
	go func() {
		buf := make([]byte, 6)
		n, _ := c.Read(buf)
		read <- string(buf[:n])
	}()
	select {
	case got := <-read:
		t.Fatalf("read %q before anything was written", got)
	case <-time.After(50 * time.Millisecond):
	}
	go func() { _, _ = server.Read(make([]byte, 7)) }()
	if _, err := c.Write([]byte("request")); err != nil {
		t.Fatal(err)
	}
	if got := <-read; got != "banner" {
		t.Errorf("read %q", got)
	}

	// Closing must release a reader too.
	blocked := newQuietConn(client, nil)
	done := make(chan struct{})
	go func() { _, _ = blocked.Read(make([]byte, 1)); close(done) }()
	_ = blocked.Close()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("Close does not release Read")
	}
}

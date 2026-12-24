package fakenet

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"testing"
	"time"
)

// Authority is a certificate authority.
type Authority struct {
	t    testing.TB
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

// authorityLifetime is the time before and after now for which authorities are valid. It is long, so that a test
// can use certificates that ended or begin some months from now.
const authorityLifetime = 365 * 24 * time.Hour

func newAuthority(t testing.TB, name string) *Authority {
	t.Helper()
	a := &Authority{t: t, key: newKey(t)}
	a.cert = sign(t, authorityTemplate(name), nil, a.key, a.key)
	return a
}

func authorityTemplate(name string) *x509.Certificate {
	return &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name},
		NotBefore: time.Now().Add(-authorityLifetime), NotAfter: time.Now().Add(authorityLifetime),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
}

// sign returns a certificate for key. Without an issuer it is self-signed.
func sign(t testing.TB, template, issuer *x509.Certificate, key, issuerKey *ecdsa.PrivateKey) *x509.Certificate {
	t.Helper()
	if issuer == nil {
		issuer = template
	}
	der, err := x509.CreateCertificate(rand.Reader, template, issuer, &key.PublicKey, issuerKey)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return cert
}

func newKey(t testing.TB) *ecdsa.PrivateKey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// CA returns the authority that guards of this network trust.
func (n *Network) CA() *Authority { return n.ca }

// UntrustedCA returns a new authority that they do not trust.
func (n *Network) UntrustedCA() *Authority {
	n.t.Helper()
	return newAuthority(n.t, "untrusted CA")
}

// Certificate returns the authority's own certificate.
func (a *Authority) Certificate() *x509.Certificate { return a.cert }

// Intermediate returns an authority that this one has signed. change, which may be nil, edits its certificate
// beforehand.
func (a *Authority) Intermediate(change func(*x509.Certificate)) *Authority {
	a.t.Helper()
	template := authorityTemplate("fakenet intermediate")
	if change != nil {
		change(template)
	}
	child := &Authority{t: a.t, key: newKey(a.t)}
	child.cert = sign(a.t, template, a.cert, child.key, a.key)
	return child
}

// Issue returns a server configuration with a certificate made from the template, followed by the certificates
// in chain, and the certificate itself. Missing members of the template are filled in.
func (a *Authority) Issue(template *x509.Certificate, chain ...*x509.Certificate) (*tls.Config, *x509.Certificate) {
	a.t.Helper()
	key := newKey(a.t)
	return serverConfig(key, sign(a.t, completed(template), a.cert, key, a.key), chain)
}

// SelfSigned is like Issue for a certificate that no authority has signed.
func (n *Network) SelfSigned(template *x509.Certificate) (*tls.Config, *x509.Certificate) {
	n.t.Helper()
	key := newKey(n.t)
	return serverConfig(key, sign(n.t, completed(template), nil, key, key), nil)
}

func completed(template *x509.Certificate) *x509.Certificate {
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
	return &c
}

func serverConfig(key *ecdsa.PrivateKey, leaf *x509.Certificate, chain []*x509.Certificate) (*tls.Config, *x509.Certificate) {
	sent := [][]byte{leaf.Raw}
	for _, c := range chain {
		sent = append(sent, c.Raw)
	}
	return &tls.Config{Certificates: []tls.Certificate{{Certificate: sent, PrivateKey: key}}}, leaf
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
	return n.ca.Issue(template)
}

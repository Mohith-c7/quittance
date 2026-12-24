package netguard

import (
	"crypto/sha256"
	"crypto/x509"
	"errors"
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/crypto/x509roots/fallback/bundle"
)

// systemRoots builds a pool of our own. With the system pool, Go hands verification to Windows, which
// downloads missing intermediates from the URLs in the certificate: a target could make this machine send a
// request to any address, past netguard.
//
// The ROOT store alone is not enough. Windows adds many public roots only when a chain first needs one, so
// the store lacks authorities that Windows trusts. The Mozilla list fills that gap. The store adds what the
// operator installed, and its Disallowed counterpart takes away what the operator or Microsoft distrusts.
func systemRoots() (*x509.CertPool, error) {
	installed, err := readStore("ROOT")
	if err != nil {
		return nil, err
	}
	if len(installed) == 0 {
		return nil, errors.New("the Windows root store has no usable certificate")
	}
	disallowed, err := readStore("Disallowed")
	if err != nil {
		return nil, err
	}
	return buildRoots(installed, disallowed)
}

func buildRoots(installed, disallowed []*x509.Certificate) (*x509.CertPool, error) {
	pool, skip := x509.NewCertPool(), map[[sha256.Size]byte]bool{}
	for _, c := range disallowed {
		skip[sha256.Sum256(c.Raw)] = true
	}
	// First, because the pool keeps the first entry of a certificate and these may carry constraints.
	for root := range bundle.Roots() {
		c, err := x509.ParseCertificate(root.Certificate)
		if err != nil {
			return nil, fmt.Errorf("parse the bundled root certificates: %w", err)
		}
		switch {
		case skip[sha256.Sum256(c.Raw)]:
		case root.Constraint != nil:
			pool.AddCertWithConstraint(c, root.Constraint)
		default:
			pool.AddCert(c)
		}
	}
	for _, c := range installed {
		if !skip[sha256.Sum256(c.Raw)] {
			pool.AddCert(c)
		}
	}
	return pool, nil
}

// readStore returns the certificates of a system store that Go can parse.
func readStore(store string) ([]*x509.Certificate, error) {
	name, err := syscall.UTF16PtrFromString(store)
	if err != nil {
		return nil, err
	}
	handle, err := syscall.CertOpenSystemStore(0, name)
	if err != nil {
		return nil, fmt.Errorf("open the Windows certificate store %s: %w", store, err)
	}
	defer func() { _ = syscall.CertCloseStore(handle, 0) }() // Nothing was written to it.

	var out []*x509.Certificate
	var cert *syscall.CertContext
	for {
		// Each call frees the previous context. At the end of the store it returns an error.
		cert, err = syscall.CertEnumCertificatesInStore(handle, cert)
		if err != nil || cert == nil {
			return out, nil
		}
		// The buffer belongs to the context, so ParseCertificate gets a copy.
		der := append([]byte(nil), unsafe.Slice(cert.EncodedCert, cert.Length)...)
		if c, err := x509.ParseCertificate(der); err == nil {
			out = append(out, c)
		}
	}
}

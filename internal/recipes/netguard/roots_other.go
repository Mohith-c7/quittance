//go:build !windows

package netguard

import (
	"crypto/x509"
	"errors"
)

func systemRoots() (*x509.CertPool, error) {
	pool, err := x509.SystemCertPool()
	if err != nil {
		return nil, err
	}
	if pool.Equal(x509.NewCertPool()) {
		return nil, errors.New("no root certificates are installed on this machine")
	}
	return pool, nil
}

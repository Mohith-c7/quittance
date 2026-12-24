package netguard

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/netip"
	"time"
)

// ObserveTLS connects to target, completes one handshake with serverName as SNI, and closes the connection
// without sending application data. A certificate that is not valid does not end the handshake. The errors are a
// *DialError if there was no connection and a *TLSError if the handshake did not complete.
//
// The VerifiedChains of the state are judged by the time of this machine; VerifyChainAt is for any other.
func (g *Guard) ObserveTLS(ctx context.Context, target netip.AddrPort, serverName string, connect, handshakeLimit time.Duration) (tls.ConnectionState, error) {
	if connect <= 0 || handshakeLimit <= 0 {
		return tls.ConnectionState{}, errors.New("netguard: every limit must be positive")
	}
	dialCtx, cancel := context.WithTimeout(ctx, connect)
	defer cancel()
	conn, err := g.DialTCP(dialCtx, target)
	if err != nil {
		return tls.ConnectionState{}, err
	}
	tlsConn, state, err := handshake(ctx, conn, serverName, g.roots, handshakeLimit, ObserveCertificate)
	if err != nil {
		_ = conn.Close() // The handshake error is the one that matters.
		return tls.ConnectionState{}, err
	}
	_ = tlsConn.Close() // The handshake was the observation.
	return *state, nil
}

// VerifyChainAt reports whether the first certificate leads to one of the guard's roots at the given time, with
// the others as intermediates, for server authentication and whatever its names are. It sends nothing. If
// several roots are possible, it returns the one with the lowest SHA-256.
func (g *Guard) VerifyChainAt(certs []*x509.Certificate, at time.Time) (root *x509.Certificate, ok bool) {
	if at.IsZero() {
		return nil, false // Go would take it for "now".
	}
	var lowest [sha256.Size]byte
	for _, chain := range verifyChain(certs, "", g.roots, at) {
		last := chain[len(chain)-1]
		if sum := sha256.Sum256(last.Raw); root == nil || bytes.Compare(sum[:], lowest[:]) < 0 {
			root, lowest = last, sum
		}
	}
	return root, root != nil
}

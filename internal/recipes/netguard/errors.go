package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"syscall"
)

// DialFailure is why a connection could not be opened.
type DialFailure int

const (
	DialOther       DialFailure = iota // a local error, or one with no meaning for the destination
	DialRefused                        // the destination refused the connection
	DialTimeout                        // no answer in time
	DialUnreachable                    // no route to the network or host
	DialDenied                         // the policy does not permit the destination
	DialNoFamily                       // this machine has no usable route for the address family
)

func (f DialFailure) String() string {
	switch f {
	case DialRefused:
		return "refused"
	case DialTimeout:
		return "timeout"
	case DialUnreachable:
		return "unreachable"
	case DialDenied:
		return "denied"
	case DialNoFamily:
		return "address family unavailable"
	}
	return "failed"
}

// DialError is returned when a connection could not be opened.
type DialError struct {
	Addr    netip.AddrPort
	Failure DialFailure
	Err     error
}

func (e *DialError) Error() string {
	return fmt.Sprintf("netguard: connect to %s: %s: %v", e.Addr, e.Failure, e.Err)
}

func (e *DialError) Unwrap() error { return e.Err }

func classifyDial(err error) DialFailure {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		switch {
		case slices.Contains(refusedErrnos, errno):
			return DialRefused
		case slices.Contains(unreachableErrnos, errno):
			return DialUnreachable
		case slices.Contains(timeoutErrnos, errno):
			return DialTimeout
		}
	}
	if isTimeout(err) {
		return DialTimeout
	}
	return DialOther
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout())
}

// The errors below replace those of net/http and crypto/tls, which quote what the peer sent (a malformed
// status line, a Location header, names in a certificate). What a target sends must not reach a log.
var (
	// ErrResponseTooLarge ends a body that is longer than a limit, before or after decompression.
	ErrResponseTooLarge = errors.New("netguard: the response exceeds the size limit")
	// ErrResponseTimeout means that the peer accepted the connection but did not answer in time.
	ErrResponseTimeout = errors.New("netguard: timed out waiting for the response")
	// ErrMalformedResponse covers everything else that is wrong with a response.
	ErrMalformedResponse = errors.New("netguard: malformed or incomplete response")
)

// TLSError is a failed TLS handshake.
type TLSError struct{ Reason string }

func (e *TLSError) Error() string { return "netguard: TLS handshake failed: " + e.Reason }

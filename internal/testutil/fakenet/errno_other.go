//go:build !windows

package fakenet

import "syscall"

const (
	errRefused            = syscall.ECONNREFUSED
	errNetworkUnreachable = syscall.ENETUNREACH
)

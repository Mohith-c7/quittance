package fakenet

import "syscall"

const (
	errRefused            = syscall.Errno(10061) // WSAECONNREFUSED
	errNetworkUnreachable = syscall.Errno(10051) // WSAENETUNREACH
)

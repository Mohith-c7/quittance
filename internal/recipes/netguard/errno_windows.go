package netguard

import "syscall"

// Windows reports Winsock codes. The constants of the same name without WSA in package syscall are
// placeholders that the operating system never returns, and most Winsock codes are not declared there.
var (
	refusedErrnos     = []syscall.Errno{10061}        // WSAECONNREFUSED
	unreachableErrnos = []syscall.Errno{10051, 10065} // WSAENETUNREACH, WSAEHOSTUNREACH
	timeoutErrnos     = []syscall.Errno{10060}        // WSAETIMEDOUT
	noFamilyErrnos    = []syscall.Errno{10049, 10047} // WSAEADDRNOTAVAIL, WSAEAFNOSUPPORT
)

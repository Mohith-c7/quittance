//go:build !windows

package netguard

import "syscall"

var (
	refusedErrnos     = []syscall.Errno{syscall.ECONNREFUSED}
	unreachableErrnos = []syscall.Errno{syscall.ENETUNREACH, syscall.EHOSTUNREACH}
	timeoutErrnos     = []syscall.Errno{syscall.ETIMEDOUT}
	// Containers without IPv6 often have the family but no address in it.
	noFamilyErrnos = []syscall.Errno{syscall.EADDRNOTAVAIL, syscall.EAFNOSUPPORT}
)

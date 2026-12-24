// Package store is a fixture: the database driver may dial.
package store

import "net"

var _ net.Dialer

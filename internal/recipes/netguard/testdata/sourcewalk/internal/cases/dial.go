// Package cases is a fixture: every network call here must be reported by the source walk.
package cases

import (
	"net"
	"net/http"
)

func leak() {
	_, _ = net.Dial("tcp", "example.com:80")
	_, _ = http.Get("http://example.com")
	_ = http.Client{}
}

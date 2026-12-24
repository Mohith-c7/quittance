package recipes

import (
	"net/netip"
	"testing"
)

// A load balancer with 8 addresses of each family is checked completely, and a long list of one family does
// not hide the other.
func TestSelectAddresses(t *testing.T) {
	list := func(v4, v6 int) (out []netip.Addr) {
		for i := range v4 {
			out = append(out, netip.AddrFrom4([4]byte{8, 8, 8, byte(i + 1)}))
		}
		for i := range v6 {
			out = append(out, netip.AddrFrom16([16]byte{0x26, 0x06, 15: byte(i + 1)}))
		}
		return out
	}
	for _, tt := range []struct{ v4, v6, want4, want6 int }{
		{0, 0, 0, 0}, {8, 8, 8, 8}, {16, 0, 16, 0}, {17, 0, 16, 0}, {40, 3, 13, 3}, {3, 40, 3, 13}, {40, 40, 8, 8},
	} {
		got4, got6 := 0, 0
		for _, a := range selectAddresses(list(tt.v4, tt.v6)) {
			if a.Is4() {
				got4++
			} else {
				got6++
			}
		}
		if got4 != tt.want4 || got6 != tt.want6 {
			t.Errorf("%d and %d addresses: %d and %d are checked, want %d and %d", tt.v4, tt.v6, got4, got6, tt.want4, tt.want6)
		}
	}
}

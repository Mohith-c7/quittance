package netguard

import (
	"encoding/csv"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func lastAddr(p netip.Prefix) netip.Addr {
	b := p.Masked().Addr().AsSlice()
	for i := p.Bits(); i < len(b)*8; i++ {
		b[i/8] |= 1 << (7 - i%8)
	}
	addr, _ := netip.AddrFromSlice(b)
	return addr
}

// middleAddr sets the first bit after the prefix.
func middleAddr(p netip.Prefix) netip.Addr {
	b := p.Masked().Addr().AsSlice()
	if i := p.Bits(); i < len(b)*8 {
		b[i/8] |= 1 << (7 - i%8)
	}
	addr, _ := netip.AddrFromSlice(b)
	return addr
}

func isDenied(p Policy, addr netip.Addr) bool {
	_, err := p.checkAddr(addr)
	return err != nil
}

var mapped = netip.MustParsePrefix("::ffff:0:0/96")

func TestDenyTableRefusesFirstMiddleAndLastAddress(t *testing.T) {
	for _, d := range denyTable {
		for _, addr := range []netip.Addr{d.prefix.Addr(), middleAddr(d.prefix), lastAddr(d.prefix)} {
			if d.prefix == mapped {
				// Judged as IPv4 after Unmap. The table row is for an address that survives it.
				if _, denied := deniedReason(addr); !denied {
					t.Errorf("%s: %s is not in the table", d.prefix, addr)
				}
				continue
			}
			if !isDenied(Strict(), addr) {
				t.Errorf("%s: %s is allowed", d.prefix, addr)
			}
			if _, err := Strict().check(netip.AddrPortFrom(addr, 443)); err == nil {
				t.Errorf("%s: a connection to %s is allowed", d.prefix, addr)
			}
		}
	}
}

func TestPublicNeighboursAreAllowed(t *testing.T) {
	for _, s := range []string{
		"1.0.0.0", "9.255.255.255", "11.0.0.0", "172.15.255.255", "172.32.0.0", "192.167.255.255", "192.169.0.0",
		"100.63.255.255", "100.128.0.0", "126.255.255.255", "128.0.0.0", "169.253.255.255", "169.255.0.0",
		"191.255.255.255", "192.0.1.0", "192.0.1.255", "192.0.3.0", "198.51.99.255", "198.51.101.0", "203.0.112.255",
		"203.0.114.0", "192.31.195.255", "192.31.197.0", "192.175.47.255", "192.175.49.0", "192.52.192.255",
		"192.52.194.0", "192.88.98.255", "192.88.100.0", "198.17.255.255", "198.20.0.0", "223.255.255.255",
		"168.63.129.15", "168.63.129.17",
		"2000::", "2001:200::", "2001:db7:ffff:ffff:ffff:ffff:ffff:ffff", "2001:db9::", "2003::",
		"2001:ffff:ffff:ffff:ffff:ffff:ffff:ffff", "2620:4f:7fff:ffff:ffff:ffff:ffff:ffff", "2620:4f:8001::",
		"3ffe:ffff:ffff:ffff:ffff:ffff:ffff:ffff", "3fff:1000::", "3fff:ffff:ffff:ffff:ffff:ffff:ffff:ffff",
		"2606:4700:4700::1111",
	} {
		addr := netip.MustParseAddr(s)
		if isDenied(Strict(), addr) {
			t.Errorf("%s is denied", s)
		}
		if _, err := Strict().check(netip.AddrPortFrom(addr, 1)); err != nil {
			t.Errorf("%s: %v", s, err)
		}
	}
}

func TestAddressesThatNoRegistryLists(t *testing.T) {
	for _, s := range []string{
		"::127.0.0.1", "::a9fe:a9fe", "::ffff:0:127.0.0.1", "fec0::1", "fe00::1", "4000::1", "8000::1", "1fff::1",
		"fd00:ec2::254", "169.254.169.254", "255.255.255.255", "2002:7f00:1::", "64:ff9b::7f00:1", "2001::1",
	} {
		if !isDenied(Strict(), netip.MustParseAddr(s)) {
			t.Errorf("%s is allowed", s)
		}
	}
}

func TestMappedAddressesAreJudgedAsIPv4(t *testing.T) {
	for _, d := range denyTable {
		if !d.prefix.Addr().Is4() {
			continue
		}
		for _, addr := range []netip.Addr{d.prefix.Addr(), middleAddr(d.prefix), lastAddr(d.prefix)} {
			if m := netip.AddrFrom16(addr.As16()); !m.Is4In6() || !isDenied(Strict(), m) {
				t.Errorf("%s is allowed", m)
			}
		}
	}
	got, err := Strict().check(netip.MustParseAddrPort("[::ffff:8.8.8.8]:53"))
	if err != nil || got != netip.MustParseAddrPort("8.8.8.8:53") {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestInvalidAddressesAreRefused(t *testing.T) {
	for _, addr := range []netip.Addr{{}, netip.MustParseAddr("2606:4700::1").WithZone("eth0"), netip.MustParseAddr("fe80::1%1")} {
		if !isDenied(Strict(), addr) || !isDenied(Development(), addr) {
			t.Errorf("%q is allowed", addr)
		}
	}
	if _, err := Strict().check(netip.MustParseAddrPort("8.8.8.8:0")); err == nil {
		t.Error("port 0 is allowed")
	}
}

// The registries are the authority: whatever they list has to be denied.
func TestEveryRegistryPrefixIsDenied(t *testing.T) {
	prefix := regexp.MustCompile(`[0-9a-fA-F:.]+/\d+`)
	for _, family := range []struct {
		pattern string
		atLeast int
	}{{"testdata/iana-ipv4-special-registry-*.csv", 25}, {"testdata/iana-ipv6-special-registry-*.csv", 25}} {
		files, err := filepath.Glob(family.pattern)
		if err != nil || len(files) == 0 {
			t.Fatalf("%s: %v, %v", family.pattern, files, err)
		}
		for _, file := range files {
			f, err := os.Open(file)
			if err != nil {
				t.Fatal(err)
			}
			rows, err := csv.NewReader(f).ReadAll()
			_ = f.Close()
			if err != nil || rows[0][0] != "Address Block" {
				t.Fatalf("%s: %v, %v", file, rows, err)
			}
			count := 0
			for _, row := range rows[1:] {
				blocks := prefix.FindAllString(row[0], -1)
				if len(blocks) == 0 {
					t.Errorf("%s: no prefix in %q", file, row[0])
				}
				for _, block := range blocks {
					count++
					p := netip.MustParsePrefix(block)
					// The whole block must lie in one row, not only the addresses that a test samples.
					if !slices.ContainsFunc(denyTable, func(d deniedPrefix) bool {
						return d.prefix.Bits() <= p.Bits() && d.prefix.Contains(p.Addr())
					}) {
						t.Errorf("%s: %s (%s) is not in the deny table", file, p, row[1])
					}
				}
			}
			if count < family.atLeast {
				t.Errorf("%s: only %d prefixes", file, count)
			}
		}
	}
}

func TestDenyTableMatchesTheSpecification(t *testing.T) {
	doc, err := os.ReadFile("../../../docs/architecture/netguard.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, _ := strings.Cut(string(doc), "\n## 2. ")
	section, _, _ = strings.Cut(section, "\n## 3. ")
	var specified, coded []string
	for line := range strings.Lines(section) {
		if strings.HasPrefix(line, "| `") {
			for _, m := range regexp.MustCompile("`([^`]+/\\d+)`").FindAllStringSubmatch(strings.Split(line, "|")[1], -1) {
				specified = append(specified, netip.MustParsePrefix(m[1]).String())
			}
		}
	}
	for _, d := range denyTable {
		if d.prefix != d.prefix.Masked() {
			t.Errorf("%s has host bits", d.prefix)
		}
		coded = append(coded, d.prefix.String())
	}
	slices.Sort(specified)
	slices.Sort(coded)
	if !slices.Equal(specified, coded) {
		t.Errorf("netguard.md: %v\ncode:        %v", specified, coded)
	}
}

func TestPolicies(t *testing.T) {
	connector := Connector(
		AllowedNet{Prefix: netip.MustParsePrefix("10.1.0.0/16")},
		AllowedNet{Prefix: netip.MustParsePrefix("10.2.0.0/16"), Port: 8443},
		AllowedNet{Prefix: netip.MustParsePrefix("8.8.4.0/24"), Port: 8443},
	)
	exact := AllowForTest(Strict(), netip.MustParseAddrPort("127.0.0.1:4000"))
	tests := []struct {
		name   string
		policy Policy
		dst    string
		want   bool
	}{
		{"the zero value is strict", Policy{}, "127.0.0.1:80", false},
		{"strict, any port", Strict(), "8.8.8.8:1", true},

		{"development loopback", Development(), "127.0.0.1:80", true},
		{"development loopback, IPv6", Development(), "[::1]:80", true},
		{"development private", Development(), "192.168.1.1:80", true},
		{"development unique local", Development(), "[fd12::1]:80", true},
		{"development public", Development(), "8.8.8.8:80", true},
		{"development metadata", Development(), "169.254.169.254:80", false},
		{"development metadata, IPv6", Development(), "[fd00:ec2::254]:80", false},
		{"development shared address space", Development(), "100.100.100.200:80", false},
		{"development multicast", Development(), "224.0.0.1:80", false},

		{"connector public", connector, "8.8.8.8:443", true},
		{"connector public, other port", connector, "8.8.8.8:8443", false},
		{"connector public, port named by the operator", connector, "8.8.4.4:8443", true},
		{"connector public in an entry, default port", connector, "8.8.4.4:443", true},
		{"connector entry", connector, "10.1.2.3:443", true},
		{"connector entry, mapped", connector, "[::ffff:10.1.2.3]:443", true},
		{"connector entry, other port", connector, "10.1.2.3:8443", false},
		{"connector entry with a port", connector, "10.2.2.3:8443", true},
		{"connector entry with a port, default port", connector, "10.2.2.3:443", false},
		{"connector outside the entries", connector, "10.3.0.1:443", false},
		{"connector without entries", Connector(), "127.0.0.1:443", false},

		{"exact", exact, "127.0.0.1:4000", true},
		{"exact, other port", exact, "127.0.0.1:4001", false},
		{"exact, other address", exact, "127.0.0.2:4000", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := tt.policy.check(netip.MustParseAddrPort(tt.dst))
			if (err == nil) != tt.want {
				t.Errorf("err = %v, want allowed = %v", err, tt.want)
			}
			var denied *DeniedError
			if err != nil && !errors.As(err, &denied) {
				t.Errorf("err = %T", err)
			}
		})
	}
	for _, p := range []Policy{{}, Strict(), Connector(), exact} {
		if p.Relaxed() {
			t.Errorf("%+v is relaxed", p)
		}
	}
	if !Development().Relaxed() {
		t.Error("development is not relaxed")
	}
}

func TestValidHostname(t *testing.T) {
	long := strings.Repeat("a", 63)
	for name, want := range map[string]bool{
		"example.com": true, "a": true, "xn--bcher-kva.example": true, "_dmarc.example.com": true, "1.example.com": true,
		long + ".com": true, long + "." + long + "." + long + "." + long[:61]: true,
		"": false, ".": false, "example.com.": false, "Example.com": false, "a..b": false, "-a.com": false, "a-.com": false,
		"b\u00fccher.example": false, "a b.com": false, "a/b": false, "a:80": false, "a\x00.com": false, long + "a.com": false,
		long + "." + long + "." + long + "." + long[:62]: false,
		// Other software takes these for 127.0.0.1.
		"127.1": false, "2130706433": false, "0177.0.0.1": false, "0x7f.0.0.1": false, "0x7f000001": false, "127.0.0.0x1": false,
	} {
		if got := ValidHostname(name); got != want {
			t.Errorf("%q: %v, want %v", name, got, want)
		}
	}
}

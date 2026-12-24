package config

import (
	"net/netip"
	"slices"
	"strings"
	"testing"
)

func TestLoadChecks(t *testing.T) {
	got, err := LoadChecks(env(map[string]string{
		DNSResolversVar: "1.1.1.1, 10.0.0.2:5353,2606:4700:4700::1111,[2001:4860:4860::8888]:53", VantageControlAddrVar: "control.example.net:443",
	}))
	want := []netip.AddrPort{
		netip.MustParseAddrPort("1.1.1.1:53"), netip.MustParseAddrPort("10.0.0.2:5353"),
		netip.MustParseAddrPort("[2606:4700:4700::1111]:53"), netip.MustParseAddrPort("[2001:4860:4860::8888]:53"),
	}
	if err != nil || !slices.Equal(got.DNSResolvers, want) || got.VantageControlAddr != "control.example.net:443" {
		t.Errorf("got %+v, %v", got, err)
	}
	if got, err := LoadChecks(env(map[string]string{DNSResolversVar: "1.1.1.1"})); err != nil || got.VantageControlAddr != "" {
		t.Errorf("without a control address: %+v, %v", got, err)
	}
	_, err = LoadChecks(env(map[string]string{VantageControlAddrVar: "nonsense"}))
	if err == nil || !strings.Contains(err.Error(), DNSResolversVar+" is required") || !strings.Contains(err.Error(), VantageControlAddrVar) {
		t.Errorf("not every problem is reported: %v", err)
	}
}

func TestDNSResolversRejects(t *testing.T) {
	for _, v := range []string{
		"", " ", ",", "1.1.1.1,", "dns.example.com", "dns.example.com:53", "1.1.1.1:0", "1.1.1.1:65536", "1.1.1.1:dns", "127.1",
		"0.0.0.0", "::", "224.0.0.1", "fe80::1%eth0", "1.1.1.1,1.1.1.1:53", "1.1.1.1 8.8.8.8", "1.1.1.1,1.1.1.2,1.1.1.3,1.1.1.4,1.1.1.5",
	} {
		if got, err := loadDNSResolvers(env(map[string]string{DNSResolversVar: v})); err == nil || !strings.Contains(err.Error(), DNSResolversVar) {
			t.Errorf("%q: %v, %v", v, got, err)
		}
	}
}

func TestVantageControlAddr(t *testing.T) {
	for v, ok := range map[string]bool{
		"": true, "control.example.net:443": true, "8.8.8.8:53": true, "[2606:4700:4700::1111]:443": true,
		"control.example.net": false, ":443": false, "a:0": false, "a:65536": false, "a:https": false, " a:443": false, "https://a:443": false,
	} {
		if _, err := loadVantageControlAddr(env(map[string]string{VantageControlAddrVar: v})); (err == nil) != ok {
			t.Errorf("%q: %v, want valid = %v", v, err, ok)
		}
	}
}

func TestConnectorAllowedCIDRs(t *testing.T) {
	got, err := LoadConnectorAllowedCIDRs(env(map[string]string{ConnectorAllowedCIDRsVar: "10.1.0.0/16, 192.168.1.5/32:8443,fd12:3456::/48,fd12:3456::/48:8443"}))
	want := []AllowedCIDR{
		{netip.MustParsePrefix("10.1.0.0/16"), 0}, {netip.MustParsePrefix("192.168.1.5/32"), 8443},
		{netip.MustParsePrefix("fd12:3456::/48"), 0}, {netip.MustParsePrefix("fd12:3456::/48"), 8443},
	}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("got %v, %v", got, err)
	}
	if got, err := LoadConnectorAllowedCIDRs(env(nil)); err != nil || len(got) != 0 {
		t.Errorf("default: %v, %v", got, err)
	}
	for _, v := range []string{
		",", "10.1.0.0", "10.1.0.0/33", "10.1.2.3/16", "0.0.0.0/0", "::/0", "::ffff:10.0.0.0/104", "10.1.0.0/16:0", "10.1.0.0/16:65536",
		"10.1.0.0/16:", "10.1.0.0/16:https", "fe80::%eth0/64", "10.1.0.0/16,10.1.0.0/16", "10.1/16", "intranet",
	} {
		if got, err := LoadConnectorAllowedCIDRs(env(map[string]string{ConnectorAllowedCIDRsVar: v})); err == nil || !strings.Contains(err.Error(), ConnectorAllowedCIDRsVar) {
			t.Errorf("%q: %v, %v", v, got, err)
		}
	}
}

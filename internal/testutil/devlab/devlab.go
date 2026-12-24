// Package devlab lets a developer go through the whole closure loop on one machine. It has a name server for one domain that
// does not exist on the internet, and a guard with which the vantage point inside `quittance dev` reaches that name server and
// whatever the developer runs on this machine.
//
// The records are in a file that the developer edits, as the owner of a real domain edits a zone. Nothing answers for the
// developer: a proof needs the record in the file, and a target is open only while a program listens.
//
// The guard has the policy Development, so everything observed through it is marked `netguard: relaxed`, on the ledger and in
// every pack. Only tests and `quittance dev`, behind the build tag, may import this package. The production binary has none of it.
package devlab

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"

	"github.com/miekg/dns"

	"github.com/Mohith-c7/quittance/internal/recipes/netguard"
)

// maxZoneBytes is far more than anybody writes by hand.
const maxZoneBytes = 1 << 20

// Lab is a running name server.
type Lab struct {
	origin   string // Fully qualified, in lower case.
	zoneFile string
	addr     netip.AddrPort
	logger   *slog.Logger
	servers  []*dns.Server
	stopped  chan error
}

// Start starts the name server for domain on a free port of 127.0.0.1. It creates the zone file if there is none.
func Start(domain, zoneFile string, logger *slog.Logger) (*Lab, error) {
	name, err := netguard.NormaliseHostname(domain)
	if err != nil {
		return nil, fmt.Errorf("the domain of the lab: %w", err)
	}
	l := &Lab{origin: dns.Fqdn(name), zoneFile: zoneFile, logger: logger, stopped: make(chan error, 2)}
	if err := l.createZone(); err != nil {
		return nil, err
	}
	if _, err := l.records(); err != nil {
		return nil, err
	}
	udp, tcp, err := listen()
	if err != nil {
		return nil, err
	}
	l.addr = netip.MustParseAddrPort(udp.LocalAddr().String())
	for _, srv := range []*dns.Server{{PacketConn: udp}, {Listener: tcp}} {
		srv.Handler = dns.HandlerFunc(l.serve)
		started := make(chan struct{})
		srv.NotifyStartedFunc = func() { close(started) }
		failed := make(chan error, 1)
		go func() {
			err := srv.ActivateAndServe()
			failed <- err
			l.stopped <- err
		}()
		select {
		case <-started:
			l.servers = append(l.servers, srv)
		case err := <-failed:
			return nil, errors.Join(fmt.Errorf("start the name server: %w", err), udp.Close(), tcp.Close(), l.Stop())
		}
	}
	return l, nil
}

// listen finds a port that is free for UDP and for TCP. The operating system gives out ports for one of them only.
func listen() (net.PacketConn, net.Listener, error) {
	for attempt := 1; ; attempt++ {
		addr := netip.AddrPortFrom(netip.AddrFrom4([4]byte{127, 0, 0, 1}), uint16(20000+rand.IntN(12000))).String()
		udp, err := net.ListenPacket("udp", addr)
		if err == nil {
			var tcp net.Listener
			if tcp, err = net.Listen("tcp", addr); err == nil {
				return udp, tcp, nil
			}
			err = errors.Join(err, udp.Close())
		}
		if attempt == 50 {
			return nil, nil, fmt.Errorf("start the name server: %w", err)
		}
	}
}

// Stop ends the name server.
func (l *Lab) Stop() error {
	var problems []error
	for _, srv := range l.servers {
		problems = append(problems, srv.Shutdown(), <-l.stopped)
	}
	l.servers = nil
	return errors.Join(problems...)
}

// Addr is where the name server listens. It is the resolver of the vantage point too.
func (l *Lab) Addr() netip.AddrPort { return l.addr }

// Guard returns the guard for the vantage point. It asks only the name server of the lab, which refuses every name outside the
// domain, so nothing else can be checked.
func (l *Lab) Guard() (*netguard.Guard, error) {
	resolver, err := netguard.NewResolver([]netip.AddrPort{l.addr})
	if err != nil {
		return nil, err
	}
	guard, err := netguard.New(netguard.Development(), resolver)
	if err != nil {
		return nil, err
	}
	// Port 53 needs privileges on some systems and is taken on others.
	return guard.WithHooksForTest(netguard.HooksForTest{NameServerPort: l.addr.Port()}), nil
}

const newZone = `; The zone of the name server inside "quittance dev". It is read again for every question, so a change holds at once.
; Publish the record that a domain asks for by adding a line such as
;
;   _quittance-challenge  TXT  "quittance-challenge=..."
;
; Every other name below the domain is this machine.
$ORIGIN %s
$TTL 1
@    NS  ns1
ns1  A   127.0.0.1
*    A   127.0.0.1
`

func (l *Lab) createZone() error {
	if err := os.MkdirAll(filepath.Dir(l.zoneFile), 0o700); err != nil {
		return fmt.Errorf("create the zone file: %w", err)
	}
	f, err := os.OpenFile(l.zoneFile, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("create the zone file: %w", err)
	}
	_, err = fmt.Fprintf(f, newZone, l.origin)
	if err := errors.Join(err, f.Close()); err != nil {
		return fmt.Errorf("create the zone file: %w", err)
	}
	return nil
}

func (l *Lab) records() ([]dns.RR, error) {
	content, err := os.ReadFile(l.zoneFile)
	if err != nil {
		return nil, fmt.Errorf("read the zone: %w", err)
	}
	if len(content) > maxZoneBytes {
		return nil, fmt.Errorf("read the zone: %s is larger than %d bytes", l.zoneFile, maxZoneBytes)
	}
	var records []dns.RR
	p := dns.NewZoneParser(bytes.NewReader(content), l.origin, l.zoneFile) // It refuses $INCLUDE.
	for rr, ok := p.Next(); ok; rr, ok = p.Next() {
		if !dns.IsSubDomain(l.origin, rr.Header().Name) {
			return nil, fmt.Errorf("read the zone: %s is not below %s", rr.Header().Name, l.origin)
		}
		records = append(records, rr)
	}
	if err := p.Err(); err != nil {
		return nil, fmt.Errorf("read the zone: %w", err)
	}
	return records, nil
}

// answer returns the records for a question. exists is false if there is no such name.
func answer(records []dns.RR, name string, qtype uint16) (found []dns.RR, exists bool) {
	has := func(name string) bool {
		for _, rr := range records {
			if dns.IsSubDomain(name, strings.ToLower(rr.Header().Name)) { // A name exists if one below it does.
				return true
			}
		}
		return false
	}
	owner := name
	for !has(owner) {
		// The wildcard below the closest name that exists, as in RFC 4592.
		_, parent, _ := strings.Cut(strings.TrimPrefix(owner, "*."), ".")
		if parent == "" {
			return nil, false
		}
		if has(parent) {
			if owner = "*." + parent; !has(owner) {
				return nil, false
			}
			break
		}
		owner = parent
	}
	for _, rr := range records {
		if strings.EqualFold(rr.Header().Name, owner) && rr.Header().Rrtype == qtype {
			rr = dns.Copy(rr)
			rr.Header().Name = name
			found = append(found, rr)
		}
	}
	return found, true
}

func (l *Lab) serve(w dns.ResponseWriter, req *dns.Msg) {
	resp := new(dns.Msg)
	resp.SetReply(req)
	switch {
	case len(req.Question) != 1:
		resp.Rcode = dns.RcodeFormatError
	case !dns.IsSubDomain(l.origin, strings.ToLower(req.Question[0].Name)):
		resp.Rcode = dns.RcodeRefused
	default:
		// It is the resolver and the authority at once.
		resp.Authoritative, resp.RecursionAvailable = true, true
		records, err := l.records()
		if err != nil {
			l.logger.Error("the name server of the lab cannot answer", "error", err.Error())
			resp.Authoritative, resp.Rcode = false, dns.RcodeServerFailure
			break
		}
		var exists bool
		if resp.Answer, exists = answer(records, strings.ToLower(req.Question[0].Name), req.Question[0].Qtype); !exists {
			resp.Rcode = dns.RcodeNameError
		}
	}
	if w.LocalAddr().Network() == "udp" {
		size := dns.MinMsgSize
		if opt := req.IsEdns0(); opt != nil {
			size = int(opt.UDPSize())
		}
		resp.Truncate(size)
	}
	if err := w.WriteMsg(resp); err != nil {
		l.logger.Warn("the name server of the lab could not send an answer", "error", err.Error())
	}
}

//go:build dev

package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/config"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/testutil/localpg"
	"github.com/Mohith-c7/quittance/pkg/verifier"
)

// A lab reaches this machine and its network for whoever may add findings, so nobody else may reach the lab.
func TestTheLabListensOnlyOnThisMachine(t *testing.T) {
	for addr, refused := range map[string]bool{
		":8080": true, "0.0.0.0:0": true, "[::]:0": true, "192.0.2.1:0": true, "lab.example.com:0": true,
		"127.0.0.1:0": false, "127.0.0.2:0": false, "[::1]:0": false, "localhost:0": false,
	} {
		getenv := func(name string) string {
			return map[string]string{config.ListenAddrVar: addr, labDomainVar: "not a domain"}[name]
		}
		// The next thing that a start looks at is the domain, so nothing begins either way.
		devDir := t.TempDir()
		err := runDev(t.Context(), getenv, io.Discard, devDir, devDir)
		if err == nil || !strings.Contains(err.Error(), labDomainVar) {
			t.Fatalf("%s: %v", addr, err)
		}
		if got := strings.Contains(err.Error(), "listens only on this machine"); got != refused {
			t.Errorf("%s: refused = %t, want %t: %v", addr, got, refused, err)
		}
	}
}

// The closure loop as README.md describes it for a developer: `quittance dev` with the lab, in real time, with the zone file and
// a program on this machine as the only things that the developer changes.
func TestTheLoopInTheLab(t *testing.T) {
	cacheDir, err := localpg.Dir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(cacheDir, "work"), 0o755); err != nil {
		t.Fatal(err)
	}
	devDir, err := os.MkdirTemp(filepath.Join(cacheDir, "work"), "lab-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(devDir); err != nil {
			t.Error(err)
		}
	})
	getenv := func(name string) string {
		return map[string]string{config.ListenAddrVar: "127.0.0.1:0", labDomainVar: "lab.test"}[name]
	}
	s := startCommand(t, 5*time.Minute, func(ctx context.Context, stdout io.Writer) error {
		return runDev(ctx, getenv, stdout, cacheDir, devDir)
	})
	setUpDevelopmentServer(t, s)
	a := &app{t: t, doc: loadContract(t), url: s.url, logs: s.logs, clk: clock.NewFake(time.Now())}
	admin := a.signIn(adminEmail, adminPassword)
	until := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(2 * time.Minute); !ok(); time.Sleep(200 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("not within two minutes: %s\ndomains: %s\ncases: %s\n%s", what,
					admin.do("GET", "/api/v1/domains", nil).raw, admin.do("GET", "/api/v1/cases?view=all", nil).raw, s.logs)
			}
		}
	}
	// One vantage point cannot reach the quorum of the default policy, and nobody wants to wait for an hour.
	admin.do("PUT", "/api/v1/policy", labPolicy(admin.policy())).want(200, "")

	added := admin.do("POST", "/api/v1/domains", map[string]any{"name": "lab.test"}).want(201, "")
	zone, err := os.OpenFile(filepath.Join(devDir, "lab.zone"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Fprintf(zone, "%s. TXT \"%s\"\n", strings.TrimSuffix(added.str("record.name"), "."), added.str("record.value")); err != nil {
		t.Fatal(err)
	}
	if err := zone.Close(); err != nil {
		t.Fatal(err)
	}
	domain := added.str("domain.id")
	wantBuiltInVantage(t, s) // A check before it reports would have no result.
	until("the proof", func() bool {
		if admin.domain(domain).at("domain.proof.checksAllowed") == true {
			return true
		}
		_ = admin.do("POST", "/api/v1/domains/"+domain+"/checks", nil) // Refused while one is under way or was a moment ago.
		return false
	})

	target, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := target.Addr().String()
	finding := portFinding("shop.lab.test", target.Addr().(*net.TCPAddr).Port)
	id := admin.addFinding(finding).str("case.id")
	is := func(state string) {
		t.Helper()
		until("the case to be "+state, func() bool { return admin.getCase(id).at("case.state") == state })
	}
	is("confirmed")
	if err := target.Close(); err != nil {
		t.Fatal(err)
	}
	admin.act(id, "fix-claims").want(200, "")
	is("closed_verified")
	if target, err = net.Listen("tcp", addr); err != nil {
		t.Fatal(err)
	}
	admin.addFinding(finding) // Otherwise the next check is tomorrow.
	is("confirmed")
	if err := target.Close(); err != nil {
		t.Fatal(err)
	}
	admin.act(id, "fix-claims").want(200, "")
	is("closed_verified")

	now := time.Now()
	pack := admin.downloadPack(admin.createPack(period(now.AddDate(0, 0, -1).UTC().Format(time.RFC3339), now.Add(time.Minute).UTC().Format(time.RFC3339))))
	trusted, err := evidence.ParseFingerprint(admin.ledgerKey())
	if err != nil {
		t.Fatal(err)
	}
	result, err := verifier.Verify(pack.raw, verifier.Options{TrustedKey: &trusted})
	if err != nil {
		t.Fatal(err)
	}
	// Nobody may take what was seen in the lab for a check from the internet.
	if len(result.RelaxedObservations) == 0 || len(result.Closures) != 2 {
		t.Errorf("%d relaxed observations, %d closures", len(result.RelaxedObservations), len(result.Closures))
	}
	if err := s.stop(); err != nil {
		t.Errorf("stop: %v", err)
	}
	if !strings.Contains(s.logs.String(), "the lab is on") || strings.Contains(s.logs.String(), `"level":"ERROR"`) {
		t.Errorf("log: %s", s.logs)
	}
}

// labPolicy is the policy that README.md proposes for the lab.
func labPolicy(current map[string]any) map[string]any {
	for setting, value := range map[string]int{
		"policy.quorumM": 1, "policy.quorumN": 1, "policy.closureK": 1, "policy.closureMinIntervalSeconds": 0, "quotas.minCheckSpacingSeconds": 10,
	} {
		current = changedPolicy(current, setting, value)
	}
	return current
}

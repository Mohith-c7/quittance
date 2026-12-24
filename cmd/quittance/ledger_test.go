package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/auth"
	"github.com/Mohith-c7/quittance/internal/config"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/policy"
	"github.com/Mohith-c7/quittance/internal/secrets"
	"github.com/Mohith-c7/quittance/internal/store"
	"github.com/Mohith-c7/quittance/internal/testutil"
	"github.com/Mohith-c7/quittance/pkg/verifier"
)

func (c *client) entries(query string) []map[string]any {
	c.a.t.Helper()
	return c.do("GET", "/api/v1/ledger/entries"+query, nil).want(200, "").items()
}

// ledgerKey returns the fingerprint of the current key.
func (c *client) ledgerKey() string {
	c.a.t.Helper()
	return c.do("GET", "/api/v1/ledger/keys", nil).want(200, "").items()[0]["fingerprint"].(string)
}

func (c *client) rotateLedgerKey() {
	c.a.t.Helper()
	c.do("POST", "/api/v1/ledger/keys", map[string]any{"currentFingerprint": c.ledgerKey()}).want(201, "")
}

func (c *client) policy() map[string]any {
	c.a.t.Helper()
	return c.do("GET", "/api/v1/policy", nil).want(200, "").json
}

// changedPolicy returns the body of a request that changes one setting of a policy. A nil value leaves it out.
func changedPolicy(current map[string]any, setting string, value any) map[string]any {
	body := map[string]any{"version": current["version"]}
	for _, part := range []string{"policy", "quotas"} {
		body[part] = maps.Clone(current[part].(map[string]any))
	}
	policy := body["policy"].(map[string]any)
	policy["slaDays"] = maps.Clone(policy["slaDays"].(map[string]any))
	at, names := body, strings.Split(setting, ".")
	for _, name := range names[:len(names)-1] {
		at = at[name].(map[string]any)
	}
	if last := names[len(names)-1]; value == nil {
		delete(at, last)
	} else {
		at[last] = value
	}
	return body
}

func (c *client) changePolicy(setting string, value any) *response {
	c.a.t.Helper()
	return c.do("PUT", "/api/v1/policy", changedPolicy(c.policy(), setting, value))
}

func TestEveryOrganisationStartsWithALedgerAndAPolicy(t *testing.T) {
	a, operator := newOrgApp(t)
	check := func(actor map[string]any) {
		t.Helper()
		entries := operator.entries("")
		if len(entries) != 2 || entries[1]["seq"] != 1.0 || entries[1]["event"] != "genesis" || entries[0]["event"] != "policy_set" {
			t.Fatalf("entries = %v", entries)
		}
		for _, e := range entries {
			if !reflect.DeepEqual(e["actor"], actor) {
				t.Errorf("actor = %v, want %v", e["actor"], actor)
			}
		}
		if key := operator.ledgerKey(); !strings.Contains(entries[1]["summary"].(string), key) {
			t.Errorf("the genesis entry names another key than %s: %v", key, entries[1])
		}
		p := operator.policy()
		signed := operator.do("GET", "/api/v1/ledger/entries/2", nil).want(200, "").at("statement.predicate.policy")
		if p["version"] != 2.0 || !reflect.DeepEqual(p["policy"], signed) || len(p["runningWork"].([]any)) != len(policy.RunningWork()) {
			t.Errorf("policy = %v, signed is %v", p, signed)
		}
		if got := p["policy"].(map[string]any); got["quorumM"] != 2.0 || got["quorumN"] != 3.0 || got["fourEyes"] != true {
			t.Errorf("default policy = %v", got)
		}
	}
	check(map[string]any{"type": "system", "id": "system", "authMethod": "none"})
	first := operator.ledgerKey()
	id := operator.do("GET", "/api/v1/session", nil).str("user.id")
	operator.switchTo(operator.addOrganization("second"))
	check(map[string]any{"type": "user", "id": id, "authMethod": "session"})
	if operator.ledgerKey() == first {
		t.Error("two organisations have the same key")
	}

	// Without its ledger there is no organisation.
	a.db.ExecAdmin(t, `revoke insert on policies from quittance_runtime`)
	operator.do("POST", "/api/v1/organizations", map[string]any{"name": "Third", "slug": "third"}).want(500, "internal_error")
	if got := a.db.QueryAdmin(t, `
		select concat_ws(' ', (select count(*) from organizations), (select count(*) from ledger_entries), (select count(*) from signing_keys))`); got != "2 4 2" {
		t.Errorf("organisations, entries, keys = %s", got)
	}
}

func TestReadingTheLedger(t *testing.T) {
	a, admin := newOrgApp(t)
	for i := range 4 {
		a.clk.Advance(time.Minute)
		admin.changePolicy("policy.closureK", 4+i).want(200, "")
	}
	admin.rotateLedgerKey()
	all := admin.entries("")
	if len(all) != 7 {
		t.Fatalf("%d entries", len(all))
	}
	var paged []map[string]any
	for query := "?limit=3"; query != ""; {
		r := admin.do("GET", "/api/v1/ledger/entries"+query, nil).want(200, "")
		paged = append(paged, r.items()...)
		query = ""
		if next, more := r.json["nextCursor"].(string); more {
			query = "?limit=3&cursor=" + next
		}
	}
	if !reflect.DeepEqual(paged, all) {
		t.Errorf("pages give\n%v\nwant\n%v", paged, all)
	}
	since := a.clk.Now().Format(time.RFC3339)
	for query, want := range map[string]int{
		"?kind=key-event": 2, "?kind=policy-event": 5, "?kind=case-event": 0,
		"?from=" + since: 2, "?to=" + since: 5, "?kind=policy-event&from=" + since: 1,
	} {
		if got := len(admin.entries(query)); got != want {
			t.Errorf("%s gives %d entries, want %d", query, got, want)
		}
	}
	for query, field := range map[string]string{
		"?kind=x": "kind", "?kind=": "kind", "?from=yesterday": "from", "?limit=0": "limit", "?cursor=x": "cursor", "?cursor=": "cursor",
		"?cursor=" + base64.RawURLEncoding.EncodeToString([]byte("0")): "cursor", "?art=x": "art",
		"?cursor=" + base64.RawURLEncoding.EncodeToString([]byte("9223372036854775808")): "cursor",
	} {
		if got := admin.do("GET", "/api/v1/ledger/entries"+query, nil).want(422, "validation_failed").fields(); !slices.Equal(got, []string{field}) {
			t.Errorf("%s: errors for %q", query, got)
		}
	}
	for _, seq := range []string{"0", "8", "-1", "x", "01x", "9223372036854775807", "99999999999999999999"} {
		admin.do("GET", "/api/v1/ledger/entries/"+seq, nil).want(404, "not_found")
	}

	// What the API returns is enough to check the chain and the signatures by hand.
	orgID, err := uuid.Parse(admin.do("GET", "/api/v1/session", nil).str("activeOrganization.id"))
	if err != nil {
		t.Fatal(err)
	}
	var prev evidence.Digest
	for seq := 1; seq <= 7; seq++ {
		r := admin.do("GET", fmt.Sprint("/api/v1/ledger/entries/", seq), nil).want(200, "")
		raw, err := base64.StdEncoding.DecodeString(r.str("envelope"))
		if err != nil {
			t.Fatal(err)
		}
		env, err := evidence.ParseEnvelope(raw)
		if err != nil {
			t.Fatal(err)
		}
		public, err := base64.StdEncoding.DecodeString(r.str("signingKey.publicKey"))
		if err != nil {
			t.Fatal(err)
		}
		hash := evidence.EntryHash(evidence.ID(orgID), uint64(seq), prev, evidence.DigestOf(raw))
		if r.str("envelopeDigest") != evidence.DigestOf(raw).String() || r.str("prevEntryHash") != prev.String() || r.str("entryHash") != hash.String() {
			t.Errorf("entry %d: hashes in %s", seq, r.raw)
		}
		if !env.SignedBy(ed25519.PublicKey(public)) || r.str("signingKey.fingerprint") != evidence.FormatFingerprint(evidence.Fingerprint(public)) {
			t.Errorf("entry %d is not signed by the key that the answer names", seq)
		}
		var statement any
		if err := json.Unmarshal(env.Payload(), &statement); err != nil || !reflect.DeepEqual(statement, r.at("statement")) {
			t.Errorf("entry %d: the statement differs from the payload", seq)
		}
		prev = hash
	}
}

func TestRotatingTheLedgerKey(t *testing.T) {
	a, admin := newOrgApp(t)
	admin.addMember("second@example.com", auth.Admin, "canary-second-password")
	second := a.signIn("second@example.com", "canary-second-password")
	old := admin.ledgerKey()
	for _, value := range []any{"", "x", "ed25519:", strings.Repeat("Z", 64), strings.ToUpper(old)} {
		if got := admin.do("POST", "/api/v1/ledger/keys", map[string]any{"currentFingerprint": value}).want(422, "validation_failed").fields(); !slices.Equal(got, []string{"currentFingerprint"}) {
			t.Errorf("%v: errors for %q", value, got)
		}
	}
	// Two admins, and each of them clicks several times.
	statuses := together(8, func(i int) *response {
		return []*client{admin, second}[i%2].do("POST", "/api/v1/ledger/keys", map[string]any{"currentFingerprint": old})
	})
	if count(statuses, 201) != 1 || count(statuses, 409) != 7 {
		t.Errorf("statuses = %v, want one 201 and otherwise 409", statuses)
	}
	keys := admin.do("GET", "/api/v1/ledger/keys", nil).want(200, "").items()
	if len(keys) != 2 || keys[0]["activeFromSeq"] != 4.0 || keys[0]["retiredAtSeq"] != nil || keys[1]["fingerprint"] != old || keys[1]["retiredAtSeq"] != 3.0 {
		t.Errorf("keys = %v", keys)
	}
	events := admin.do("GET", "/api/v1/audit-events?action=ledger.key_rotated", nil).want(200, "").items()
	if want := map[string]any{"seq": "3", "from": old, "to": keys[0]["fingerprint"]}; len(events) != 1 || !reflect.DeepEqual(events[0]["details"], want) {
		t.Errorf("events = %v, want details %v", events, want)
	}
	if got := a.db.QueryAdmin(t, `select count(encrypted_private_key)::text from signing_keys`); got != "1" {
		t.Errorf("%s private keys are stored", got)
	}
}

func TestCheckpoints(t *testing.T) {
	a, admin := newOrgApp(t)
	keyID, secret := admin.addKey("nightly", auth.Viewer)
	r := a.withKey(secret).do("POST", "/api/v1/ledger/checkpoints", nil).want(201, "")
	if again := admin.do("POST", "/api/v1/ledger/checkpoints", nil).want(200, ""); again.str("id") != r.str("id") {
		t.Errorf("a second request gives another checkpoint: %s", again.raw)
	}
	download := admin.do("GET", "/api/v1/ledger/checkpoints/"+r.str("id"), nil).want(200, "")
	if got := download.header.Get("Content-Disposition"); !strings.HasPrefix(got, `attachment; filename="quittance-checkpoint-`) || !strings.HasSuffix(got, `-2.json"`) {
		t.Errorf("Content-Disposition = %s", got)
	}
	stored := a.db.QueryAdmin(t, `select encode(envelope, 'hex') from ledger_checkpoints`)
	if hex.EncodeToString(download.raw) != stored {
		t.Error("the download is not byte for byte what was signed")
	}
	if admin.entries("?limit=1")[0]["entryHash"] != r.str("headHash") || r.str("signingKey") != admin.ledgerKey() {
		t.Errorf("checkpoint = %s", r.raw)
	}
	events := admin.do("GET", "/api/v1/audit-events?action=ledger.checkpoint_issued", nil).want(200, "").items()
	if want := map[string]any{"seq": "2", "checkpointId": r.str("id"), "apiKeyId": keyID}; len(events) != 1 || !reflect.DeepEqual(events[0]["details"], want) {
		t.Errorf("events = %v, want details %v", events, want)
	}
	admin.do("GET", "/api/v1/ledger/checkpoints/"+testID, nil).want(404, "not_found")
	admin.do("GET", "/api/v1/ledger/checkpoints/x", nil).want(404, "not_found")
}

func TestLedgersAreSeparate(t *testing.T) {
	_, operator, first, mallory := twoOrganisations(t)
	checkpoint := operator.do("POST", "/api/v1/ledger/checkpoints", nil).want(201, "").str("id")
	mallory.do("GET", "/api/v1/ledger/checkpoints/"+checkpoint, nil).want(404, "not_found")
	mallory.do("POST", "/api/v1/ledger/keys", map[string]any{"currentFingerprint": operator.ledgerKey()}).want(409, "ledger_key_changed")
	before := operator.do("GET", "/api/v1/ledger/entries/1", nil).want(200, "")
	mallory.changePolicy("policy.fourEyes", false).want(200, "")
	mallory.rotateLedgerKey()
	if after := operator.do("GET", "/api/v1/ledger/entries/1", nil); !bytes.Equal(after.raw, before.raw) || len(operator.entries("")) != 2 {
		t.Error("the other organisation has changed this ledger")
	}
	if operator.policy()["policy"].(map[string]any)["fourEyes"] != true {
		t.Error("the other organisation has changed this policy")
	}
	if got := mallory.do("GET", "/api/v1/ledger/entries/1", nil).str("statement.predicate.ledger.orgId"); got == first {
		t.Error("the other organisation reads this ledger")
	}
}

func TestChangingThePolicy(t *testing.T) {
	a, admin := newOrgApp(t)
	start := admin.policy()
	a.clk.Advance(time.Minute)

	// Every setting can be changed, and each change is one entry with the new policy.
	settings := map[string]any{
		"policy.quorumM": 3, "policy.closureK": 5, "policy.closureMinIntervalSeconds": 0, "policy.verificationWindowSeconds": 3600,
		"policy.recheckIntervalSeconds": 7200, "policy.proofValiditySeconds": 7776000, "policy.fourEyes": false,
		"policy.slaDays.critical": 1, "policy.slaDays.high": 2, "policy.slaDays.medium": 3, "policy.slaDays.low": 4,
		"quotas.maxHostnames": 1, "quotas.maxOpenCases": 2, "quotas.maxPendingRuns": 3, "quotas.maxRunsPerHour": 4, "quotas.minCheckSpacingSeconds": 10,
	}
	names := slices.Sorted(maps.Keys(settings))
	for i, name := range names {
		r := admin.changePolicy(name, settings[name]).want(200, "")
		want := settings[name]
		if n, ok := want.(int); ok {
			want = float64(n) // As JSON numbers are decoded.
		}
		if got := r.at(name); got != want || r.at("version") != float64(3+i) {
			t.Errorf("%s = %v in version %v", name, got, r.at("version"))
		}
		if !reflect.DeepEqual(admin.policy(), r.json) {
			t.Errorf("%s: the policy read back differs from the answer", name)
		}
		signed := admin.do("GET", fmt.Sprint("/api/v1/ledger/entries/", 3+i), nil).want(200, "")
		if signed.str("event") != "policy_set" || !reflect.DeepEqual(signed.at("statement.predicate.policy"), r.at("policy")) || signed.str("actor.type") != "user" {
			t.Errorf("%s: entry = %s", name, signed.raw)
		}
	}
	events := admin.do("GET", "/api/v1/audit-events?action=policy.changed", nil).want(200, "").items()
	if len(events) != len(settings) {
		t.Errorf("%d events for %d changes", len(events), len(settings))
	}
	// They have the same time, so look for one by its content. Quotas are not on the ledger, so the audit log has them.
	if !slices.ContainsFunc(events, func(e map[string]any) bool { return e["details"].(map[string]any)["quotas.maxHostnames"] == "500 -> 1" }) {
		t.Errorf("no event says how the quota changed: %v", events)
	}

	// The same policy again is no change.
	current := admin.policy()
	if r := admin.do("PUT", "/api/v1/policy", changedPolicy(current, "policy.closureK", 5)).want(200, ""); !reflect.DeepEqual(r.json, current) {
		t.Errorf("no change gives %s", r.raw)
	}
	// Changes that are based on what somebody else has replaced are refused.
	admin.do("PUT", "/api/v1/policy", changedPolicy(start, "policy.closureK", 7)).want(409, "policy_changed")
	if got := len(admin.entries("")); got != 2+len(settings) {
		t.Errorf("%d entries", got)
	}
	statuses := together(8, func(i int) *response {
		return admin.do("PUT", "/api/v1/policy", changedPolicy(current, "policy.closureK", 10+i))
	})
	if count(statuses, 200) != 1 || count(statuses, 409) != 7 {
		t.Errorf("statuses = %v, want one 200 and otherwise 409", statuses)
	}
}

func TestPoliciesThatAreRefused(t *testing.T) {
	_, admin := newOrgApp(t)
	current := admin.policy()
	refuse := func(body any, fields ...string) {
		t.Helper()
		if got := admin.do("PUT", "/api/v1/policy", body).want(422, "validation_failed").fields(); !slices.Equal(got, fields) {
			t.Errorf("errors for %q, want %q", got, fields)
		}
	}
	for _, quorum := range [][2]int{{1, 2}, {2, 4}, {0, 1}, {4, 3}, {1, 3}} {
		body := changedPolicy(current, "policy.quorumM", quorum[0])
		body["policy"].(map[string]any)["quorumN"] = quorum[1]
		refuse(body, "policy.quorumM")
	}
	refuse(changedPolicy(current, "policy.proofValiditySeconds", 7776001), "policy.proofValiditySeconds")
	refuse(changedPolicy(current, "quotas.maxRunsPerHour", 1_000_000), "quotas.maxRunsPerHour")
	refuse(changedPolicy(current, "version", 0), "version")
	// A member that is left out is not taken for zero or false.
	for _, name := range []string{
		"policy.quorumM", "policy.quorumN", "policy.closureK", "policy.closureMinIntervalSeconds", "policy.verificationWindowSeconds",
		"policy.recheckIntervalSeconds", "policy.proofValiditySeconds", "policy.fourEyes",
		"policy.slaDays.critical", "policy.slaDays.high", "policy.slaDays.medium", "policy.slaDays.low",
		"quotas.maxHostnames", "quotas.maxOpenCases", "quotas.maxPendingRuns", "quotas.maxRunsPerHour", "quotas.minCheckSpacingSeconds", "version",
	} {
		refuse(changedPolicy(current, name, nil), name)
	}
	for _, body := range []any{changedPolicy(current, "policy.quorumX", 1), changedPolicy(current, "policy.closureK", 1.5), changedPolicy(current, "policy.closureK", "3")} {
		admin.do("PUT", "/api/v1/policy", body).want(400, "invalid_json")
	}
	if !reflect.DeepEqual(admin.policy(), current) || len(admin.entries("")) != 2 {
		t.Error("a refused change has changed something")
	}
	// The one way to a single vantage point is to ask for it.
	body := changedPolicy(current, "policy.quorumM", 1)
	body["policy"].(map[string]any)["quorumN"] = 1
	admin.do("PUT", "/api/v1/policy", body).want(200, "")
}

// buildPack makes an evidence pack of the whole ledger from the database, with a checkpoint from the API.
func (c *client) buildPack() []byte {
	t := c.a.t
	t.Helper()
	org, err := uuid.Parse(c.do("GET", "/api/v1/session", nil).str("activeOrganization.id"))
	if err != nil {
		t.Fatal(err)
	}
	checkpoint, err := evidence.ParseEnvelope(c.checkpoint())
	if err != nil {
		t.Fatal(err)
	}
	src := evidence.PackSource{OrgID: evidence.ID(org), FromSeq: 1, Checkpoint: checkpoint}
	if err := c.a.db.Store.TenantTx(context.Background(), org, func(ctx context.Context, tx store.Tx) error {
		head, err := ledger.ReadHead(ctx, tx, org)
		if err != nil {
			return err
		}
		src.ToSeq = head.Seq
		return ledger.ReadRange(ctx, tx, org, 1, head.Seq, func(e ledger.Entry) error {
			src.Ledger = append(src.Ledger, e.Envelope)
			return nil
		})
	}); err != nil {
		t.Fatal(err)
	}
	pack, err := evidence.BuildPack(src)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := pack.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func (c *client) checkpoint() []byte {
	c.a.t.Helper()
	r := c.do("POST", "/api/v1/ledger/checkpoints", nil)
	if r.status != 201 && r.status != 200 {
		c.a.t.Fatalf("checkpoint = %d %s", r.status, r.raw)
	}
	return c.do("GET", "/api/v1/ledger/checkpoints/"+r.str("id"), nil).want(200, "").raw
}

// buildCommand builds the program that a recipient runs. quittance runs it and returns its exit code and output; file
// stores what it is to read.
func buildCommand(t *testing.T) (quittance func(env []string, args ...string) (int, string), file func(content []byte) string) {
	t.Helper()
	dir := t.TempDir()
	binary := filepath.Join(dir, "quittance")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	n := 0
	return func(env []string, args ...string) (int, string) {
			t.Helper()
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			cmd := exec.CommandContext(ctx, binary, args...)
			cmd.Env = append(cmd.Environ(), env...)
			out, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if err != nil && !errors.As(err, &exit) {
				t.Fatal(err)
			}
			return cmd.ProcessState.ExitCode(), string(out)
		}, func(content []byte) string {
			t.Helper()
			n++
			name := filepath.Join(dir, fmt.Sprintf("%d.json", n))
			if err := os.WriteFile(name, content, 0o600); err != nil {
				t.Fatal(err)
			}
			return name
		}
}

// The whole way: a ledger written through the API, a pack from the database, and the program that a recipient runs.
func TestLedgerFromTheAPIVerifiesOffline(t *testing.T) {
	quittance, file := buildCommand(t)
	a, operator := newOrgApp(t)
	verify := func(slug string, pack []byte, trusted string, lineage int, more ...string) {
		t.Helper()
		// The fingerprint comes from the command that an operator would use.
		code, out := quittance([]string{config.DatabaseURLVar + "=" + a.db.RuntimeURL}, "key", slug)
		if code != 0 || !strings.Contains(out, trusted) || strings.Count(out, "ed25519:") != lineage {
			t.Fatalf("quittance key = %d\n%s\nwant %s among %d keys", code, out, trusted, lineage)
		}
		key, err := evidence.ParseFingerprint(trusted)
		if err != nil {
			t.Fatal(err)
		}
		result, err := verifier.Verify(pack, verifier.Options{TrustedKey: &key})
		if err != nil || result.Status != verifier.Verified || len(result.Lineage) != lineage {
			t.Fatalf("%s: verifier: %+v, %v", slug, result, err)
		}
		code, out = quittance(nil, append([]string{"verify", file(pack), "--trusted-key", trusted}, more...)...)
		if code != 0 || !strings.HasPrefix(out, "VERIFIED\n") {
			t.Fatalf("%s: quittance verify = %d\n%s", slug, code, out)
		}
	}

	first := operator.ledgerKey()
	operator.changePolicy("policy.closureK", 4).want(200, "")
	early := file(operator.checkpoint())
	verify("first", operator.buildPack(), first, 1, "--checkpoint", early)

	a.clk.Advance(10 * time.Minute)
	operator.rotateLedgerKey()
	verify("first", operator.buildPack(), first, 2, "--checkpoint", early) // The rotation is the head.
	operator.changePolicy("policy.closureK", 5).want(200, "")
	pack := operator.buildPack()
	verify("first", pack, first, 2, "--checkpoint", early)
	verify("first", pack, operator.ledgerKey(), 2, "--checkpoint", early)

	operator.switchTo(operator.addOrganization("second"))
	second := operator.ledgerKey()
	verify("second", operator.buildPack(), second, 1)

	// It does not verify just anything.
	if code, out := quittance(nil, "verify", file(pack), "--trusted-key", second); code != 1 || !strings.Contains(out, "VERIFICATION FAILED") {
		t.Errorf("with the key of another organisation = %d\n%s", code, out)
	}
	if code, out := quittance(nil, "verify", file(operator.buildPack()), "--trusted-key", second, "--checkpoint", early); code != 1 {
		t.Errorf("with a checkpoint of another organisation = %d\n%s", code, out)
	}
	if code, out := quittance(nil, "verify", file(pack)); code != 3 {
		t.Errorf("without a trusted key = %d\n%s", code, out)
	}
	if code, out := quittance([]string{config.DatabaseURLVar + "=" + a.db.RuntimeURL}, "key", "nobody"); code != exitFailure || !strings.Contains(out, "no organisation has this slug") {
		t.Errorf("key of an unknown organisation = %d %s", code, out)
	}
}

// The real server with its real configuration, stopped and started again.
func TestMasterKeyAtStart(t *testing.T) {
	db := testutil.NewDB(t)
	env := func(key string) map[string]string {
		return map[string]string{
			config.DatabaseURLVar: db.RuntimeURL, config.MasterKeyVar: key, config.ListenAddrVar: "127.0.0.1:0",
			config.SetupTokenVar: setupToken, config.EnvVar: "development",
		}
	}
	right, wrong := testutil.MasterKey('m'), testutil.MasterKey('w')

	// Before the setup any key will do, because nothing is encrypted yet.
	s := startServerWith(t, env(wrong))
	if err := s.stop(); err != nil {
		t.Fatal(err)
	}
	s = startServerWith(t, env(right))
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	browser := &http.Client{Jar: jar, Timeout: time.Minute}
	csrf := ""
	send := func(method, path string, body any, want int) map[string]any {
		t.Helper()
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest(method, s.url+path, bytes.NewReader(encoded))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", csrf)
		res, err := browser.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out map[string]any
		if err := json.NewDecoder(res.Body).Decode(&out); err != nil || res.StatusCode != want {
			t.Fatalf("%s %s = %d %v, %v", method, path, res.StatusCode, out, err)
		}
		return out
	}
	signIn := func() {
		t.Helper()
		csrf, _ = send("POST", "/api/v1/session", map[string]any{"email": adminEmail, "password": adminPassword}, 200)["csrfToken"].(string)
	}
	send("POST", "/api/v1/setup", setupBody(), 201)
	signIn()
	key := send("GET", "/api/v1/ledger/keys", nil, 200)["items"].([]any)[0].(map[string]any)["fingerprint"]
	if err := s.stop(); err != nil {
		t.Fatal(err)
	}

	for name, tt := range map[string]struct{ key, want string }{
		"wrong":   {wrong, `refusing to start: ledger of organisation "first": this is not the master key that the installation has used so far`},
		"missing": {"", config.MasterKeyVar + " or " + config.MasterKeyFileVar + " is required"},
		"not one": {"canary", config.MasterKeyVar + ": the master key"},
	} {
		code, stdout, stderr := runWith(t, env(tt.key), "server")
		if code != exitFailure || !strings.Contains(stderr, tt.want) || strings.Contains(stdout, "server started") {
			t.Errorf("%s: code %d, stderr %q, want %q", name, code, stderr, tt.want)
		}
		if out := stdout + stderr; strings.Contains(out, "canary") || tt.key != "" && strings.Contains(out, tt.key) || strings.Contains(out, right) {
			t.Errorf("%s: the output contains a key: %s", name, out)
		}
	}

	// From a file, as for a container.
	keyFile := filepath.Join(t.TempDir(), "master-key")
	if err := os.WriteFile(keyFile, []byte(right+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fromFile := env("")
	fromFile[config.MasterKeyFileVar] = keyFile
	s = startServerWith(t, fromFile)
	signIn()
	// Before the rotation there are two entries, or three once the server has recorded the vantage point inside it.
	if rotated := send("POST", "/api/v1/ledger/keys", map[string]any{"currentFingerprint": key}, 201); rotated["activeFromSeq"] != 4.0 && rotated["activeFromSeq"] != 5.0 {
		t.Errorf("rotation after the restart = %v", rotated)
	}
	if err := s.stop(); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := runWith(t, env(wrong), "server"); code != exitFailure {
		t.Errorf("wrong key after a rotation: code %d, %s", code, stderr)
	}
}

// An installation from before there were ledgers.
func TestOrganisationsWithoutALedgerGetOneAtStart(t *testing.T) {
	a, _ := newOrgApp(t)
	a.db.ExecAdmin(t, `
		alter table ledger_entries disable trigger all; alter table signing_keys disable trigger all;
		delete from policies; delete from ledger_entries; delete from signing_keys;
		alter table ledger_entries enable trigger all; alter table signing_keys enable trigger all`)
	for range 2 { // The second start has nothing to do.
		s := startServer(t, a.db.RuntimeURL)
		if err := s.stop(); err != nil {
			t.Fatal(err)
		}
	}
	admin := a.signIn(adminEmail, adminPassword)
	if got := len(admin.entries("")); got != 2 {
		t.Errorf("%d entries", got)
	}
	admin.policy()

	// Half a ledger is damage, not an old installation.
	a.db.ExecAdmin(t, `
		alter table ledger_entries disable trigger all;
		delete from policies; delete from ledger_entries;
		alter table ledger_entries enable trigger all`)
	env := map[string]string{config.DatabaseURLVar: a.db.RuntimeURL, config.MasterKeyVar: testutil.MasterKey('m'), config.ListenAddrVar: "127.0.0.1:0"}
	if code, _, stderr := runWith(t, env, "server"); code != exitFailure || !strings.Contains(stderr, "one of them is missing") {
		t.Errorf("code %d, stderr %q", code, stderr)
	}
}

// No private key and no master key reaches a log, an answer, an error, an audit event or the ledger, in any of the
// forms that a program would print them in.
func TestNoKeyMaterialLeavesTheServer(t *testing.T) {
	a, admin := newOrgApp(t)
	master, err := secrets.ParseMasterKey(testutil.MasterKey('m'))
	if err != nil {
		t.Fatal(err)
	}
	canaries := map[string][]byte{"master key": bytes.Repeat([]byte{'m'}, 32)}
	collect := func(name string) {
		t.Helper()
		var id, org, ciphertext string
		row := strings.Split(a.db.QueryAdmin(t, `
			select id || ' ' || org_id || ' ' || encode(encrypted_private_key, 'hex') from signing_keys where retired_at_seq is null`), " ")
		id, org, ciphertext = row[0], row[1], row[2]
		raw, err := hex.DecodeString(ciphertext)
		if err != nil {
			t.Fatal(err)
		}
		seed, err := master.Decrypt(raw, secrets.Location{Table: "signing_keys", Column: "encrypted_private_key", OrgID: uuid.MustParse(org), RowID: uuid.MustParse(id)})
		if err != nil {
			t.Fatal(err)
		}
		canaries[name], canaries[name+", encrypted"] = seed, raw
	}
	collect("first key")
	use := func() {
		current := admin.ledgerKey()
		admin.do("POST", "/api/v1/ledger/checkpoints", nil)
		admin.do("GET", "/api/v1/ledger/checkpoints/"+testID, nil)
		admin.do("GET", "/api/v1/ledger/entries?limit=1", nil)
		admin.do("GET", "/api/v1/ledger/entries/1", nil)
		admin.do("POST", "/api/v1/packs", map[string]any{"from": "2026-01-01T00:00:00Z", "to": "2027-01-01T00:00:00Z"})
		admin.changePolicy("policy.closureK", 7)
		admin.do("POST", "/api/v1/ledger/keys", map[string]any{"currentFingerprint": current})
	}
	use()
	collect("second key")
	// Failures, whose causes are logged: a key that is no longer the one that was encrypted, a table that is gone.
	a.db.ExecAdmin(t, `
		alter table signing_keys disable trigger all;
		update signing_keys set encrypted_private_key = set_byte(encrypted_private_key, 60, get_byte(encrypted_private_key, 60) # 1) where retired_at_seq is null`)
	use()
	a.db.ExecAdmin(t, `alter table ledger_checkpoints rename to gone`)
	use()
	code, stdout, stderr := runWith(t, map[string]string{
		config.DatabaseURLVar: a.db.RuntimeURL, config.MasterKeyVar: testutil.MasterKey('m'), config.ListenAddrVar: "127.0.0.1:0",
	}, "server")
	if code != exitFailure || !strings.Contains(stderr, "the value is damaged") {
		t.Errorf("start with a damaged key: code %d, %s", code, stderr)
	}

	texts := map[string]string{
		"server log":  a.logs.String() + stdout + stderr,
		"answers":     a.answers.String(),
		"audit log":   a.db.QueryAdmin(t, `select string_agg(audit_events::text, E'\n') from audit_events`),
		"ledger":      a.db.QueryAdmin(t, `select string_agg(convert_from(envelope, 'UTF8'), E'\n') from ledger_entries`),
		"statements":  a.db.QueryAdmin(t, `select string_agg(convert_from(decode(convert_from(envelope, 'UTF8')::jsonb->>'payload', 'base64'), 'UTF8'), E'\n') from ledger_entries`),
		"checkpoints": a.db.QueryAdmin(t, `select string_agg(convert_from(envelope, 'UTF8'), E'\n') from gone`),
		"pack":        openPack(t, []byte(a.db.QueryAdmin(t, `select convert_from(content, 'UTF8') from packs order by created_at desc limit 1`))),
	}
	for where, marker := range map[string]string{"server log": "decrypt ledger key", "answers": "publicKey", "audit log": "ledger.key_rotated", "ledger": "payload", "statements": "genesis", "checkpoints": "payload", "pack": "genesis"} {
		if !strings.Contains(texts[where], marker) {
			t.Errorf("the test looked at nothing in the %s", where)
		}
	}
	for name, secret := range canaries {
		// The middle part, so that a longer value that contains the secret is found as well.
		part := secret[3:27]
		forms := map[string]string{
			"raw": string(part), "hex": hex.EncodeToString(part), "HEX": strings.ToUpper(hex.EncodeToString(part)),
			"decimal": strings.Trim(fmt.Sprint(part), "[]"), "Go syntax": strings.Trim(fmt.Sprintf("%#v", part), "[]byte{}"),
		}
		for shift := range 3 { // Base64 depends on the position.
			forms[fmt.Sprint("base64 ", shift)] = base64.RawStdEncoding.EncodeToString(secret[shift : shift+24])
			forms[fmt.Sprint("URL-safe base64 ", shift)] = base64.RawURLEncoding.EncodeToString(secret[shift : shift+24])
		}
		for where, text := range texts {
			for form, value := range forms {
				if strings.Contains(text, value) {
					t.Errorf("the %s contains the %s as %s", where, name, form)
				}
			}
		}
	}
}

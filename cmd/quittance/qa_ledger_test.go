package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	intoto "github.com/in-toto/attestation/go/v1"
	"github.com/secure-systems-lab/go-securesystemslib/dsse"
	"github.com/secure-systems-lab/go-securesystemslib/signerverifier"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/Mohith-c7/quittance/internal/auth"
	"github.com/Mohith-c7/quittance/internal/config"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/policy"
	"github.com/Mohith-c7/quittance/internal/secrets"
	"github.com/Mohith-c7/quittance/internal/store"
	"github.com/Mohith-c7/quittance/internal/tenancy"
	"github.com/Mohith-c7/quittance/internal/testutil"
	"github.com/Mohith-c7/quittance/pkg/verifier"
)

// Added by the independent QA review of phase 2, part B.

func (c *client) orgID() uuid.UUID {
	c.a.t.Helper()
	return uuid.MustParse(c.do("GET", "/api/v1/session", nil).want(200, "").str("activeOrganization.id"))
}

// Everything that writes to a ledger at the same time, in two organisations. Afterwards each ledger has exactly one entry
// and one audit event for every request that succeeded, and verifies, also against every checkpoint that was given out.
func TestQAEverythingAtOnceKeepsTheLedgersValid(t *testing.T) {
	a, operator, _, mallory := twoOrganisations(t)
	trusted := map[*client]string{operator: operator.ledgerKey(), mallory: mallory.ledgerKey()}
	const workers, rounds = 12, 4
	statuses := make(map[*client][]string)
	for _, c := range []*client{operator, mallory} {
		statuses[c] = make([]string, workers*rounds)
	}
	together(2*workers, func(i int) *response {
		c := []*client{operator, mallory}[i%2]
		var r *response
		for round := range rounds {
			what := ""
			switch i / 2 % 3 {
			case 0:
				what = "rotate"
				r = c.do("POST", "/api/v1/ledger/keys", map[string]any{
					"currentFingerprint": c.do("GET", "/api/v1/ledger/keys?limit=1", nil).items()[0]["fingerprint"],
				})
			case 1:
				what = "policy"
				r = c.do("PUT", "/api/v1/policy", changedPolicy(c.do("GET", "/api/v1/policy", nil).json, "quotas.maxHostnames", 1000+i*10+round))
			case 2:
				what = "checkpoint"
				r = c.do("POST", "/api/v1/ledger/checkpoints", nil)
			}
			statuses[c][i/2*rounds+round] = fmt.Sprint(what, " ", r.status)
		}
		return r
	})
	for _, c := range []*client{operator, mallory} {
		n := map[string]int{}
		for _, s := range statuses[c] {
			n[s]++
		}
		for s := range n {
			if !slices.Contains([]string{"rotate 201", "rotate 409", "policy 200", "policy 409", "checkpoint 200", "checkpoint 201"}, s) {
				t.Errorf("unexpected answer: %s", s)
			}
		}
		if n["rotate 201"] == 0 || n["policy 200"] == 0 || n["checkpoint 201"] == 0 {
			t.Errorf("answers = %v", n)
		}
		org := c.orgID()
		got := a.db.QueryAdmin(t, `
			select concat_ws(' ', (select count(*) from ledger_entries where org_id = $1), (select max(seq) from ledger_entries where org_id = $1),
				(select count(*) from audit_events where org_id = $1 and action = 'ledger.key_rotated'),
				(select count(*) from audit_events where org_id = $1 and action = 'policy.changed'),
				(select count(*) from audit_events where org_id = $1 and action = 'ledger.checkpoint_issued'),
				(select count(*) from ledger_checkpoints where org_id = $1),
				(select count(encrypted_private_key) from signing_keys where org_id = $1))`, org)
		entries := 2 + n["rotate 201"] + n["policy 200"]
		if want := fmt.Sprint(entries, entries, n["rotate 201"], n["policy 200"], n["checkpoint 201"], n["checkpoint 201"], 1); got != want {
			t.Errorf("entries, last, rotations, changes, checkpoint events, checkpoints, private keys = %s, want %s", got, want)
		}
		checkpoints := strings.Split(a.db.QueryAdmin(t, `select string_agg(id::text, ' ') from ledger_checkpoints where org_id = $1`, org), " ")
		pack := c.buildPack()
		key, err := evidence.ParseFingerprint(trusted[c])
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range checkpoints {
			earlier := c.do("GET", "/api/v1/ledger/checkpoints/"+id, nil).want(200, "").raw
			result, err := verifier.Verify(pack, verifier.Options{TrustedKey: &key, EarlierCheckpoint: earlier})
			if err != nil || result.Status != verifier.Verified || result.HeadSeq != uint64(entries) {
				t.Errorf("with checkpoint %s: %+v, %v", id, result, err)
			}
		}
	}
}

func TestQASimultaneousCheckpointsAndOrganisations(t *testing.T) {
	a, admin := newOrgApp(t)
	statuses := together(8, func(int) *response { return admin.do("POST", "/api/v1/ledger/checkpoints", nil) })
	if count(statuses, 201) != 1 || count(statuses, 200) != 7 {
		t.Errorf("checkpoints: %v, want one 201 and otherwise 200", statuses)
	}
	statuses = together(8, func(i int) *response {
		return admin.do("POST", "/api/v1/organizations", map[string]any{"name": "Org", "slug": fmt.Sprint("same-", i%2)})
	})
	if count(statuses, 201) != 2 || count(statuses, 409) != 6 {
		t.Errorf("organisations: %v, want two 201 and otherwise 409", statuses)
	}
	if got := a.db.QueryAdmin(t, `
		select string_agg(n::text, ' ') from (select (select count(*) from ledger_entries e where e.org_id = o.id)
			+ (select count(*) from policies p where p.org_id = o.id) + (select count(*) from signing_keys k where k.org_id = o.id) n from organizations o) x`); got != "4 4 4" {
		t.Errorf("entries, policies and keys of each organisation = %s, want 4 4 4", got)
	}
}

// Every number at, below and above the limits that the contract gives. client.do also checks that the contract allows
// what the server accepts, so together the two are equal.
func TestQAPolicyLimitsAreThoseOfTheContract(t *testing.T) {
	_, admin := newOrgApp(t)
	n := 0
	for part, schema := range map[string]string{"policy": "Policy", "policy.slaDays": "", "quotas": "PolicyQuotas"} {
		var properties = admin.a.doc.Components.Schemas["Policy"].Value.Properties
		if schema != "" {
			properties = admin.a.doc.Components.Schemas[schema].Value.Properties
		} else {
			properties = properties["slaDays"].Value.Properties
		}
		for property, ref := range properties {
			if !ref.Value.Type.Is("integer") {
				continue
			}
			name := part + "." + property
			if ref.Value.Min == nil || ref.Value.Max == nil {
				t.Errorf("%s has no limits in the contract", name)
				continue
			}
			n++
			low, high := int64(*ref.Value.Min), int64(*ref.Value.Max)
			for _, tt := range []struct {
				value int64
				ok    bool
			}{{low, true}, {low - 1, false}, {high, true}, {high + 1, false}} {
				// The other settings are such that only this one can be wrong.
				body := changedPolicy(admin.policy(), "policy.closureMinIntervalSeconds", 0)
				p := body["policy"].(map[string]any)
				p["quorumM"], p["quorumN"], p["verificationWindowSeconds"] = 1, 1, 365*24*60*60
				// A single clean run needs no spacing, so these two cannot make the window too short.
				p["closureK"], body["quotas"].(map[string]any)["minCheckSpacingSeconds"] = 1, 10
				if name == "policy.quorumM" || name == "policy.quorumN" {
					if tt.value > 1 {
						p["quorumM"], p["quorumN"] = 25, 25
					}
				}
				at := body
				for _, step := range strings.Split(part, ".") {
					at = at[step].(map[string]any)
				}
				at[property] = tt.value
				r := admin.do("PUT", "/api/v1/policy", body)
				if tt.ok && (r.status != 200 || r.at(name) != float64(tt.value)) {
					t.Errorf("%s = %d: %d %s", name, tt.value, r.status, r.raw)
				}
				if !tt.ok && (r.status != 422 || !slices.Equal(r.fields(), []string{name})) {
					t.Errorf("%s = %d: %d %s", name, tt.value, r.status, r.raw)
				}
			}
		}
	}
	if n != 16 {
		t.Errorf("%d numeric settings in the contract, want 16", n)
	}
}

// One change of everything is one entry, and the audit event has the old and the new value of each setting.
func TestQAAllSettingsInOneChange(t *testing.T) {
	_, admin := newOrgApp(t)
	before := admin.policy()
	next := changedPolicy(before, "policy.fourEyes", false)
	want := map[string]any{"policy.fourEyes": "true -> false", "seq": "3"}
	change := func(prefix string, m map[string]any) {
		for name, old := range m {
			if v, ok := old.(float64); ok {
				m[name] = int64(v) + 1
				want[prefix+name] = fmt.Sprintf("%d -> %d", int64(v), int64(v)+1)
			}
		}
	}
	p := next["policy"].(map[string]any)
	change("policy.", p)
	change("policy.slaDays.", p["slaDays"].(map[string]any))
	change("quotas.", next["quotas"].(map[string]any))
	admin.do("PUT", "/api/v1/policy", next).want(200, "")
	events := admin.do("GET", "/api/v1/audit-events?action=policy.changed", nil).want(200, "").items()
	if len(want) != 18 || len(events) != 1 || !reflect.DeepEqual(events[0]["details"], want) {
		t.Errorf("events = %v\nwant details %v", events, want)
	}
	// An old version is refused also if the change would change nothing.
	stale := maps.Clone(next)
	stale["version"] = before["version"]
	admin.do("PUT", "/api/v1/policy", stale).want(409, "policy_changed")
	stale["version"] = uint64(1<<64 - 1)
	admin.do("PUT", "/api/v1/policy", stale).want(409, "policy_changed")
	if got := len(admin.entries("")); got != 3 {
		t.Errorf("%d entries, want 3", got)
	}
}

func TestQABodiesThatAreNotAPolicy(t *testing.T) {
	_, admin := newOrgApp(t)
	good, err := json.Marshal(changedPolicy(admin.policy(), "policy.closureK", 9))
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"empty":              ``,
		"null":               `null`,
		"array":              `[]`,
		"null member":        strings.Replace(string(good), `"fourEyes":true`, `"fourEyes":null`, 1),
		"repeated member":    strings.Replace(string(good), `"fourEyes":true`, `"fourEyes":true,"fourEyes":false`, 1),
		"other case":         strings.Replace(string(good), `"fourEyes"`, `"foureyes"`, 1),
		"text for a boolean": strings.Replace(string(good), `"fourEyes":true`, `"fourEyes":"false"`, 1),
		"overflow":           strings.Replace(string(good), `"closureK":9`, `"closureK":99999999999999999999`, 1),
		"negative version":   strings.Replace(string(good), `"version":2`, `"version":-2`, 1),
		"two documents":      string(good) + string(good),
	} {
		if name != "empty" && name != "null" && name != "array" && body == string(good) {
			t.Fatalf("%s: the test changed nothing", name)
		}
		if r := admin.do("PUT", "/api/v1/policy", body); r.status != 400 && r.status != 415 && r.status != 422 {
			t.Errorf("%s: %d %s", name, r.status, r.raw)
		}
	}
	if got := len(admin.entries("")); got != 2 {
		t.Errorf("%d entries, want 2", got)
	}
	admin.do("PUT", "/api/v1/policy", string(good)).want(200, "")
}

// Instants at the edge of what a query can say must not end in an internal error.
func TestQALedgerTimeFilters(t *testing.T) {
	_, admin := newOrgApp(t)
	for query, want := range map[string]int{
		"from=0000-01-01T00:00:00Z":        2,
		"from=0001-01-01T00:00:00%2B14:00": 2,
		"to=0000-01-01T00:00:00Z":          0,
		"to=9999-12-31T23:59:59-23:59":     2,
		"from=9999-12-31T23:59:59-23:59":   0,
		// The entries were recorded at 09:00:00 exactly: from is included, to is not.
		"from=2026-12-24T09:00:00Z":                                  2,
		"to=2026-12-24T09:00:00Z":                                    0,
		"from=2026-12-24T14:30:00%2B05:30":                           2,
		"from=2026-12-24T09:00:00.000001Z":                           0,
		"from=2026-12-25T00:00:00Z&to=2026-12-23T00:00:00Z":          0,
		"kind=policy-event&to=2026-12-24T09:00:00.000001Z&limit=200": 1,
	} {
		if r := admin.do("GET", "/api/v1/ledger/entries?"+query, nil); r.status != 200 || len(r.items()) != want {
			t.Errorf("%s: %d with %s, want %d entries", query, r.status, r.raw, want)
		}
	}
}

// E2.1 for what the server really stores: the libraries of the DSSE and in-toto projects accept every envelope that the
// API gives out, with the key that the API names.
func TestQAExternalToolsAcceptWhatTheAPIReturns(t *testing.T) {
	_, admin := newOrgApp(t)
	admin.rotateLedgerKey()
	admin.changePolicy("policy.closureK", 9).want(200, "")
	accept := func(what string, raw []byte, fingerprint, publicKey string) {
		t.Helper()
		public, err := base64.StdEncoding.DecodeString(publicKey)
		if err != nil {
			t.Fatal(err)
		}
		v, err := signerverifier.NewED25519SignerVerifierFromSSLibKey(&signerverifier.SSLibKey{
			KeyID: strings.TrimPrefix(fingerprint, "ed25519:"), KeyType: "ed25519", Scheme: "ed25519",
			KeyVal: signerverifier.KeyVal{Public: hex.EncodeToString(public)},
		})
		if err != nil {
			t.Fatal(err)
		}
		ev, err := dsse.NewEnvelopeVerifier(v)
		if err != nil {
			t.Fatal(err)
		}
		var env dsse.Envelope
		if err := json.Unmarshal(raw, &env); err != nil {
			t.Fatal(err)
		}
		_, payload, err := ev.VerifyAndDecode(context.Background(), &env)
		if err != nil {
			t.Fatalf("%s: go-securesystemslib: %v", what, err)
		}
		var statement intoto.Statement
		if err := protojson.Unmarshal(payload, &statement); err != nil {
			t.Fatalf("%s: in-toto: %v", what, err)
		}
		if err := statement.Validate(); err != nil {
			t.Errorf("%s: in-toto: %v", what, err)
		}
	}
	for seq := 1; seq <= 4; seq++ {
		e := admin.do("GET", fmt.Sprint("/api/v1/ledger/entries/", seq), nil).want(200, "")
		raw, err := base64.StdEncoding.DecodeString(e.str("envelope"))
		if err != nil {
			t.Fatal(err)
		}
		accept(fmt.Sprint("entry ", seq), raw, e.str("signingKey.fingerprint"), e.str("signingKey.publicKey"))
	}
	current := admin.do("GET", "/api/v1/ledger/keys", nil).want(200, "").items()[0]
	accept("checkpoint", admin.checkpoint(), current["fingerprint"].(string), current["publicKey"].(string))
}

// The browser gives up while the rotation waits for the lock. Nothing may have changed, and the admin can try again.
func TestQAClientThatGivesUpWhileItWaits(t *testing.T) {
	a, admin := newOrgApp(t)
	org, key := admin.orgID(), admin.ledgerKey()
	before := a.db.QueryAdmin(t, `select count(*)::text from ledger_entries`)
	if err := a.db.Store.TenantTx(context.Background(), org, func(ctx context.Context, tx store.Tx) error {
		if _, err := a.ledgerOf('m').Lock(ctx, tx, org); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, "POST", a.url+"/api/v1/ledger/keys", strings.NewReader(`{"currentFingerprint":"`+key+`"}`))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", admin.csrf)
		req.Header.Set("Origin", a.url)
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		req.AddCookie(admin.cookie)
		res, err := http.DefaultClient.Do(req)
		if err == nil {
			res.Body.Close()
			t.Errorf("the rotation did not wait: %d", res.StatusCode)
		} else if !errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second) // A request that was not cancelled would rotate now.
	if got := a.db.QueryAdmin(t, `select count(*)::text from ledger_entries`); got != before || admin.ledgerKey() != key {
		t.Errorf("%s entries, want %s; key %s, want %s", got, before, admin.ledgerKey(), key)
	}
	admin.rotateLedgerKey()
}

func (a *app) ledgerOf(master byte) *ledger.Ledger {
	a.t.Helper()
	key, err := secrets.ParseMasterKey(testutil.MasterKey(master))
	if err != nil {
		a.t.Fatal(err)
	}
	return ledger.New(a.clk, key, slog.New(slog.DiscardHandler))
}

// More keys than fit on one page of the list.
func TestQAKeyCommandWithManyRotations(t *testing.T) {
	a, admin := newOrgApp(t)
	const rotations = 401
	org, l := admin.orgID(), a.ledgerOf('m')
	fingerprints := []string{admin.ledgerKey()}
	if err := a.db.Store.TenantTx(context.Background(), org, func(ctx context.Context, tx store.Tx) error {
		w, err := l.Lock(ctx, tx, org)
		if err != nil {
			return err
		}
		for range rotations {
			current, err := evidence.ParseFingerprint(fingerprints[0])
			if err != nil {
				return err
			}
			e, err := w.Rotate(ctx, evidence.SystemActor(), current)
			if err != nil {
				return err
			}
			next := e.Predicate.(*evidence.KeyEvent).Key.Fingerprint
			fingerprints = append([]string{evidence.FormatFingerprint(next)}, fingerprints...)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// Without a master key: the command must work for somebody who has lost it.
	code, stdout, stderr := runWith(t, map[string]string{config.DatabaseURLVar: a.db.RuntimeURL}, "key", "first")
	if code != 0 {
		t.Fatalf("code %d: %s", code, stderr)
	}
	var printed []string
	for line := range strings.Lines(stdout) {
		if f := strings.Fields(line); len(f) > 0 && strings.HasPrefix(f[0], "ed25519:") {
			printed = append(printed, f[0])
		}
	}
	if !slices.Equal(printed, fingerprints) {
		t.Errorf("the command prints %d keys, want %d in the order of the ledger, the newest first", len(printed), len(fingerprints))
	}
	if n := strings.Count(stdout, "current key\n"); n != 1 || !strings.Contains(strings.SplitN(stdout, "\n", 5)[3], "current key") {
		t.Errorf("%d current keys", n)
	}
	var listed []string
	for query := "?limit=200"; query != ""; {
		r := admin.do("GET", "/api/v1/ledger/keys"+query, nil).want(200, "")
		for _, k := range r.items() {
			listed = append(listed, k["fingerprint"].(string))
		}
		query = ""
		if next, more := r.json["nextCursor"].(string); more {
			query = "?limit=200&cursor=" + next
		}
	}
	if !slices.Equal(listed, fingerprints) {
		t.Errorf("the API lists %d keys, want %d", len(listed), len(fingerprints))
	}
	key, err := evidence.ParseFingerprint(fingerprints[len(fingerprints)-1])
	if err != nil {
		t.Fatal(err)
	}
	if result, err := verifier.Verify(admin.buildPack(), verifier.Options{TrustedKey: &key}); err != nil || len(result.Lineage) != rotations+1 {
		t.Errorf("verifier: %v", err)
	}
}

// A real server whose pool has one connection. A request that needs a second one while it holds the first waits forever.
func TestQAServerWithOneDatabaseConnection(t *testing.T) {
	db := testutil.NewDB(t)
	u, err := url.Parse(db.RuntimeURL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("pool_max_conns", "1")
	u.RawQuery = q.Encode()
	s := startServerWith(t, map[string]string{
		config.DatabaseURLVar: u.String(), config.MasterKeyVar: testutil.MasterKey('m'), config.SetupTokenVar: setupToken, config.EnvVar: "development",
	})
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	browser, csrf := &http.Client{Jar: jar, Timeout: 20 * time.Second}, ""
	send := func(method, path string, body any) (int, map[string]any) {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Error(err)
			return 0, nil
		}
		req, err := http.NewRequest(method, s.url+path, bytes.NewReader(encoded))
		if err != nil {
			t.Error(err)
			return 0, nil
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", csrf)
		res, err := browser.Do(req)
		if err != nil {
			t.Errorf("%s %s: %v", method, path, err)
			return 0, nil
		}
		defer res.Body.Close()
		raw, err := io.ReadAll(res.Body)
		if err != nil {
			t.Error(err)
		}
		var out map[string]any
		_ = json.Unmarshal(raw, &out)
		return res.StatusCode, out
	}
	if status, out := send("POST", "/api/v1/setup", setupBody()); status != 201 {
		t.Fatalf("setup = %d %v", status, out)
	}
	_, session := send("POST", "/api/v1/session", map[string]any{"email": adminEmail, "password": adminPassword})
	csrf, _ = session["csrfToken"].(string)
	together(12, func(i int) *response {
		r := &response{}
		switch i % 4 {
		case 0:
			r.status, _ = send("POST", "/api/v1/ledger/checkpoints", nil)
		case 1:
			_, current := send("GET", "/api/v1/policy", nil)
			if current["policy"] != nil {
				r.status, _ = send("PUT", "/api/v1/policy", changedPolicy(current, "policy.closureK", 10+i))
			}
		case 2:
			r.status, _ = send("POST", "/api/v1/organizations", map[string]any{"name": "Org", "slug": fmt.Sprint("org-", i)})
		case 3:
			r.status, _ = send("GET", "/api/v1/ledger/entries/1", nil)
		}
		if !slices.Contains([]int{200, 201, 409}, r.status) {
			t.Errorf("request %d = %d", i, r.status)
		}
		return r
	})
	if err := s.stop(); err != nil {
		t.Error(err)
	}
}

// Two servers start after an upgrade, one of them with another master key, and both find an organisation without a ledger.
// The one that comes second must see that its key is not the one that the ledger has been started with. If it runs on, the
// next organisation that is created there is encrypted under a second master key, and then no server can start.
func TestQASecondServerWithAnotherMasterKeyIsRefused(t *testing.T) {
	a, admin := newOrgApp(t)
	org := admin.orgID()
	a.db.ExecAdmin(t, `
		alter table ledger_entries disable trigger all; alter table signing_keys disable trigger all;
		delete from policies; delete from ledger_entries; delete from signing_keys;
		alter table ledger_entries enable trigger all; alter table signing_keys enable trigger all`)
	second := make(chan error, 1)
	if err := a.db.Store.TenantTx(context.Background(), org, func(ctx context.Context, tx store.Tx) error {
		w, err := a.ledgerOf('m').Lock(ctx, tx, org)
		if err != nil {
			return err
		}
		if _, err := w.Genesis(ctx, evidence.SystemActor()); err != nil {
			return err
		}
		if err := policy.Create(ctx, tx, w, org, evidence.SystemActor()); err != nil {
			return err
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			second <- tenancy.PrepareLedgers(ctx, a.db.Store, a.ledgerOf('w'), slog.New(slog.DiscardHandler))
		}()
		for range 200 { // Until the second waits for the lock.
			if a.db.QueryAdmin(t, `select count(*)::text from pg_locks where locktype = 'advisory' and not granted
				and database = (select oid from pg_database where datname = current_database())`) != "0" {
				return nil
			}
			time.Sleep(20 * time.Millisecond)
		}
		return errors.New("the second server does not wait for the lock")
	}); err != nil {
		t.Fatal(err)
	}
	if err := <-second; !errors.Is(err, secrets.ErrWrongKey) {
		t.Errorf("start with another master key: err = %v, want %v", err, secrets.ErrWrongKey)
	}
}

// Members who may not change anything: neither the key nor the policy, and no other way in.
func TestQAReadersCannotChangeTheLedger(t *testing.T) {
	a, admin := newOrgApp(t)
	key := admin.ledgerKey()
	body := changedPolicy(admin.policy(), "policy.fourEyes", false)
	_, secret := admin.addKey("admin key", auth.Admin)
	callers := map[string]*client{"API key with the role admin": a.withKey(secret)}
	for _, role := range auth.Roles() {
		if role != auth.Admin {
			email := string(role) + "@example.com"
			admin.addMember(email, role, "canary-member-password")
			callers[string(role)] = a.signIn(email, "canary-member-password")
		}
	}
	for name, c := range callers {
		for _, r := range []*response{
			c.do("POST", "/api/v1/ledger/keys", map[string]any{"currentFingerprint": key}),
			c.do("PUT", "/api/v1/policy", body),
			c.do("DELETE", "/api/v1/ledger/entries/1", nil), c.do("PUT", "/api/v1/ledger/entries/1", map[string]any{}),
			c.do("POST", "/api/v1/ledger/entries", map[string]any{}), c.do("DELETE", "/api/v1/ledger/keys", nil),
		} {
			if r.status != 403 && r.status != 405 {
				t.Errorf("%s: %s = %d", name, r.what, r.status)
			}
		}
	}
	if len(admin.entries("")) != 2 || admin.ledgerKey() != key {
		t.Error("somebody has changed the ledger")
	}
}

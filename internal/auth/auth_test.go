package auth

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"golang.org/x/crypto/argon2"

	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/store"
	"github.com/Mohith-c7/quittance/internal/testutil"
)

func TestMain(m *testing.M) { testutil.Main(m) }

var cheap = HashParams{MemoryKiB: 64, Iterations: 1, Parallelism: 1}

func TestHashAndVerify(t *testing.T) {
	ctx, h := t.Context(), NewHasher(cheap)
	const password = "correct horse battery \u00e9\U0001f512"
	encoded, err := h.Hash(ctx, password)
	if err != nil {
		t.Fatal(err)
	}
	again, err := h.Hash(ctx, password)
	if err != nil {
		t.Fatal(err)
	}
	if encoded == again {
		t.Error("two hashes of one password are equal; the salt is not random")
	}
	if !strings.HasPrefix(encoded, "$argon2id$v=19$m=64,t=1,p=1$") {
		t.Errorf("hash = %s", encoded)
	}
	// A hasher with other costs must verify what is stored.
	for _, v := range []*Hasher{h, NewHasher(HashParams{MemoryKiB: 128, Iterations: 2, Parallelism: 1})} {
		for candidate, want := range map[string]bool{password: true, password + " ": false, "": false, strings.ToUpper(password): false} {
			if got, err := v.Verify(ctx, candidate, encoded); err != nil || got != want {
				t.Errorf("Verify(%q) = %v, %v, want %v", candidate, got, err, want)
			}
		}
	}
}

func TestProductionHashParamsMeetTheMinimum(t *testing.T) {
	p := ProductionHashParams
	if p.MemoryKiB < 19*1024 || p.Iterations < 2 || p.Parallelism < 1 {
		t.Errorf("%+v is below the OWASP minimum of 19 MiB, 2 iterations and 1 lane", p)
	}
}

// Without an account, a hash of the same cost is computed, and the result is false whatever the password.
func TestVerifyWithoutAnAccountCostsTheSame(t *testing.T) {
	h := NewHasher(cheap)
	p, salt, key, err := decodeHash(h.decoy)
	if err != nil || p != cheap || len(salt) != saltLength || len(key) != hashLength {
		t.Errorf("decoy %s: %+v, %v", h.decoy, p, err)
	}
	h.decoy = h.encode("known password")
	if ok, err := h.Verify(t.Context(), "known password", ""); ok || err != nil {
		t.Errorf("Verify without an account = %v, %v", ok, err)
	}
	h.decoy = "damaged"
	if _, err := h.Verify(t.Context(), "x", ""); err == nil {
		t.Error("the decoy is not used, so the answer would come sooner without an account")
	}
}

func TestDecodeHashRejectsDamage(t *testing.T) {
	b64 := base64.RawStdEncoding.EncodeToString
	salt, key := b64(make([]byte, 16)), b64(make([]byte, 32))
	valid := fmt.Sprintf("$argon2id$v=%d$m=64,t=1,p=1$%s$%s", argon2.Version, salt, key)
	if _, _, _, err := decodeHash(valid); err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]string{
		"empty":        "",
		"argon2i":      strings.Replace(valid, "argon2id", "argon2i", 1),
		"version":      strings.Replace(valid, "v=19", "v=16", 1),
		"memory":       strings.Replace(valid, "m=64", "m=4294967295", 1),
		"no passes":    strings.Replace(valid, "t=1", "t=0", 1),
		"no lanes":     strings.Replace(valid, "p=1", "p=0", 1),
		"extra option": strings.Replace(valid, "p=1", "p=1,x=1", 1),
		"extra part":   valid + "$",
		"short salt":   strings.Replace(valid, salt, b64(make([]byte, 7)), 1),
		"short key":    strings.Replace(valid, key, b64(make([]byte, 15)), 1),
		"no key":       strings.TrimSuffix(valid, key),
		"padding":      valid + "=",
	} {
		if _, _, _, err := decodeHash(s); err == nil {
			t.Errorf("%s: %q was accepted", name, s)
		}
	}
}

func TestHasherWaitsForASlotOnlyAsLongAsTheRequest(t *testing.T) {
	h := NewHasher(cheap)
	for range maxConcurrentHashes {
		h.slots <- struct{}{}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if _, err := h.Hash(ctx, "x"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v", err)
	}
}

func TestPasswordPolicy(t *testing.T) {
	for password, want := range map[string]bool{
		strings.Repeat("a", 11): false, strings.Repeat("a", 12): true, strings.Repeat("a", 256): true, strings.Repeat("a", 257): false,
		strings.Repeat("\u00e9", 11): false, strings.Repeat("\u00e9", 12): true, strings.Repeat("\U0001f512", 256): true, "": false,
	} {
		var v httpx.Validator
		CheckPassword(&v, "password", password)
		if got := v.Valid(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil)); got != want {
			t.Errorf("%d bytes: accepted = %v, want %v", len(password), got, want)
		}
	}
}

func TestTokens(t *testing.T) {
	seen := map[string]bool{}
	for range 1000 {
		token := NewToken()
		if seen[token] || !isToken(token) || len(token) != 43 {
			t.Fatalf("token %q", token)
		}
		seen[token] = true
	}
	good := NewToken()
	for _, s := range []string{"", good[1:], good + "A", good + "=", good[:42] + "!", strings.Repeat("A", 42) + "B", " " + good, good + "\n"} {
		if isToken(s) {
			t.Errorf("%q was accepted", s)
		}
	}
	if key := newAPIKeySecret(); !isAPIKeySecret(key) || isAPIKeySecret(key[1:]) || isAPIKeySecret(good) || isAPIKeySecret(strings.ToUpper(key[:4])+key[4:]) {
		t.Errorf("API key format check is wrong for %q", key[:visiblePrefixLength])
	}
	if !EqualSecrets("a", "a") || EqualSecrets("a", "b") || EqualSecrets("a", "") || EqualSecrets("a", "aa") {
		t.Error("EqualSecrets is wrong")
	}
}

func TestValidEmail(t *testing.T) {
	for s, want := range map[string]bool{
		"a@example.com": true, "a.b+c@sub.example.com": true, "o'neil@example.com": true, "root@localhost": true,
		"": false, "a": false, "a@": false, "@example.com": false, "a@b@c": false, "a b@example.com": false,
		"Ann <a@example.com>": false, "<a@example.com>": false, `"a b"@example.com`: false, "a@example.com ": false,
		"\u00e4@example.com": false, "a@ex\u0430mple.com": false, "a\x00@example.com": false,
		strings.Repeat("a", 243) + "@example.com": false,
	} {
		if got := ValidEmail(s); got != want {
			t.Errorf("ValidEmail(%q) = %v, want %v", s, got, want)
		}
	}
}

func TestPermissionTable(t *testing.T) {
	seen := map[Permission]bool{}
	for _, g := range Grants() {
		if seen[g.Permission] || g.Description == "" {
			t.Errorf("%s: repeated or without a description", g.Permission)
		}
		seen[g.Permission] = true
		if g.Operator == (len(g.Roles) > 0) {
			t.Errorf("%s must belong either to roles or to the operator", g.Permission)
		}
		if g.Operator && !g.SessionOnly {
			t.Errorf("%s concerns the installation, so an organisation's key must not hold it", g.Permission)
		}
		for _, r := range g.Roles {
			if !ValidRole(r) {
				t.Errorf("%s: unknown role %q", g.Permission, r)
			}
		}
	}
	for _, p := range []Permission{ActionApprove, CaseAcceptRisk, CaseAttestClosure} {
		g, ok := grantFor(p)
		if !ok || !g.SessionOnly || !slices.Equal(g.Roles, []Role{Admin, Approver}) {
			t.Errorf("%s = %+v, want a session-only permission of admin and approver", p, g)
		}
	}
}

// Whatever its role, and even if a bug set the operator flag, an API key holds no session-only permission.
func TestAPIKeyNeverHoldsASessionOnlyPermission(t *testing.T) {
	org, checked := uuid.NewV7(), 0
	for _, g := range Grants() {
		for _, role := range Roles() {
			for _, operator := range []bool{false, true} {
				key := Principal{APIKeyID: uuid.NewV7(), OrgID: org, Role: role, Operator: operator}
				mixed := key
				mixed.UserID = uuid.NewV7()
				if g.SessionOnly {
					checked++
					if key.Can(g.Permission) || mixed.Can(g.Permission) || slices.Contains(key.permissions(), g.Permission) {
						t.Errorf("a key with role %s holds %s", role, g.Permission)
					}
				}
				person := Principal{UserID: uuid.NewV7(), OrgID: org, Role: role, Operator: operator}
				want := slices.Contains(g.Roles, role) || g.Operator && operator
				if person.Can(g.Permission) != want {
					t.Errorf("a person with role %s, operator %v: %s = %v", role, operator, g.Permission, !want)
				}
				person.MustChangePassword = true
				if person.Can(g.Permission) {
					t.Errorf("a person with a temporary password holds %s", g.Permission)
				}
				if (Principal{UserID: uuid.NewV7(), Role: role}).Can(g.Permission) {
					t.Errorf("a person without an organisation holds %s through a role", g.Permission)
				}
			}
		}
		if (Principal{}).Can(g.Permission) {
			t.Errorf("the anonymous caller holds %s", g.Permission)
		}
	}
	if checked == 0 {
		t.Error("nothing was checked")
	}
	if (Principal{UserID: uuid.NewV7(), OrgID: org, Role: Admin, Operator: true}).Can("no.such") {
		t.Error("an unknown permission is granted")
	}
}

func TestRoutesRejectMissingDeclarations(t *testing.T) {
	for name, access := range map[string]Access{"none": {}, "unknown permission": Require("no.such")} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Error("the route was accepted")
				}
			}()
			New(Options{Clock: clock.Real{}}).NewRoutes().Handle("GET /x", access, http.NotFoundHandler())
		})
	}
}

func TestLimiter(t *testing.T) {
	clk := clock.NewFake(time.Unix(1000, 0))
	l := NewLimiter(clk, 3, 10*time.Second)
	allow := func(key string, want bool, wantWait time.Duration) {
		t.Helper()
		if wait, ok := l.Allow(key); ok != want || wait != wantWait {
			t.Errorf("Allow(%s) = %v, %v; want %v, %v", key, wait, ok, wantWait, want)
		}
	}
	for range 3 {
		allow("a", true, 0)
	}
	allow("a", false, 10*time.Second)
	allow("b", true, 0)
	clk.Advance(4 * time.Second)
	allow("a", false, 6*time.Second) // A refused attempt costs nothing.
	clk.Advance(6 * time.Second)
	allow("a", true, 0)
	allow("a", false, 10*time.Second)
	clk.Advance(-time.Hour)
	allow("a", false, 10*time.Second)
	clk.Advance(24 * time.Hour)
	for range 3 {
		allow("a", true, 0)
	}
	allow("a", false, 10*time.Second) // No more than the burst accumulates.
}

// Only the first refusal after an admitted attempt is announced, whatever the number of attempts.
func TestLimiterAnnouncesRefusalsOnce(t *testing.T) {
	clk := clock.NewFake(time.Unix(1000, 0))
	l := NewLimiter(clk, 1, 10*time.Second)
	for round := range 2 {
		for i, want := range []struct{ first, ok bool }{{false, true}, {true, false}, {false, false}, {false, false}} {
			if _, first, ok := l.take("a"); first != want.first || ok != want.ok {
				t.Errorf("round %d, attempt %d: first = %v, ok = %v, want %+v", round, i, first, ok, want)
			}
		}
		clk.Advance(10 * time.Second)
	}
}

func TestLimiterMemoryIsBounded(t *testing.T) {
	clk := clock.NewFake(time.Unix(1000, 0))
	l := NewLimiter(clk, 2, time.Minute)
	l.max = 10
	for range 2 {
		l.Allow("victim")
	}
	for i := range 100 {
		_, ok := l.Allow(fmt.Sprint("flood ", i))
		if want := i < 9+2; ok != want { // Nine of their own, then two from the shared bucket.
			t.Errorf("key %d allowed = %v, want %v", i, ok, want)
		}
	}
	if len(l.buckets) > l.max {
		t.Errorf("%d buckets", len(l.buckets))
	}
	if _, ok := l.Allow("victim"); ok {
		t.Error("a flood of keys reset another key's bucket")
	}
	clk.Advance(time.Hour)
	if _, ok := l.Allow("later"); !ok || len(l.buckets) != 1 {
		t.Errorf("full buckets were not forgotten: %d remain", len(l.buckets))
	}
}

func TestAddressKey(t *testing.T) {
	for a, want := range map[string]string{"192.0.2.1": "192.0.2.1", "2001:db8:1:2:3::4": "2001:db8:1:2::/64"} {
		if got := AddressKey(netip.MustParseAddr(a)); got != want {
			t.Errorf("AddressKey(%s) = %s, want %s", a, got, want)
		}
	}
}

// A sign-in that checked the old password must not create a session after the password was changed.
func TestLockUserDetectsAChangedPassword(t *testing.T) {
	db, ctx := testutil.NewDB(t), t.Context()
	hasher := NewHasher(cheap)
	hash, err := hasher.Hash(ctx, "canary-old-password")
	if err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	if err := db.Store.SystemTx(ctx, func(ctx context.Context, tx store.Tx) (err error) {
		id, _, err = CreateUser(ctx, tx, NewUser{Email: "a@example.com", DisplayName: "A", PasswordHash: hash}, time.Now())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	check := func(want bool) {
		t.Helper()
		if err := db.Store.SystemTx(ctx, func(ctx context.Context, tx store.Tx) error {
			ok, err := lockUser(ctx, tx, user{id: id, passwordHash: hash})
			if ok != want {
				t.Errorf("unchanged = %v, want %v", ok, want)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	check(true)
	db.ExecAdmin(t, `update users set disabled_at = now()`)
	check(false)
	db.ExecAdmin(t, `update users set disabled_at = null, password_hash = password_hash || 'x'`)
	check(false)
}

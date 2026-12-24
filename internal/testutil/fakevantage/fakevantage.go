// Package fakevantage gives tests an installation with organisations and vantage points. The vantage points have real keys,
// which are on the ledgers, and use the real leasing and acceptance of internal/checks. What they observe is either
// scripted by the test or the result of a real recipe in a fakenet.Network. Only test files may import it.
package fakevantage

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"log/slog"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/policy"
	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/secrets"
	"github.com/Mohith-c7/quittance/internal/store"
	"github.com/Mohith-c7/quittance/internal/tenancy"
	"github.com/Mohith-c7/quittance/internal/testutil"
	"github.com/Mohith-c7/quittance/pkg/verifier"
)

// Version is what the vantage points say that they run.
const Version = "v0.0.0-test"

// Installation is what a server works on.
type Installation struct {
	T      testing.TB
	DB     *testutil.DB
	Clock  *clock.Fake
	Ledger *ledger.Ledger
	Checks *checks.Service
	// Logs has what the services have logged.
	Logs *Buffer
	// vantages are those that Enrol has added.
	vantages []*Vantage
}

// Buffer is a bytes.Buffer that is safe for concurrent use.
type Buffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *Buffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *Buffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// New returns an installation without organisations, whose runs have no authority and no handler yet.
func New(t testing.TB) *Installation {
	t.Helper()
	i := &Installation{T: t, DB: testutil.NewDB(t), Clock: clock.NewFake(time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)), Logs: &Buffer{}}
	master, err := secrets.ParseMasterKey(testutil.MasterKey('m'))
	i.must(err)
	i.Ledger = ledger.New(i.Clock, master, i.Logger())
	i.Checks = i.NewChecks(i.Clock)
	return i
}

// Logger writes to Logs.
func (i *Installation) Logger() *slog.Logger {
	return slog.New(slog.NewTextHandler(i.Logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

// NewChecks returns another service for the same database, as a second server has one.
func (i *Installation) NewChecks(clk clock.Clock) *checks.Service {
	i.T.Helper()
	registry, err := recipes.NewRegistry(recipes.All()...)
	i.must(err)
	return checks.New(checks.Options{Store: i.DB.Store, Clock: clk, Ledger: i.Ledger, Recipes: registry, Logger: i.Logger()})
}

func (i *Installation) must(err error) {
	i.T.Helper()
	if err != nil {
		i.T.Fatal(err)
	}
}

// Context ends with the test, or after a minute.
func (i *Installation) Context() context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	i.T.Cleanup(cancel)
	return ctx
}

// Write runs fn in a transaction that holds the lock of the ledger.
func (i *Installation) Write(orgID uuid.UUID, fn func(context.Context, store.Tx, *ledger.Writer) error) error {
	return i.DB.Store.TenantTx(i.Context(), orgID, func(ctx context.Context, tx store.Tx) error {
		w, err := i.Ledger.Lock(ctx, tx, orgID)
		if err != nil {
			return err
		}
		return fn(ctx, tx, w)
	})
}

// NewOrg creates an organisation with a ledger and a policy. change can be nil.
func (i *Installation) NewOrg(change func(*policy.Settings)) uuid.UUID {
	i.T.Helper()
	orgID := uuid.NewV7()
	i.must(i.Write(orgID, func(ctx context.Context, tx store.Tx, w *ledger.Writer) error {
		if _, err := tx.Exec(ctx, `insert into organizations (id, slug, name, created_at) values ($1, $2, 'Org', $3)`,
			orgID, "o"+orgID.String()[24:], i.Clock.Now()); err != nil {
			return err
		}
		if _, err := w.Genesis(ctx, evidence.SystemActor()); err != nil {
			return err
		}
		if err := policy.Create(ctx, tx, w, orgID, evidence.SystemActor()); err != nil {
			return err
		}
		for _, v := range i.vantages { // As the server does.
			if !v.revoked {
				if err := v.append(ctx, w, evidence.KeyVantageEnrolled); err != nil {
					return err
				}
			}
		}
		return nil
	}))
	if change != nil {
		i.ChangePolicy(orgID, change)
	}
	return orgID
}

// ChangePolicy puts another policy in force.
func (i *Installation) ChangePolicy(orgID uuid.UUID, change func(*policy.Settings)) {
	i.T.Helper()
	i.must(i.Write(orgID, func(ctx context.Context, tx store.Tx, w *ledger.Writer) error {
		current, err := policy.Get(ctx, tx, orgID)
		if err != nil {
			return err
		}
		next := current.Settings
		change(&next)
		_, _, err = policy.Change(ctx, tx, w, orgID, evidence.SystemActor(), current.Version, next)
		return err
	}))
}

// Vantage is a vantage point.
type Vantage struct {
	i          *Installation
	ID         uuid.UUID
	Name       string
	Class      evidence.OperatorClass
	Key        ed25519.PrivateKey
	Credential string // Empty for the built-in one.
	// ClockOffset is its clock minus that of the installation.
	ClockOffset time.Duration
	revoked     bool
}

// Enrol adds a vantage point to the installation and to the ledger of every organisation that exists.
func (i *Installation) Enrol(name string, class evidence.OperatorClass) *Vantage {
	i.T.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	i.must(err)
	v := &Vantage{i: i, ID: uuid.NewV7(), Name: name, Class: class, Key: key}
	var hash []byte
	if class == evidence.Operator {
		v.Credential = rand.Text()
		sum := sha256.Sum256([]byte(v.Credential))
		hash = sum[:]
	}
	_, err = i.DB.Pool.Exec(i.Context(), `
		insert into vantages (id, name, operator_class, public_key, credential_hash, enrolled_at) values ($1, $2, $3, $4, $5, $6)`,
		v.ID, name, string(class), []byte(v.public()), hash, i.Clock.Now())
	i.must(err)
	v.record(evidence.KeyVantageEnrolled)
	i.vantages = append(i.vantages, v)
	return v
}

// EnrolThree adds three vantage points, one of them built in.
func (i *Installation) EnrolThree() []*Vantage {
	i.T.Helper()
	return []*Vantage{i.Enrol("core", evidence.BuiltIn), i.Enrol("vp-frankfurt", evidence.Operator), i.Enrol("vp-mumbai", evidence.Operator)}
}

func (v *Vantage) public() ed25519.PublicKey { return v.Key.Public().(ed25519.PublicKey) }

func (v *Vantage) record(event evidence.KeyEventType) {
	v.i.T.Helper()
	orgs, err := tenancy.OrganizationIDs(v.i.Context(), v.i.DB.Store)
	v.i.must(err)
	for _, orgID := range orgs {
		v.i.must(v.i.Write(orgID, func(ctx context.Context, _ store.Tx, w *ledger.Writer) error { return v.append(ctx, w, event) }))
	}
}

func (v *Vantage) append(ctx context.Context, w *ledger.Writer, event evidence.KeyEventType) error {
	_, err := w.Append(ctx, evidence.SystemActor(), func(_ context.Context, h evidence.EntryHeader) (evidence.LedgerPredicate, error) {
		return &evidence.KeyEvent{EntryHeader: h, Event: event, Key: evidence.VantageKey(v.public(), evidence.ID(v.ID), v.Class)}, nil
	})
	return err
}

// Revoke revokes the vantage point in the installation and on every ledger.
func (v *Vantage) Revoke() {
	v.i.T.Helper()
	v.RevokeBeforeLedgers()
	v.record(evidence.KeyVantageRevoked)
}

// RevokeBeforeLedgers is the state between the two steps of Revoke.
func (v *Vantage) RevokeBeforeLedgers() {
	v.i.T.Helper()
	v.revoked = true
	_, err := v.i.DB.Pool.Exec(v.i.Context(), `update vantages set revoked_at = $2 where id = $1`, v.ID, v.i.Clock.Now())
	v.i.must(err)
}

// Report is what it says when it asks for work.
func (v *Vantage) Report() checks.Report {
	return checks.Report{Clock: v.i.Clock.Now().Add(v.ClockOffset), AgentVersion: Version, Families: []string{"ipv4"}}
}

// Lease asks for work and returns nil if there is none.
func (v *Vantage) Lease() *checks.Job {
	v.i.T.Helper()
	job, err := v.i.Checks.Lease(v.i.Context(), v.ID, v.Report())
	v.i.must(err)
	return job
}

// MustLease is Lease for a test that expects work.
func (v *Vantage) MustLease() checks.Job {
	v.i.T.Helper()
	job := v.Lease()
	if job == nil {
		v.i.T.Fatalf("%s gets no job", v.Name)
	}
	return *job
}

// Result returns the result of a recipe that ended now with this reason, without facts.
func (v *Vantage) Result(reason recipes.Reason) recipes.Result {
	outcome, ok := recipes.OutcomeOf(reason)
	if !ok {
		v.i.T.Fatalf("unknown reason %q", reason)
	}
	now := v.i.Clock.Now().Add(v.ClockOffset)
	return recipes.Result{
		Outcome: outcome, OutcomeReason: reason, Control: recipes.Control{Resolver: "192.0.2.53:53", Resolved: true},
		Netguard: "enforced", StartedAt: now, FinishedAt: now,
	}
}

// Observe runs the recipe of a job.
func (v *Vantage) Observe(env *recipes.Env, job checks.Job) recipes.Result {
	v.i.T.Helper()
	registry, err := recipes.NewRegistry(recipes.All()...)
	v.i.must(err)
	recipe, ok := registry.Lookup(job.Recipe.ID, job.Recipe.Version)
	if !ok {
		v.i.T.Fatalf("no recipe %v", job.Recipe)
	}
	result, err := recipe.Run(v.i.Context(), env, job.Target, job.Params)
	v.i.must(err)
	return result
}

// Sign returns the signed envelope for a result. change can be nil; it can falsify what is signed.
func (v *Vantage) Sign(job checks.Job, result recipes.Result, change func(*evidence.Observation)) []byte {
	v.i.T.Helper()
	o, err := job.Observation(result, Version)
	v.i.must(err)
	if change != nil {
		change(o)
	}
	env, err := evidence.Sign(o, v.Key)
	v.i.must(err)
	return env.Bytes()
}

// Answer sends the result of a job.
func (v *Vantage) Answer(job checks.Job, result recipes.Result) error {
	v.i.T.Helper()
	return v.i.Checks.Accept(v.i.Context(), v.ID, v.Sign(job, result, nil))
}

// Work leases one job and answers it with the reason.
func (v *Vantage) Work(reason recipes.Reason) checks.Job {
	v.i.T.Helper()
	job := v.MustLease()
	v.i.must(v.Answer(job, v.Result(reason)))
	return job
}

// Entries returns the ledger of an organisation.
func (i *Installation) Entries(orgID uuid.UUID) (entries []ledger.Entry) {
	i.T.Helper()
	i.must(i.DB.Store.TenantTx(i.Context(), orgID, func(ctx context.Context, tx store.Tx) error {
		head, err := ledger.ReadHead(ctx, tx, orgID)
		if err != nil {
			return err
		}
		return ledger.ReadRange(ctx, tx, orgID, 1, head.Seq, func(e ledger.Entry) error {
			entries = append(entries, e)
			return nil
		})
	}))
	return entries
}

// Pack makes an evidence pack of the whole ledger from what is stored, and returns the fingerprint of its first key.
func (i *Installation) Pack(orgID uuid.UUID) (pack []byte, trusted evidence.Digest) {
	i.T.Helper()
	src := evidence.PackSource{OrgID: evidence.ID(orgID), FromSeq: 1}
	for _, e := range i.Entries(orgID) {
		src.Ledger = append(src.Ledger, e.Envelope)
		if genesis, ok := e.Predicate.(*evidence.KeyEvent); ok && genesis.Event == evidence.KeyGenesis {
			trusted = genesis.Key.Fingerprint
		}
	}
	src.ToSeq = uint64(len(src.Ledger))
	i.must(i.Write(orgID, func(ctx context.Context, _ store.Tx, w *ledger.Writer) error {
		c, _, err := w.Checkpoint(ctx)
		src.Checkpoint = c.Envelope
		return err
	}))
	i.must(i.DB.Store.TenantTx(i.Context(), orgID, func(ctx context.Context, tx store.Tx) error {
		src.Observation = func(d evidence.Digest) (raw []byte, err error) {
			err = tx.QueryRow(ctx, `select envelope from observations where org_id = $1 and envelope_digest = $2`, orgID, d[:]).Scan(&raw)
			return raw, err
		}
		p, err := evidence.BuildPack(src)
		if err != nil {
			return err
		}
		pack, err = p.Marshal()
		return err
	}))
	return pack, trusted
}

// Verify checks the ledger of an organisation as the recipient of a pack does.
func (i *Installation) Verify(orgID uuid.UUID) *verifier.Result {
	i.T.Helper()
	pack, trusted := i.Pack(orgID)
	result, err := verifier.Verify(pack, verifier.Options{TrustedKey: &trusted})
	i.must(err)
	return result
}

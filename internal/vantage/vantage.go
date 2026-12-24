// Package vantage has the vantage points of the installation: how an operator enrols and revokes them, the protocol that
// they speak with the server, and the program that each of them runs.
//
// Service is the side of the server. It owns `vantages` and `vantage_enrolment_tokens`; internal/checks leases the jobs and
// accepts the results. Agent is the other side: the loop that takes jobs, runs their recipes and signs what they observe.
// `quittance vantage` runs it against a server over HTTP (Remote), and the server runs one itself (BuiltIn).
//
// # Keys
//
// A vantage point has one key for as long as it exists. The table says which keys the installation accepts at once; what an
// organisation's evidence may rest on is decided by the key events on its ledger. A transaction writes to one ledger only, so
// the ledgers follow the table one after the other. Sync brings one of them up to date, whatever it has missed. It runs
// after each change, in the transaction that creates an organisation, and again and again in the scheduler, so neither a
// crash nor an organisation that is created meanwhile leaves a gap. Until a ledger has caught up, internal/checks counts only
// the vantage points on which table and ledger agree.
package vantage

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Mohith-c7/quittance/internal/audit"
	"github.com/Mohith-c7/quittance/internal/auth"
	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/secrets"
	"github.com/Mohith-c7/quittance/internal/store"
)

const (
	// The prefixes let people and secret scanners recognise the secrets.
	tokenPrefix      = "qtv_"
	credentialPrefix = "qtc_"

	tokenLifetime     = time.Hour
	challengeLifetime = 5 * time.Minute
	challengeSize     = 32

	// builtInName is the name of the vantage point inside the server.
	builtInName = "core"
)

var (
	errNameTaken = errors.New("a vantage point or an unused token has this name")
	errToken     = errors.New("the enrolment token is unknown, used or expired, or its operator is locked out")
	errProof     = errors.New("the signature over the challenge is not valid")
	errKeyUsed   = errors.New("the key belongs or belonged to another vantage point")
	errNotFound  = errors.New("there is no such vantage point")
	errBuiltIn   = errors.New("the vantage point inside the server cannot be revoked")
)

// Options are what the service needs.
type Options struct {
	Store  *store.Store
	Clock  clock.Clock
	Ledger *ledger.Ledger
	Checks *checks.Service
	// Master encrypts the key of the vantage point inside the server.
	Master *secrets.MasterKey
	Logger *slog.Logger
}

// Service is the side of the server.
type Service struct {
	st     *store.Store
	clk    clock.Clock
	ledger *ledger.Ledger
	checks *checks.Service
	master *secrets.MasterKey
	logger *slog.Logger
}

// New returns the service.
func New(o Options) *Service {
	return &Service{st: o.Store, clk: o.Clock, ledger: o.Ledger, checks: o.Checks, master: o.Master, logger: o.Logger}
}

// now is the time of the clock in the precision of the database.
func (s *Service) now() time.Time { return s.clk.Now().Round(0).UTC().Truncate(time.Microsecond) }

// inOrg runs fn in the organisation, whose audit log it can then write to, or without one if orgID is Nil.
func (s *Service) inOrg(ctx context.Context, orgID uuid.UUID, fn func(context.Context, store.Tx) error) error {
	if orgID == uuid.Nil() {
		return s.st.SystemTx(ctx, fn)
	}
	return s.st.TenantTx(ctx, orgID, fn)
}

func hashSecret(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}

// createToken makes a token with which one vantage point can enrol under the name. It is stored as a hash, so the answer is
// the only place where it ever appears.
func (s *Service) createToken(ctx context.Context, operator auth.Principal, name string) (token string, expires time.Time, err error) {
	token = tokenPrefix + auth.NewToken()
	now := s.now()
	expires = now.Add(tokenLifetime)
	err = s.inOrg(ctx, operator.OrgID, func(ctx context.Context, tx store.Tx) error {
		// Two requests for one name would otherwise not see each other.
		if err := lockNames(ctx, tx); err != nil {
			return err
		}
		taken, err := nameTaken(ctx, tx, name, now)
		if err != nil {
			return err
		}
		if taken {
			return errNameTaken
		}
		if err := insertToken(ctx, tx, name, hashSecret(token), operator, now, expires); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			OrgID: operator.OrgID, At: now, Action: audit.VantageTokenCreated, ActorID: operator.UserID,
			Details: map[string]string{"name": name},
		})
	})
	return token, expires, err
}

// challenge gives the holder of a token the nonce to sign. The last one counts.
func (s *Service) challenge(ctx context.Context, token string) (nonce []byte, expires time.Time, err error) {
	nonce = make([]byte, challengeSize)
	rand.Read(nonce) // It never fails: see its documentation.
	now := s.now()
	expires = now.Add(challengeLifetime)
	err = s.st.SystemTx(ctx, func(ctx context.Context, tx store.Tx) error {
		return setChallenge(ctx, tx, hashSecret(token), nonce, expires, now)
	})
	return nonce, expires, err
}

// enrolment is what a vantage point needs after it has enrolled.
type enrolment struct {
	ID         uuid.UUID
	Name       string
	Credential string
}

// enrol adds a vantage point if the token is good and the signature shows that the caller has the private key. A token works
// once: if the answer is lost, the operator revokes the vantage point and makes another token.
func (s *Service) enrol(ctx context.Context, token string, key ed25519.PublicKey, signature []byte) (enrolment, error) {
	hash := hashSecret(token)
	var orgID uuid.UUID
	if err := s.st.SystemTx(ctx, func(ctx context.Context, tx store.Tx) (err error) {
		orgID, err = orgOfToken(ctx, tx, hash)
		return err
	}); err != nil {
		return enrolment{}, err
	}
	e := enrolment{ID: uuid.NewV7(), Credential: credentialPrefix + auth.NewToken()}
	err := s.inOrg(ctx, orgID, func(ctx context.Context, tx store.Tx) error {
		now := s.now()
		t, err := lockToken(ctx, tx, hash, now)
		if err != nil {
			return err
		}
		if t.challenge == nil || !now.Before(*t.challengeExpires) || !ed25519.Verify(key, enrolmentMessage(t.challenge, token, key), signature) {
			return errProof
		}
		e.Name = t.name
		if err := insertVantage(ctx, tx, e.ID, e.Name, evidence.Operator, key, hashSecret(e.Credential), nil, now); err != nil {
			return err
		}
		if err := useToken(ctx, tx, t.id, e.ID, now); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			OrgID: orgID, At: now, Action: audit.VantageEnrolled, TargetType: audit.TargetVantage, TargetID: e.ID,
			Details: map[string]string{"name": e.Name, "keyFingerprint": evidence.FormatFingerprint(evidence.Fingerprint(key))},
		})
	})
	if err != nil {
		return enrolment{}, err
	}
	s.logger.InfoContext(ctx, "a vantage point has enrolled", "vantage_id", e.ID.String(), "name", e.Name)
	s.syncAll(ctx)
	return e, nil
}

// revoke ends a vantage point for good. Its credential and key stop working with the first transaction; the ledgers follow.
func (s *Service) revoke(ctx context.Context, operator auth.Principal, id uuid.UUID) error {
	err := s.inOrg(ctx, operator.OrgID, func(ctx context.Context, tx store.Tx) error {
		v, err := lockVantage(ctx, tx, id)
		switch {
		case err != nil:
			return err
		case v.Class == evidence.BuiltIn:
			return errBuiltIn
		case v.RevokedAt != nil:
			return nil
		}
		now := s.now()
		if err := setRevoked(ctx, tx, id, operator.UserID, now); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			OrgID: operator.OrgID, At: now, Action: audit.VantageRevoked, ActorID: operator.UserID, TargetType: audit.TargetVantage, TargetID: id,
			Details: map[string]string{"name": v.Name, "keyFingerprint": evidence.FormatFingerprint(evidence.Fingerprint(v.PublicKey))},
		})
	})
	if err != nil {
		return err
	}
	s.syncAll(ctx)
	return nil
}

// OpenBuiltIn returns the id and the key of the vantage point inside the server, which it makes at the first start. The key is
// in the database, encrypted, so that all servers of an installation, and every start, are the same vantage point.
//
// A key that cannot be opened is no reason to stop, because nothing depends on it but new observations: the vantage point is
// revoked and replaced by a new one. The ledger keys, which cannot be replaced like this, are checked before.
func (s *Service) OpenBuiltIn(ctx context.Context) (id uuid.UUID, key ed25519.PrivateKey, err error) {
	err = s.st.SystemTx(ctx, func(ctx context.Context, tx store.Tx) error {
		if err := lockNames(ctx, tx); err != nil {
			return err
		}
		now := s.now()
		v, ciphertext, err := builtIn(ctx, tx)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err == nil {
			if key, err = s.openKey(v, ciphertext); err == nil {
				id = v.ID
				return nil
			}
			s.logger.WarnContext(ctx, "the key of the vantage point inside the server cannot be used; it is revoked and replaced",
				"vantage_id", v.ID.String(), "error", err.Error())
			if err := setRevoked(ctx, tx, v.ID, uuid.Nil(), now); err != nil {
				return err
			}
		}
		id = uuid.NewV7()
		if _, key, err = ed25519.GenerateKey(rand.Reader); err != nil {
			return fmt.Errorf("generate the key of a vantage point: %w", err)
		}
		if ciphertext, err = s.master.Encrypt(key.Seed(), builtInKeyLocation(id)); err != nil {
			return fmt.Errorf("encrypt the key of a vantage point: %w", err)
		}
		return insertVantage(ctx, tx, id, builtInName, evidence.BuiltIn, publicOf(key), nil, ciphertext, now)
	})
	return id, key, err
}

func builtInKeyLocation(id uuid.UUID) secrets.Location {
	return secrets.Location{Table: "vantages", Column: "encrypted_private_key", RowID: id}
}

func (s *Service) openKey(v checks.Vantage, ciphertext []byte) (ed25519.PrivateKey, error) {
	seed, err := s.master.Decrypt(ciphertext, builtInKeyLocation(v.ID))
	if err != nil {
		return nil, err
	}
	if len(seed) != ed25519.SeedSize {
		return nil, errors.New("the key has the wrong length")
	}
	key := ed25519.NewKeyFromSeed(seed)
	if !publicOf(key).Equal(v.PublicKey) {
		return nil, errors.New("the private key does not belong to the public key")
	}
	return key, nil
}

func publicOf(key ed25519.PrivateKey) ed25519.PublicKey { return key.Public().(ed25519.PublicKey) }

const uniqueViolation = "23505"

// vantageConflict says in our words why a vantage point cannot be added.
func vantageConflict(err error) error {
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == uniqueViolation {
		switch pgErr.ConstraintName {
		case "vantages_public_key_key":
			return errKeyUsed
		case "vantages_active_name_key":
			return errNameTaken
		}
	}
	return fmt.Errorf("add vantage point: %w", err)
}

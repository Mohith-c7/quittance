package vantage

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/recipes"
)

// An operator need not belong to an organisation. Everything about a vantage point works for one, and is in the log without one.
func TestQAOperatorWithoutAnOrganisation(t *testing.T) {
	e := newEnv(t)
	e.operator.OrgID = uuid.Nil()
	id := e.enrolRemote("vp-lone")
	if err := e.svc.revoke(e.Context(), e.operator, id.ID); err != nil {
		t.Fatal(err)
	}
	if got := e.count(`select string_agg(action, ' ' order by occurred_at, id) from audit_events where org_id is null and action like 'vantage.%'`); got != "vantage.token_created vantage.enrolled vantage.revoked" {
		t.Errorf("audit events = %s", got)
	}
	if got := strings.Join(e.events(e.org), ", "); got != "vantage_enrolled vantage, vantage_revoked user" {
		t.Errorf("events = %s", got)
	}
	e.Verify(e.org)
}

// A token is good for less than an hour and a challenge for less than five minutes, to the microsecond.
func TestQAEndOfTokenAndChallenge(t *testing.T) {
	e := newEnv(t)
	server := e.remote("")
	attempt := func(token string, wait time.Duration) error {
		t.Helper()
		var c challengeResponse
		if err := server.send(e.Context(), pathChallenges, challengeRequest{token}, &c); err != nil {
			return err
		}
		e.Clock.Advance(wait)
		return server.send(e.Context(), pathEnrolments, signEnrolment(newKey(t), token, c.Challenge), &enrolmentResponse{})
	}
	token := e.token("vp-a")
	wantCode(t, "challenge that has just ended", attempt(token, challengeLifetime), codeProofInvalid)
	e.Clock.Advance(tokenLifetime - 2*challengeLifetime)
	if err := attempt(token, challengeLifetime-time.Microsecond); err != nil {
		t.Errorf("in the last moment of token and challenge: %v", err)
	}
	token = e.token("vp-b")
	e.Clock.Advance(tokenLifetime - time.Minute)
	wantCode(t, "token that ends after the challenge was given", attempt(token, time.Minute), codeTokenInvalid)
	// The name is free again.
	e.token("vp-b")
}

// Revocations and enrolments at the same time, in several servers, leave ledgers that agree with the table and verify.
func TestQAConcurrentChangesOfVantagePoints(t *testing.T) {
	e := newEnv(t)
	orgs := []uuid.UUID{e.org, e.NewOrg(nil), e.NewOrg(nil)}
	var old []Identity
	for i := range 4 {
		old = append(old, e.enrolRemote(fmt.Sprintf("old-%d", i)))
	}
	var tokens []string
	for i := range 4 {
		tokens = append(tokens, e.token(fmt.Sprintf("new-%d", i)))
	}
	e.Clock.Advance(2 * time.Minute)
	second := e.newService('m')
	var wg sync.WaitGroup
	for i := range 4 {
		wg.Go(func() {
			if err := []*Service{e.svc, second}[i%2].revoke(e.Context(), e.operator, old[i].ID); err != nil {
				t.Errorf("revoke: %v", err)
			}
		})
		path := e.stateFile()
		wg.Go(func() {
			if _, err := Enrol(e.Context(), e.server, tokens[i], path, e.Logger()); err != nil {
				t.Errorf("enrol: %v", err)
			}
		})
	}
	for _, org := range orgs {
		wg.Go(func() {
			if err := second.Sync(e.Context(), org); err != nil {
				t.Errorf("sync: %v", err)
			}
		})
	}
	wg.Wait()
	for _, org := range orgs {
		if err := e.svc.Sync(e.Context(), org); err != nil {
			t.Fatal(err)
		}
		if got := len(e.events(org)); got != 4+4+4 {
			t.Errorf("%d key events, want 12", got)
		}
		e.Verify(org)
	}
}

// What a revoked vantage point has leased before is worth nothing after, over HTTP too.
func TestQARevokedDuringAJob(t *testing.T) {
	e := newEnv(t)
	id := e.enrolRemote("vp-a")
	run := e.newRun("www.example.com")
	remote := e.remote(id.Credential)
	job, err := remote.Lease(e.Context(), e.report())
	if err != nil || job == nil {
		t.Fatalf("lease = %v, %v", job, err)
	}
	envelope := e.sign(id, *job, recipes.ReasonConnectionRefused)
	if err := e.svc.revoke(e.Context(), e.operator, id.ID); err != nil {
		t.Fatal(err)
	}
	for what, err := range map[string]error{
		"accept": remote.Accept(e.Context(), envelope), "return": remote.Return(e.Context(), *job),
	} {
		if !errors.Is(err, checks.ErrUnknownVantage) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if err := e.Checks.Sweep(e.Context(), e.org); err != nil {
		t.Fatal(err)
	}
	if got := e.count(fmt.Sprintf(`select concat_ws(' ', verdict, reason, eligible_vantages, (select count(*) from observations)) from runs where id = '%s'`, run)); got != "inconclusive insufficient_vantages 0 0" {
		t.Errorf("run = %s", got)
	}
}

// Requests of vantage points that no program of ours sends get an answer in the 400s and never a failure of the server.
func TestQAOddRequests(t *testing.T) {
	e := newEnv(t)
	id := e.enrolRemote("vp-a")
	remote := e.remote(id.Credential)
	for path, bodies := range map[string][]string{
		pathLeases: {
			``, `null`, `[]`, `{}`, `{"clock":"2026-12-24T09:00:00Z"}`, `{"clock":"0001-01-01T00:00:00Z","agentVersion":"v1","addressFamilies":[]}`,
			`{"clock":"9999-12-31T23:59:59Z","agentVersion":"v1","addressFamilies":["ipv4"]}`, `{"clock":"2026-12-24T09:00:00Z","agentVersion":"a\u0000b","addressFamilies":[]}`,
			`{"clock":"2026-12-24T09:00:00Z","agentVersion":"v1","addressFamilies":["ipv4","ipv4"]}`, `{"clock":"2026-12-24T09:00:00Z","agentVersion":"v1","addressFamilies":[],"vantageId":"x"}`,
		},
		pathLeaseReturns: {``, `{}`, `{"organizationId":"00000000-0000-0000-0000-000000000000","jobId":"00000000-0000-0000-0000-000000000000"}`, `{"organizationId":"x","jobId":"y"}`},
		pathObservations: {``, `null`, `{}`, `"text"`, `{"payloadType":"application/vnd.in-toto+json","payload":"","signatures":[]}`, strings.Repeat("[", 100_000)},
		pathChallenges:   {`{"token":"\u0000"}`, `{"token":""}`},
		pathEnrolments:   {`{"token":"x","publicKey":"","signature":""}`, `{"token":"x","publicKey":"!!","signature":"AA=="}`},
	} {
		for _, body := range bodies {
			err := remote.post(e.Context(), path, []byte(body), nil)
			if answer, ok := errors.AsType[*answerError](err); !ok || answer.status < 400 || answer.status >= http.StatusInternalServerError || answer.code == "" {
				t.Errorf("%s %.80s: %v", path, body, err)
			}
		}
	}
	if job, err := remote.Lease(e.Context(), e.report()); job != nil || err != nil {
		t.Errorf("a good request after that: %v, %v", job, err)
	}
}

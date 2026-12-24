package vantage

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/auth"
	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/recipes/netguard"
)

// remoteLimits bound a request to the server. The largest answer is a job, whose parameters have at most 8 KiB.
var remoteLimits = netguard.Limits{
	ConnectTimeout: 5 * time.Second, TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: callTimeout,
	MaxResponseBytes: 64 << 10, MaxDecompressedBytes: 64 << 10,
}

// Remote is the server as a remote vantage point sees it. With a credential it is a Source.
type Remote struct {
	base       *url.URL
	client     *http.Client
	credential string
}

// NewRemote returns the server at the URL, which must use https unless the server is on this machine. credential is empty for a
// vantage point that has yet to enrol.
func NewRemote(server *url.URL, credential string) (*Remote, error) {
	client, err := netguard.NewVantageServerClient(server, remoteLimits)
	if err != nil {
		return nil, err
	}
	return &Remote{base: server, client: client, credential: credential}, nil
}

// answerError is an answer that is not a success.
type answerError struct {
	status int
	// code is that of the problem document, or empty if it is something else, for example the error page of a proxy.
	code string
}

func (e *answerError) Error() string {
	if e.code == "" {
		return fmt.Sprintf("the answer has the status %d and does not come from a Quittance server", e.status)
	}
	return fmt.Sprintf("the server answers %d %s", e.status, e.code)
}

// post sends JSON and decodes the answer into out unless that is nil.
func (c *Remote) post(ctx context.Context, path string, body []byte, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base.JoinPath(path).String(), bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("make a request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.credential != "" {
		req.Header.Set("Authorization", "Bearer "+c.credential)
	}
	res, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("reach the server: %w", err)
	}
	defer res.Body.Close()
	answer, err := io.ReadAll(res.Body)
	if err != nil {
		return fmt.Errorf("read the answer of the server: %w", err)
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		var problem struct {
			Code string `json:"code"`
		}
		if res.Header.Get("Content-Type") != "application/problem+json" || json.Unmarshal(answer, &problem) != nil || !isCode(problem.Code) {
			problem.Code = ""
		}
		return &answerError{res.StatusCode, problem.Code}
	}
	if out == nil {
		return nil
	}
	if json.Unmarshal(answer, out) != nil {
		return errors.New("the answer of the server cannot be read")
	}
	return nil
}

// isCode keeps anything but a code out of the log.
func isCode(s string) bool {
	for _, c := range []byte(s) {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' {
			return false
		}
	}
	return s != "" && len(s) <= 64
}

func (c *Remote) send(ctx context.Context, path string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return fmt.Errorf("encode a request: %w", err)
	}
	return c.known(c.post(ctx, path, body, out))
}

// known turns the answers that mean something to an Agent into the errors of internal/checks.
func (c *Remote) known(err error) error {
	answer, ok := errors.AsType[*answerError](err)
	switch {
	case !ok:
		return err
	case answer.code == auth.CodeUnauthenticated:
		return checks.ErrUnknownVantage
	case answer.code == codeClock:
		return checks.ErrClock
	}
	if _, refused := refusals[checks.RefusalCode(answer.code)]; refused {
		return &checks.Refusal{Code: checks.RefusalCode(answer.code), Detail: "the server does not accept the observation"}
	}
	return err
}

// Lease implements Source.
func (c *Remote) Lease(ctx context.Context, r checks.Report) (*checks.Job, error) {
	var out leaseResponse
	if err := c.send(ctx, pathLeases, leaseRequest{
		Clock: r.Clock, AgentVersion: r.AgentVersion, AddressFamilies: append([]string{}, r.Families...), Busy: r.Busy, // Never null.
	}, &out); err != nil {
		return nil, err
	}
	if out.Job == nil {
		return nil, nil
	}
	j := out.Job
	return &checks.Job{
		ID: j.ID, RunID: j.RunID, OrgID: j.OrganizationID, VantageID: j.VantageID, Recipe: j.Recipe, Params: j.Params,
		Target: j.Target, Attempt: j.Attempt, LeaseExpiresAt: j.LeaseExpiresAt,
	}, nil
}

// Accept implements Source.
func (c *Remote) Accept(ctx context.Context, envelope []byte) error {
	return c.known(c.post(ctx, pathObservations, envelope, nil))
}

// Return implements Source.
func (c *Remote) Return(ctx context.Context, job checks.Job) error {
	return c.send(ctx, pathLeaseReturns, leaseReturn{OrganizationID: job.OrgID, JobID: job.ID, Attempt: job.Attempt}, nil)
}

// enrol makes the holder of the key a vantage point of the server.
func (c *Remote) enrol(ctx context.Context, token string, key ed25519.PrivateKey) (enrolment, error) {
	var challenge challengeResponse
	if err := c.send(ctx, pathChallenges, challengeRequest{token}, &challenge); err != nil {
		return enrolment{}, err
	}
	if len(challenge.Challenge) != challengeSize {
		return enrolment{}, errors.New("the server has sent a challenge of the wrong length")
	}
	public := publicOf(key)
	var out enrolmentResponse
	if err := c.send(ctx, pathEnrolments, enrolmentRequest{
		Token: token, PublicKey: []byte(public), Signature: ed25519.Sign(key, enrolmentMessage(challenge.Challenge, token, public)),
	}, &out); err != nil {
		return enrolment{}, err
	}
	if out.VantageID == uuid.Nil() || out.Credential == "" {
		return enrolment{}, errors.New("the server has not said what it enrolled")
	}
	return enrolment{ID: out.VantageID, Name: out.Name, Credential: out.Credential}, nil
}

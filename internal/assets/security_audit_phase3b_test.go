package assets_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/checks"
	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/ledger"
	"github.com/Mohith-c7/quittance/internal/policy"
	"github.com/Mohith-c7/quittance/internal/recipes"
	"github.com/Mohith-c7/quittance/internal/store"
)

// An organisation that has lost a domain must lose the right to probe its hosts, whatever policy its own admin sets
// (threat model, N2 and N3; requirement E3.3). ADR 0013 promises about 26 hours. These settings are all within the limits of
// the API. After the domain has been proven once, every vantage point answers every check with "the record is not there".
func TestAuditALostDomainCannotBeKeptWithThePolicy(t *testing.T) {
	const days = 5
	for name, c := range map[string]struct {
		change  func(*policy.Settings)
		fillers int
	}{
		"control: the default policy": {func(*policy.Settings) {}, 0},
		"a quorum that nobody can reach": {func(s *policy.Settings) {
			s.Policy.QuorumM, s.Policy.QuorumN = 25, 25
		}, 0},
		"a quota that other domains use up": {func(s *policy.Settings) {
			s.Quotas.MaxRunsPerHour = 1
		}, 60},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			id := e.add("example.com")
			e.call(e.api.AddHostname, "", `{"name":"www.example.com"}`, id).want(201, "")
			e.check(id, published)
			lost := e.Clock.Now()
			e.ChangePolicy(e.org, c.change)
			for i := range c.fillers {
				e.add(fmt.Sprintf("filler-%d.example", i))
			}

			checked := 0
			for e.Clock.Now().Sub(lost) < days*24*time.Hour {
				e.Clock.Advance(20 * time.Minute)
				e.sweep()
				for _, v := range e.vantages {
					for job := v.Lease(); job != nil; job = v.Lease() {
						if job.Target == "example.com" {
							checked++
						}
						if err := v.Answer(*job, v.Result(recipes.ReasonValueAbsent)); err != nil {
							t.Fatal(err)
						}
					}
				}
			}
			t.Logf("after %d days: proof = %s, %d observations of example.com, all without the record", days, e.proof(id), checked)

			// The admin puts the policy back and probes the host.
			e.ChangePolicy(e.org, func(s *policy.Settings) { *s = policy.Default() })
			err := e.Write(e.org, func(ctx context.Context, tx store.Tx, w *ledger.Writer) error {
				_, err := e.Checks.Create(ctx, tx, w, checks.Request{
					Subject: checks.Subject{Purpose: evidence.PurposeReproduce, Target: "www.example.com", Params: []byte(`{"port":22}`), CaseID: uuid.NewV7()},
					Recipe:  evidence.Recipe{ID: "tcp.port_open", Version: 1}, Attempt: 1, AnswersState: "new", AnswersSeq: w.Head().Seq,
				})
				return err
			})
			if errors.Is(err, checks.ErrNotAuthorised) {
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			e.Clock.Advance(checks.StartDelay)
			job := e.vantages[0].Lease()
			t.Errorf("%d days after the record was removed the host can still be probed: job = %+v", days, job)
		})
	}
}

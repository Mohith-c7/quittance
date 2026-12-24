package cases

import (
	"slices"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/Mohith-c7/quittance/internal/evidence"
)

// The codes that the decisions return are those of the contract, neither more nor fewer.
func TestCodesAreThoseOfTheContract(t *testing.T) {
	t.Parallel()
	doc, err := openapi3.NewLoader().LoadFromFile("../../docs/api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	schemas := doc.Components.Schemas
	schema := func(name string, members ...string) []any {
		t.Helper()
		s := schemas[name]
		for _, m := range members {
			if s != nil {
				s = s.Value.Properties[m]
			}
		}
		if s == nil {
			t.Errorf("the contract has no %s %v", name, members)
			return nil
		}
		return s.Value.Enum
	}
	for _, tt := range []struct {
		name string
		want []any
		got  []string
	}{
		{"actions", schema("CaseActionName"), text(Actions()...)},
		// The answer to an old version is a code of the operations only: a page that shows actions is not old.
		{"refusals", append(schema("RefusedAction", "reason"), string(WhyCaseChanged)), text(WhyForbidden, WhyCaseChanged, WhyIllegalTransition,
			WhyNoOwnershipProof, WhyAutomaticRetriesLeft, WhyCheckRunning, WhyCheckSpacing, WhyRunQuotaExceeded)},
		{"next actors", schema("NextActor"), text(NextActors()...)},
		{"moves", schema("NextMove"), text(MoveProveDomain, MoveAddVantagePoint, MoveCheckAgain, MoveClaimFix)},
		{"reasons for nobody", schema("NextStepNobody", "reason"), []string{NobodyNoRecipe, NobodyNotReproduced}},
		{"reproduce status", schema("ReproduceStatus"), text(ReproduceRetrying, ReproduceExhausted, ReproduceBlocked, ReproducePartially)},
		{"links", schema("ChainLink", "link"), text(LinkClaim, LinkOwnership, LinkReproduction, LinkAction, LinkVerification, LinkClosure)},
		{"link states", schema("ChainLink", "state"), text(LinkRecorded, LinkInProgress, LinkExposed, LinkCounting, LinkClosedVerified,
			LinkUndecided, LinkBlocked, LinkNotReached)},
		{"views", schema("CaseView"), text(ViewOpen, ViewYours, ViewOverdue, ViewOnWatch, ViewAll)},
		{"limits", schema("EvidenceLimit"), text(LimitSingleVantagePoint, LimitOwnVantagePoints, LimitRefusedHere, LimitFilteredHere, LimitPortOnly,
			LimitTakeoverNotTested, LimitAliasMayBeHidden, LimitNoCheck, LimitRelaxedNetworkRules, LimitTimesFromSigner, LimitPeopleAttested)},
		{"reasons of events", schema("CaseEventReason"), []string{ReasonNewFinding, ReasonWorkStarted, ReasonWorkWithdrawn, ReasonStillExposed,
			evidence.ReasonVerificationStalled, ReasonNoOwnershipProof, ReasonOwnershipProofRestored}},
	} {
		var want []string
		for _, v := range tt.want {
			want = append(want, v.(string))
		}
		slices.Sort(want)
		slices.Sort(tt.got)
		if !slices.Equal(tt.got, want) {
			t.Errorf("%s:\n%q, the contract has\n%q", tt.name, tt.got, want)
		}
	}
}

func text[T ~string](values ...T) []string {
	var out []string
	for _, v := range values {
		out = append(out, string(v))
	}
	return out
}

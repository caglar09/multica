package workflowruntime

import (
	"testing"

	"github.com/multica-ai/multica/server/internal/projectorchestration"
)

func TestEvidenceChecklistMustMatchEveryCanonicalCriterion(t *testing.T) {
	canonical := []string{"User can save the plan.", "Stale digests are rejected."}
	complete := []projectorchestration.CriterionCheck{
		{Criterion: canonical[0], Passed: true, ProofRef: "reviewed response"},
		{Criterion: canonical[1], Passed: true, ProofRef: "stale digest test"},
	}
	if !sameCriteria(canonical, complete) {
		t.Fatal("complete canonical checklist was rejected")
	}
	for name, checks := range map[string][]projectorchestration.CriterionCheck{
		"missing criterion": {complete[0]},
		"changed criterion": {{Criterion: canonical[0], Passed: true}, {Criterion: "a different criterion", Passed: true}},
		"failed criterion":  {{Criterion: canonical[0], Passed: true}, {Criterion: canonical[1], Passed: false}},
	} {
		t.Run(name, func(t *testing.T) {
			if sameCriteria(canonical, checks) {
				t.Fatal("incomplete or failed checklist was accepted")
			}
		})
	}
}

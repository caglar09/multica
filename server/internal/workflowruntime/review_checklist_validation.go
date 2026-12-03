package workflowruntime

import (
	"fmt"
)

func validateReviewAcceptanceChecklist(out reviewVerdictOutput, expectedCriteria []string) error {
	if len(expectedCriteria) == 0 {
		return fmt.Errorf("canonical acceptance criteria are required for review")
	}
	expected := make(map[string]struct{}, len(expectedCriteria))
	for _, criterion := range expectedCriteria {
		if criterion == "" {
			return fmt.Errorf("canonical acceptance criteria must not contain an empty criterion")
		}
		if _, exists := expected[criterion]; exists {
			return fmt.Errorf("canonical acceptance criteria contain duplicate criterion %q", criterion)
		}
		expected[criterion] = struct{}{}
	}

	if len(out.CriteriaChecklist) != len(expected) {
		return fmt.Errorf("review checklist must contain each of the %d canonical acceptance criteria exactly once", len(expected))
	}

	seen := make(map[string]struct{}, len(out.CriteriaChecklist))
	for _, check := range out.CriteriaChecklist {
		if _, exists := expected[check.Criterion]; !exists {
			return fmt.Errorf("review checklist contains unknown acceptance criterion %q", check.Criterion)
		}
		if _, exists := seen[check.Criterion]; exists {
			return fmt.Errorf("review checklist contains duplicate acceptance criterion %q", check.Criterion)
		}
		seen[check.Criterion] = struct{}{}
		if out.Verdict == "approved" && !check.Passed {
			return fmt.Errorf("approved review marks acceptance criterion %q as failed", check.Criterion)
		}
	}

	if out.Verdict != "approved" && out.Verdict != "changes_requested" {
		return fmt.Errorf("review checklist cannot be validated for unsupported verdict %q", out.Verdict)
	}
	return nil
}

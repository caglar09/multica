package workflowruntime

import (
	"strings"
	"testing"

	"github.com/multica-ai/multica/server/internal/projectorchestration"
)

func TestValidateReviewAcceptanceChecklist(t *testing.T) {
	expected := []string{"The page loads", "The user can save changes"}

	tests := []struct {
		name      string
		verdict   string
		checklist []projectorchestration.CriterionCheck
		expected  []string
		wantError string
	}{
		{
			name:     "approved exact checklist passes",
			verdict:  "approved",
			expected: expected,
			checklist: []projectorchestration.CriterionCheck{
				{Criterion: expected[0], Passed: true},
				{Criterion: expected[1], Passed: true},
			},
		},
		{
			name:     "changes requested may include failed criteria",
			verdict:  "changes_requested",
			expected: expected,
			checklist: []projectorchestration.CriterionCheck{
				{Criterion: expected[0], Passed: true},
				{Criterion: expected[1], Passed: false},
			},
		},
		{
			name:     "missing criterion",
			verdict:  "approved",
			expected: expected,
			checklist: []projectorchestration.CriterionCheck{
				{Criterion: expected[0], Passed: true},
			},
			wantError: "each of the 2 canonical acceptance criteria exactly once",
		},
		{
			name:     "unknown criterion",
			verdict:  "approved",
			expected: expected,
			checklist: []projectorchestration.CriterionCheck{
				{Criterion: expected[0], Passed: true},
				{Criterion: "The page loads with prose", Passed: true},
			},
			wantError: "unknown acceptance criterion",
		},
		{
			name:     "duplicate criterion",
			verdict:  "approved",
			expected: expected,
			checklist: []projectorchestration.CriterionCheck{
				{Criterion: expected[0], Passed: true},
				{Criterion: expected[0], Passed: true},
			},
			wantError: "duplicate acceptance criterion",
		},
		{
			name:     "approved verdict rejects failed criterion",
			verdict:  "approved",
			expected: expected,
			checklist: []projectorchestration.CriterionCheck{
				{Criterion: expected[0], Passed: true},
				{Criterion: expected[1], Passed: false},
			},
			wantError: "approved review marks acceptance criterion",
		},
		{
			name:     "criterion matching is exact",
			verdict:  "changes_requested",
			expected: expected,
			checklist: []projectorchestration.CriterionCheck{
				{Criterion: expected[0], Passed: true},
				{Criterion: expected[1] + " ", Passed: true},
			},
			wantError: "unknown acceptance criterion",
		},
		{
			name:      "canonical criteria are required",
			verdict:   "approved",
			wantError: "canonical acceptance criteria are required",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateReviewAcceptanceChecklist(reviewVerdictOutput{
				Verdict:           tt.verdict,
				CriteriaChecklist: tt.checklist,
			}, tt.expected)
			if tt.wantError == "" {
				if err != nil {
					t.Fatalf("validateReviewAcceptanceChecklist() error = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantError) {
				t.Fatalf("validateReviewAcceptanceChecklist() error = %v, want it to contain %q", err, tt.wantError)
			}
		})
	}
}

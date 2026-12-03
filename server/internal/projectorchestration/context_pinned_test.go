package projectorchestration

import (
	"errors"
	"strings"
	"testing"
)

func TestPinnedProjectContractIsFirstAndFailsClosedWhenOversized(t *testing.T) {
	items, err := authoritativeSpecificationItems("Ship the approved goal", []byte(`{"constraints":["Use PostgreSQL"],"non_goals":["No mobile app"],"requirements":[{"id":"REQ-1","text":"Create projects"}]}`), "plan-1", []string{"REQ-1"})
	if err != nil {
		t.Fatalf("authoritativeSpecificationItems() error = %v", err)
	}
	if len(items) == 0 || items[0].Type != "pinned_project_contract" || !strings.HasPrefix(items[0].Text, "[IMMUTABLE PROJECT CONTRACT — DO NOT VIOLATE]") {
		t.Fatalf("first specification item = %#v, want pinned contract", items[0])
	}
	if !strings.Contains(items[0].Text, "Ship the approved goal") || !strings.Contains(items[0].Text, "REQ-1") || !strings.Contains(items[0].Text, "No mobile app") {
		t.Fatalf("pinned contract omitted authoritative fields: %q", items[0].Text)
	}

	tooLarge := []byte(`{"non_goals":["` + strings.Repeat("x", 7000) + `"]}`)
	if _, err := authoritativeSpecificationItems("Ship the approved goal", tooLarge, "plan-2", nil); !errors.Is(err, ErrAuthoritativeContextTruncated) {
		t.Fatalf("oversized pinned contract error = %v, want ErrAuthoritativeContextTruncated", err)
	}
}

func TestPinnedAcceptanceCriteriaAreIncludedAndBounded(t *testing.T) {
	items, err := authoritativeSpecificationItems("Ship the approved goal", []byte(`{"summary":"A project"}`), "plan-1", nil)
	if err != nil {
		t.Fatalf("authoritativeSpecificationItems() error = %v", err)
	}
	if err := appendPinnedAcceptanceCriteria(items, []byte(`["Build passes","QA approves"]`)); err != nil {
		t.Fatalf("appendPinnedAcceptanceCriteria() error = %v", err)
	}
	if !strings.Contains(items[0].Text, "Build passes | QA approves") {
		t.Fatalf("pinned contract omitted task criteria: %q", items[0].Text)
	}
	if err := appendPinnedAcceptanceCriteria(items, []byte(`["`+strings.Repeat("x", 7000)+`"]`)); !errors.Is(err, ErrAuthoritativeContextTruncated) {
		t.Fatalf("oversized criteria error = %v, want ErrAuthoritativeContextTruncated", err)
	}
}

func TestPinnedAuthorityBoundaryIsRequiredAndIncluded(t *testing.T) {
	items, err := authoritativeSpecificationItems("Ship the approved goal", []byte(`{"summary":"A project"}`), "plan-1", nil)
	if err != nil {
		t.Fatalf("authoritativeSpecificationItems() error = %v", err)
	}
	if err := appendPinnedAuthorityBoundary(items, []byte(`{"allowed_write_globs":["server/**"],"forbidden_globs":["docs/**"],"can_mutate_repo":true}`)); err != nil {
		t.Fatalf("appendPinnedAuthorityBoundary() error = %v", err)
	}
	if !strings.Contains(items[0].Text, `"allowed_write_globs":["server/**"]`) || !strings.Contains(items[0].Text, `"forbidden_globs":["docs/**"]`) {
		t.Fatalf("pinned contract omitted authority boundary: %q", items[0].Text)
	}
	if err := appendPinnedAuthorityBoundary(items, []byte(`{}`)); !errors.Is(err, ErrAuthoritativeContextTruncated) {
		t.Fatalf("empty authority boundary error = %v, want fail closed", err)
	}
}

func TestPinnedAuthorityBoundaryAllowsExplicitReadOnlyAgent(t *testing.T) {
	items, err := authoritativeSpecificationItems("Ship the approved goal", []byte(`{"summary":"A project"}`), "plan-1", nil)
	if err != nil {
		t.Fatalf("authoritativeSpecificationItems() error = %v", err)
	}
	if err := appendPinnedAuthorityBoundary(items, []byte(`{"allowed_write_globs":[],"forbidden_globs":[],"can_mutate_repo":false}`)); err != nil {
		t.Fatalf("read-only authority boundary should compile: %v", err)
	}
	if !strings.Contains(items[0].Text, `"can_mutate_repo":false`) {
		t.Fatalf("pinned contract omitted read-only authority boundary: %q", items[0].Text)
	}
}

func TestPinnedAuthorityBoundaryAllowsReadOnlyAgentWithoutWriteGlobs(t *testing.T) {
	items, err := authoritativeSpecificationItems("Ship the approved goal", []byte(`{"summary":"A project"}`), "plan-1", nil)
	if err != nil {
		t.Fatalf("authoritativeSpecificationItems() error = %v", err)
	}
	if err := appendPinnedAuthorityBoundary(items, []byte(`{"allowed_write_globs":null,"forbidden_globs":[],"can_mutate_repo":false}`)); err != nil {
		t.Fatalf("read-only authority boundary without write globs should compile: %v", err)
	}
	if !strings.Contains(items[0].Text, `"allowed_write_globs":[]`) || !strings.Contains(items[0].Text, `"can_mutate_repo":false`) {
		t.Fatalf("pinned contract did not preserve an explicit read-only boundary: %q", items[0].Text)
	}
}

func TestPinnedAuthorityBoundaryRequiresGlobsForMutableAgent(t *testing.T) {
	items, err := authoritativeSpecificationItems("Ship the approved goal", []byte(`{"summary":"A project"}`), "plan-1", nil)
	if err != nil {
		t.Fatalf("authoritativeSpecificationItems() error = %v", err)
	}
	if err := appendPinnedAuthorityBoundary(items, []byte(`{"allowed_write_globs":[],"can_mutate_repo":true}`)); !errors.Is(err, ErrAuthoritativeContextTruncated) {
		t.Fatalf("mutable authority boundary error = %v, want fail closed", err)
	}
}

func TestSchemaThreeContextRequiresPinnedContract(t *testing.T) {
	pkg := NewBoundedContext("implementation", NodeImplementation, "node", 1, 1, "", map[string][]ContextItem{
		"specification": {{Source: "project_specification", Text: "Goal: ship"}},
		"policy":        {{Source: "project_policy", Text: "Policy"}},
	})
	if err := validateAuthoritativeContext(pkg); !errors.Is(err, ErrAuthoritativeContextTruncated) {
		t.Fatalf("validateAuthoritativeContext() error = %v, want missing pinned contract failure", err)
	}
}

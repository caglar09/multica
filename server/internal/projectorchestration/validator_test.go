package projectorchestration

import (
	"errors"
	"testing"
)

func validPlan() Plan {
	return Plan{
		Version: CurrentPlanVersion,
		Goal:    "Ship authentication",
		Specification: Specification{
			Summary:      "Users can register and sign in.",
			Requirements: []string{"Registration", "Login"},
			RequirementDetails: []SpecificationRequirement{
				{ID: "REQ-REGISTRATION", Text: "Registration"},
				{ID: "REQ-LOGIN", Text: "Login"},
			},
			DefinitionOfDone: []string{"Acceptance tests pass"},
		},
		Policy: DefaultPolicy(),
		Nodes: []NodeSpec{
			{Key: "arch", Kind: NodeArchitecture, Title: "Auth architecture", Risk: RiskMedium, MaxAttempts: 2},
			{Key: "impl", Kind: NodeImplementation, Title: "Implement user flow", Risk: RiskHigh, MaxAttempts: 3, AcceptanceCriteria: []string{"Login works"}, RequirementIDs: []string{"REQ-REGISTRATION", "REQ-LOGIN"}},
			{Key: "review", Kind: NodeReview, Title: "Independent review", Risk: RiskMedium, MaxAttempts: 3, AcceptanceCriteria: []string{"Login works"}, RequirementIDs: []string{"REQ-REGISTRATION", "REQ-LOGIN"}},
		},
		Edges: []EdgeSpec{
			{From: "arch", To: "impl", Type: DependencyHard},
			{From: "impl", To: "review", Type: DependencyHard},
		},
	}
}

func TestValidatePlanRejectsMissingRichSpecificationRequirements(t *testing.T) {
	plan := validPlan()
	plan.Specification.RequirementDetails = nil
	if err := ValidatePlan(plan, 20); !errors.Is(err, ErrInvalidRequirementCoverage) {
		t.Fatalf("ValidatePlan() error = %v, want ErrInvalidRequirementCoverage", err)
	}
}

func TestValidatePlanRequiresRequirementIDsForTraceabilityNodes(t *testing.T) {
	tests := []struct {
		name string
		kind NodeKind
	}{
		{name: "implementation", kind: NodeImplementation},
		{name: "migration", kind: NodeMigration},
		{name: "review", kind: NodeReview},
		{name: "qa", kind: NodeQA},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := validPlan()
			plan.Nodes[1].Kind = tt.kind
			if tt.kind == NodeMigration {
				plan = HardenPlan(plan)
				plan = EnsureLifecycle(plan)
				plan = HardenPlan(plan)
			}
			plan.Nodes[1].RequirementIDs = nil
			if tt.kind == NodeImplementation || tt.kind == NodeMigration {
				plan.Nodes[2].RequirementIDs = nil
			}
			if err := ValidatePlan(plan, 20); !errors.Is(err, ErrInvalidRequirementCoverage) {
				t.Fatalf("ValidatePlan() error = %v, want ErrInvalidRequirementCoverage", err)
			}
		})
	}
}

func TestValidatePlanRejectsUnknownNodeRequirementID(t *testing.T) {
	plan := validPlan()
	plan.Nodes[1].RequirementIDs = []string{"REQ-UNKNOWN"}
	plan.Nodes[2].RequirementIDs = []string{"REQ-UNKNOWN"}
	if err := ValidatePlan(plan, 20); !errors.Is(err, ErrInvalidRequirementCoverage) {
		t.Fatalf("ValidatePlan() error = %v, want ErrInvalidRequirementCoverage", err)
	}
}

func TestValidatePlanAcceptsAcyclicLifecycle(t *testing.T) {
	if err := ValidatePlan(validPlan(), 20); err != nil {
		t.Fatalf("ValidatePlan() error = %v", err)
	}
}

func TestNormalizePlanArtifactEdgesUsesSourceNodeArtifact(t *testing.T) {
	plan := validPlan()
	plan.Edges = []EdgeSpec{{
		From: "arch", To: "impl", Type: DependencyArtifact, RequiredArtifactType: "api_contract",
	}}
	normalizePlanArtifactEdges(&plan)
	if got := plan.Edges[0].RequiredArtifactType; got != "architecture" {
		t.Fatalf("required artifact type = %q; want architecture", got)
	}
}

func TestValidatePlanRejectsCycle(t *testing.T) {
	plan := validPlan()
	plan.Edges = append(plan.Edges, EdgeSpec{From: "review", To: "arch", Type: DependencyHard})
	if err := ValidatePlan(plan, 20); !errors.Is(err, ErrInvalidPlan) {
		t.Fatalf("ValidatePlan() error = %v, want ErrInvalidPlan", err)
	}
}

func TestValidatePlanRejectsImplementationWithoutReview(t *testing.T) {
	plan := validPlan()
	plan.Nodes = plan.Nodes[:2]
	plan.Edges = plan.Edges[:1]
	if err := ValidatePlan(plan, 20); !errors.Is(err, ErrInvalidPlan) {
		t.Fatalf("ValidatePlan() error = %v, want ErrInvalidPlan", err)
	}
}

func TestValidatePlanRejectsImplementationReviewCriteriaMismatch(t *testing.T) {
	plan := validPlan()
	plan.Nodes[2].AcceptanceCriteria = []string{"No blocking findings"}
	if err := ValidatePlan(plan, 20); !errors.Is(err, ErrInvalidPlan) {
		t.Fatalf("ValidatePlan() error = %v, want ErrInvalidPlan", err)
	}
}

func TestValidatePlanRejectsImplementationReviewRequirementMismatch(t *testing.T) {
	plan := validPlan()
	plan.Nodes[2].RequirementIDs = []string{"REQ-LOGIN"}
	if err := ValidatePlan(plan, 20); !errors.Is(err, ErrInvalidPlan) {
		t.Fatalf("ValidatePlan() error = %v, want ErrInvalidPlan", err)
	}
}

func TestEnsureLifecycleNormalizesDirectReviewCriteriaAndRequirements(t *testing.T) {
	plan := validPlan()
	plan.Nodes[2].AcceptanceCriteria = []string{"No blocking findings"}
	plan.Nodes[2].RequirementIDs = []string{"REQ-LOGIN"}
	plan = EnsureLifecycle(plan)
	if got, want := plan.Nodes[2].AcceptanceCriteria, plan.Nodes[1].AcceptanceCriteria; !sameStringSet(got, want) {
		t.Fatalf("review acceptance criteria = %v, want implementation criteria %v", got, want)
	}
	if got, want := plan.Nodes[2].RequirementIDs, plan.Nodes[1].RequirementIDs; !sameStringSet(got, want) {
		t.Fatalf("review requirement IDs = %v, want implementation IDs %v", got, want)
	}
	if err := ValidatePlan(plan, 20); err != nil {
		t.Fatalf("ValidatePlan(EnsureLifecycle()) error = %v", err)
	}
}

func TestEnsureLifecycleCopiesImplementationCriteriaToSynthesizedReview(t *testing.T) {
	plan := validPlan()
	plan.Nodes = plan.Nodes[:2]
	plan.Edges = plan.Edges[:1]
	plan = EnsureLifecycle(plan)
	if err := ValidatePlan(plan, 20); err != nil {
		t.Fatalf("ValidatePlan(EnsureLifecycle()) error = %v", err)
	}

	var review NodeSpec
	for _, node := range plan.Nodes {
		if node.Kind == NodeReview && node.Key == "impl__independent_review" {
			review = node
			break
		}
	}
	if review.Key == "" {
		t.Fatal("expected synthesized independent review node")
	}
	if !sameStringSet(plan.Nodes[1].AcceptanceCriteria, review.AcceptanceCriteria) {
		t.Fatalf("review acceptance criteria = %v, want implementation criteria %v", review.AcceptanceCriteria, plan.Nodes[1].AcceptanceCriteria)
	}
}

func TestEnsureLifecycleUsesFreeReviewKeyAfterWrongKindCollision(t *testing.T) {
	plan := validPlan()
	plan.Nodes = plan.Nodes[:2]
	plan.Edges = plan.Edges[:1]
	plan.Nodes = append(plan.Nodes, NodeSpec{
		Key: "impl__independent_review", Kind: NodeProduct, Title: "Product planning",
		Risk: RiskLow, MaxAttempts: 2,
	})
	plan = EnsureLifecycle(plan)

	var review NodeSpec
	for _, node := range plan.Nodes {
		if node.Kind == NodeReview && node.Key != "review" {
			review = node
		}
	}
	if review.Key != "impl__independent_review_2" {
		t.Fatalf("synthesized review key = %q, want impl__independent_review_2", review.Key)
	}
	for _, edge := range plan.Edges {
		if edge.From == "impl" && edge.To == "impl__independent_review" {
			t.Fatal("implementation was linked to the pre-existing wrong-kind node")
		}
	}
	if err := ValidatePlan(plan, 20); err != nil {
		t.Fatalf("ValidatePlan(EnsureLifecycle()) error = %v", err)
	}
}

func TestEnsureLifecycleAvoidsReviewKeyThatWouldCreateCycle(t *testing.T) {
	plan := validPlan()
	plan.Nodes = plan.Nodes[:2]
	plan.Edges = append(plan.Edges[:1], EdgeSpec{
		From: "impl__independent_review", To: "impl", Type: DependencyHard,
	})
	plan = EnsureLifecycle(plan)

	hasSafeReviewEdge := false
	for _, edge := range plan.Edges {
		if edge.From == "impl" && edge.To == "impl__independent_review" {
			t.Fatal("synthesized review key would close a cycle")
		}
		if edge.From == "impl" && edge.To == "impl__independent_review_2" {
			hasSafeReviewEdge = true
		}
	}
	if !hasSafeReviewEdge {
		t.Fatal("expected synthesized review to use the next safe deterministic key")
	}
}

func TestValidatePlanRequiresClosedLoopForObserve(t *testing.T) {
	plan := validPlan()
	plan.Nodes = append(plan.Nodes, NodeSpec{
		Key: "observe", Kind: NodeObserve, Title: "Observe release", Risk: RiskLow, MaxAttempts: 2,
	})
	plan.Edges = append(plan.Edges, EdgeSpec{From: "review", To: "observe", Type: DependencyHard})
	if err := ValidatePlan(plan, 20); !errors.Is(err, ErrInvalidPlan) {
		t.Fatalf("ValidatePlan() error = %v, want ErrInvalidPlan", err)
	}
}

func TestEnsureLifecycleAddsSecurityAndReviewForAuthImplementation(t *testing.T) {
	plan := Plan{
		Version: CurrentPlanVersion,
		Goal:    "Ship authenticated application",
		Specification: Specification{
			Summary:      "Authenticated application is usable.",
			Requirements: []string{"Authentication"},
			RequirementDetails: []SpecificationRequirement{
				{ID: "REQ-AUTH", Text: "Authentication"},
			},
			DefinitionOfDone: []string{"Security and review gates pass"},
		},
		Policy: DefaultPolicy(),
		Nodes: []NodeSpec{
			{
				Key:                "integrate_application",
				Kind:               NodeImplementation,
				Title:              "Integrate application authentication",
				Description:        "Connect authentication and session token handling.",
				Risk:               RiskMedium,
				MaxAttempts:        3,
				AcceptanceCriteria: []string{"Authentication works end to end"},
				RequirementIDs:     []string{"REQ-AUTH"},
			},
		},
	}
	plan = HardenPlan(plan)
	plan = EnsureLifecycle(plan)
	plan = HardenPlan(plan)

	if err := ValidatePlan(plan, 20); err != nil {
		t.Fatalf("ValidatePlan(EnsureLifecycle()) error = %v", err)
	}

	byKind := map[NodeKind]int{}
	for _, node := range plan.Nodes {
		byKind[node.Kind]++
	}
	if byKind[NodeSecurity] == 0 {
		t.Fatal("expected synthesized downstream security gate")
	}
	if byKind[NodeReview] == 0 {
		t.Fatal("expected synthesized downstream independent review")
	}
}

func TestEnsureLifecycleAddsMigrationIntegrationAndReview(t *testing.T) {
	plan := Plan{
		Version: CurrentPlanVersion,
		Goal:    "Apply schema migration safely",
		Specification: Specification{
			Summary:      "Schema is migrated without regressions.",
			Requirements: []string{"Schema migration"},
			RequirementDetails: []SpecificationRequirement{
				{ID: "REQ-SCHEMA", Text: "Schema migration"},
			},
			DefinitionOfDone: []string{"Migration and integration checks pass"},
		},
		Policy: DefaultPolicy(),
		Nodes: []NodeSpec{
			{
				Key:                "migrate_schema",
				Kind:               NodeMigration,
				Title:              "Migrate SQLite schema",
				Description:        "Add required schema changes.",
				Risk:               RiskMedium,
				MaxAttempts:        3,
				AcceptanceCriteria: []string{"Migration is reversible and data remains valid"},
				RequirementIDs:     []string{"REQ-SCHEMA"},
			},
		},
	}
	plan = HardenPlan(plan)
	plan = EnsureLifecycle(plan)
	plan = HardenPlan(plan)

	if err := ValidatePlan(plan, 30); err != nil {
		t.Fatalf("ValidatePlan(EnsureLifecycle()) error = %v", err)
	}

	var integration, migrationReview bool
	for _, node := range plan.Nodes {
		if node.Kind == NodeIntegration {
			integration = true
		}
		if node.Kind == NodeReview && node.Key == "migrate_schema__independent_review" {
			migrationReview = true
		}
	}
	if !integration {
		t.Fatal("expected synthesized migration integration gate")
	}
	if !migrationReview {
		t.Fatal("expected synthesized migration review gate")
	}
}

func TestEnsureLifecycleIsIdempotent(t *testing.T) {
	plan := validPlan()
	plan.Nodes[1].Title = "Implement authentication token flow"
	plan = HardenPlan(plan)
	once := EnsureLifecycle(plan)
	twice := EnsureLifecycle(once)
	if len(twice.Nodes) != len(once.Nodes) {
		t.Fatalf("EnsureLifecycle duplicated nodes: once=%d twice=%d", len(once.Nodes), len(twice.Nodes))
	}
	if len(twice.Edges) != len(once.Edges) {
		t.Fatalf("EnsureLifecycle duplicated edges: once=%d twice=%d", len(once.Edges), len(twice.Edges))
	}
}

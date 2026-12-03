package projectorchestration

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
)

func TestRenderCanonicalDocsIsStableAndBindsApprovedDigests(t *testing.T) {
	input := CanonicalDocsInput{
		WorkspaceID: "workspace-1", ProjectID: "project-1", SpecificationRev: 3,
		SpecificationDigest: strings.Repeat("a", 64), TeamDigest: strings.Repeat("b", 64),
		Specification: ProjectSpecification{
			Goal: "Build a catalog", Summary: "A searchable catalog", Personas: []string{"Operators"},
			ScopeIn: []string{"Search"}, NonGoals: []string{"Payments"},
			Requirements:         []SpecificationRequirement{{ID: "REQ-007", Text: "Filter results", Rationale: "Operators need focused results", Source: "user"}},
			Constraints:          []string{"No external database"},
			DefinitionOfDone:     []string{"Search filters work"},
			ArchitectureContract: ArchitectureContract{ForbiddenDeps: []string{"unsafe-lib"}, TargetPlatforms: []string{"web"}},
		},
		PlanID: "plan-1", PlanRevision: 2, PlanDigest: strings.Repeat("c", 64),
		Plan:              Plan{Goal: "Build a catalog", Nodes: []NodeSpec{{Key: "search", Title: "Search", Description: "Implement search", Risk: RiskLow, RequirementIDs: []string{"REQ-007"}, AcceptanceCriteria: []string{"Filters results"}}}},
		CompletedNodeKeys: map[string]bool{"search": true},
	}
	first, err := RenderCanonicalDocs(input)
	if err != nil {
		t.Fatal(err)
	}
	second, err := RenderCanonicalDocs(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Documents) != 4 {
		t.Fatalf("documents = %d, want four", len(first.Documents))
	}
	for i, doc := range first.Documents {
		if doc != second.Documents[i] {
			t.Fatalf("document %s is not deterministic", doc.Path)
		}
		sum := sha256.Sum256([]byte(doc.Content))
		if doc.Digest != hex.EncodeToString(sum[:]) {
			t.Fatalf("%s digest does not match bytes", doc.Path)
		}
	}
	prd := first.Documents[0].Content
	for _, text := range []string{"spec_revision: 3", "spec_digest:", "Personas", "Scope In", "REQ-007", "Scope Out", "Payments"} {
		if !strings.Contains(prd, text) {
			t.Errorf("PRD missing %q", text)
		}
	}
	if !strings.Contains(first.Documents[2].Content, "plan_id: \"plan-1\"") ||
		!strings.Contains(first.Documents[2].Content, "plan_revision: 2") ||
		!strings.Contains(first.Documents[2].Content, `- [x] {"key":"search"`) {
		t.Fatal("TASKS.md missing approved plan identity or node key")
	}
	var lock map[string]any
	if err := json.Unmarshal([]byte(first.Documents[3].Content), &lock); err != nil {
		t.Fatal(err)
	}
	if lock["specification_digest"] != input.SpecificationDigest || lock["plan_digest"] != input.PlanDigest {
		t.Fatalf("contract lock does not bind approved digests: %#v", lock)
	}
}

func TestCanonicalTasksRenderAndParseDatabaseCompletionState(t *testing.T) {
	plan := Plan{Goal: "Build a catalog", Nodes: []NodeSpec{
		{Key: "done", Kind: NodeImplementation, Title: "Completed task", Description: "Already complete", RequirementIDs: []string{"REQ-1"}, Risk: RiskLow},
		{Key: "next", Kind: NodeImplementation, Title: "Next task", Description: "Not complete yet", RequirementIDs: []string{"REQ-1"}, Risk: RiskLow},
	}}
	input := CanonicalDocsInput{ProjectID: "project-1", PlanID: "plan-1", PlanRevision: 7, PlanDigest: strings.Repeat("b", 64), Plan: plan, CompletedNodeKeys: map[string]bool{"done": true}}
	content, err := renderTasks(input)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(content, `- [x] {"key":"done"`) || !strings.Contains(content, `- [ ] {"key":"next"`) {
		t.Fatalf("TASKS did not render DB completion state: %s", content)
	}
	parsed, err := ParseCanonicalTaskDocumentWithCompletion(content, plan, input.ProjectID, input.PlanID, input.PlanRevision, input.PlanDigest, input.CompletedNodeKeys)
	if err != nil || len(parsed.Nodes) != 2 {
		t.Fatalf("round-trip TASKS with actual completion state: nodes=%+v err=%v", parsed.Nodes, err)
	}
	changedMarker := strings.Replace(content, `- [x] {"key":"done"`, `- [ ] {"key":"done"`, 1)
	if _, err := ParseCanonicalTaskDocumentWithCompletion(changedMarker, plan, input.ProjectID, input.PlanID, input.PlanRevision, input.PlanDigest, input.CompletedNodeKeys); err == nil {
		t.Fatal("disk edit that falsified DB-owned completion state was accepted")
	}
	var removedCompleted strings.Builder
	for _, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(line, `- [x] {"key":"done"`) {
			continue
		}
		removedCompleted.WriteString(line + "\n")
	}
	if _, err := ParseCanonicalTaskDocumentWithCompletion(removedCompleted.String(), plan, input.ProjectID, input.PlanID, input.PlanRevision, input.PlanDigest, input.CompletedNodeKeys); err == nil {
		t.Fatal("completed task removal was accepted")
	}
}

func TestRenderCanonicalDocsOmitsTasksUntilApprovedPlanExists(t *testing.T) {
	input := CanonicalDocsInput{WorkspaceID: "ws", ProjectID: "project", SpecificationRev: 1,
		SpecificationDigest: strings.Repeat("d", 64), Specification: ProjectSpecification{Goal: "Goal", Summary: "Summary", Requirements: []SpecificationRequirement{{ID: "REQ-001", Text: "Requirement", Rationale: "Needed", Source: "user"}}, DefinitionOfDone: []string{"Done"}}}
	tree, err := RenderCanonicalDocs(input)
	if err != nil {
		t.Fatal(err)
	}
	for _, doc := range tree.Documents {
		if doc.Path == CanonicalTasksPath {
			t.Fatal("TASKS.md rendered without an approved plan")
		}
	}
}

func TestRenderCanonicalDocsRequiresValidDigests(t *testing.T) {
	input := CanonicalDocsInput{WorkspaceID: "ws", ProjectID: "project", SpecificationRev: 1,
		SpecificationDigest: "draft", Specification: ProjectSpecification{Goal: "Goal", Summary: "Summary", Requirements: []SpecificationRequirement{{ID: "REQ-001", Text: "Requirement", Rationale: "Needed", Source: "user"}}, DefinitionOfDone: []string{"Done"}}}
	if _, err := RenderCanonicalDocs(input); err == nil {
		t.Fatal("expected invalid approved digest to fail closed")
	}
}

func TestParseCanonicalSpecificationDocumentProducesOnlyRoundTrippableCandidates(t *testing.T) {
	spec := ProjectSpecification{
		Goal: "Build the approved project", Summary: "Current summary",
		Personas: []string{"project owner"}, ScopeIn: []string{"work tracking"},
		Requirements: []SpecificationRequirement{{ID: "REQ-1", Text: "Track work", Rationale: "Owners need visibility", Source: "brief"}},
		NonGoals:     []string{"No billing"}, Constraints: []string{"Keep existing API"},
		DefinitionOfDone:     []string{"Changes are reviewed"},
		ArchitectureContract: ArchitectureContract{TechnologyStack: []string{"Go"}, ForbiddenDeps: []string{"unsafe-lib"}},
	}
	input := CanonicalDocsInput{WorkspaceID: "workspace-1", ProjectID: "project-1", Specification: spec, SpecificationRev: 4, SpecificationDigest: strings.Repeat("a", 64)}
	tree, err := RenderCanonicalDocs(input)
	if err != nil {
		t.Fatal(err)
	}
	prd := tree.Documents[0].Content
	prd = strings.Replace(prd, `# "Build the approved project"`, `# "Build the revised project"`, 1)
	prd = strings.Replace(prd, `**"REQ-1":** "Track work"`, `**"REQ-1":** "Track work with audit history"`, 1)
	candidate, fields, err := ParseCanonicalSpecificationDocument(CanonicalPRDPath, prd, spec, input.WorkspaceID, input.ProjectID, input.SpecificationRev, input.SpecificationDigest)
	if err != nil {
		t.Fatalf("parse canonical PRD edit: %v", err)
	}
	if candidate.Goal != "Build the revised project" || candidate.Requirements[0].Text != "Track work with audit history" || candidate.Requirements[0].Rationale != spec.Requirements[0].Rationale || len(fields) != 2 || fields[0] != "goal" || fields[1] != "requirements" {
		t.Fatalf("unexpected structured PRD candidate fields=%v candidate=%+v", fields, candidate)
	}
	newRequirement := "- **\"REQ-2\":** \"Add audit history\"\n  - Rationale: \"Operators need change traceability\"\n  - Source: \"disk proposal\"\n"
	prdWithNewRequirement := strings.Replace(prd, "\n\n## Scope Out", "\n"+newRequirement+"\n## Scope Out", 1)
	withNewRequirement, _, err := ParseCanonicalSpecificationDocument(CanonicalPRDPath, prdWithNewRequirement, spec, input.WorkspaceID, input.ProjectID, input.SpecificationRev, input.SpecificationDigest)
	if err != nil || len(withNewRequirement.Requirements) != 2 || withNewRequirement.Requirements[1].ID != "REQ-2" || withNewRequirement.Requirements[1].Rationale != "Operators need change traceability" {
		t.Fatalf("new requirement was not parsed losslessly: candidate=%+v err=%v", withNewRequirement.Requirements, err)
	}
	arch := tree.Documents[1].Content
	arch = strings.Replace(arch, `- "Go"`, `- "Go and PostgreSQL"`, 1)
	archCandidate, archFields, err := ParseCanonicalSpecificationDocument(CanonicalArchitecturePath, arch, spec, input.WorkspaceID, input.ProjectID, input.SpecificationRev, input.SpecificationDigest)
	if err != nil {
		t.Fatalf("parse canonical architecture edit: %v", err)
	}
	if len(archFields) != 1 || archFields[0] != "architecture_contract.technology_stack" || archCandidate.ArchitectureContract.TechnologyStack[0] != "Go and PostgreSQL" {
		t.Fatalf("unexpected structured architecture candidate fields=%v candidate=%+v", archFields, archCandidate.ArchitectureContract)
	}
	for name, content := range map[string]string{
		"stale metadata":      strings.Replace(prd, "spec_revision: 4", "spec_revision: 3", 1),
		"unsupported section": strings.Replace(prd, "## Scope In", "## Unsupported\n- value\n\n## Scope In", 1),
		"noncanonical prose":  strings.Replace(prd, `# "Build the revised project"`, "# \"Build the revised project\"\n\nUnmapped prose", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := ParseCanonicalSpecificationDocument(CanonicalPRDPath, content, spec, input.WorkspaceID, input.ProjectID, input.SpecificationRev, input.SpecificationDigest); err == nil {
				t.Fatal("unsupported or stale document was accepted")
			}
		})
	}
}

func TestParseCanonicalTaskDocumentPreservesHiddenPlanDataAndRejectsUnknownTasks(t *testing.T) {
	plan := Plan{Goal: "Build a catalog", Specification: Specification{Summary: "Catalog summary"},
		Policy: DefaultPolicy(), SpecificationRevisionID: "spec-revision-1",
		Nodes: []NodeSpec{
			{Key: "implement", Kind: NodeImplementation, Title: "Implement search", Description: "Build the search flow", Risk: RiskLow, MaxAttempts: 4, RequiredRoleFamily: "engineer", RequiredCapabilities: []string{"go"}, RequirementIDs: []string{"REQ-1"}, AcceptanceCriteria: []string{"Returns matching records"}},
			{Key: "review", Kind: NodeReview, Title: "Review search", Description: "Review the search flow", Risk: RiskMedium, MaxAttempts: 2, RequirementIDs: []string{"REQ-1"}, AcceptanceCriteria: []string{"Review passes"}},
		},
		Edges: []EdgeSpec{{From: "implement", To: "review", Type: DependencyHard}},
	}
	input := CanonicalDocsInput{ProjectID: "project-1", PlanID: "plan-1", PlanRevision: 7, PlanDigest: strings.Repeat("b", 64), Plan: plan}
	content, err := renderTasks(input)
	if err != nil {
		t.Fatal(err)
	}
	content = strings.Replace(content, `"title":"Implement search"`, `"title":"Implement catalog search"`, 1)
	content = strings.Replace(content, `"risk":"low"`, `"risk":"high"`, 1)
	candidate, err := ParseCanonicalTaskDocument(content, plan, input.ProjectID, input.PlanID, input.PlanRevision, input.PlanDigest)
	if err != nil {
		t.Fatalf("parse canonical TASKS edit: %v", err)
	}
	if candidate.Nodes[0].Title != "Implement catalog search" || candidate.Nodes[0].Risk != RiskHigh || candidate.Nodes[0].RequiredRoleFamily != "engineer" || candidate.Nodes[0].MaxAttempts != 4 || len(candidate.Edges) != 1 || candidate.Edges[0] != plan.Edges[0] {
		t.Fatalf("TASKS candidate lost hidden plan data: %+v", candidate)
	}
	newKey := strings.Replace(content, `"key":"implement"`, `"key":"new-task"`, 1)
	newKeyPlan, err := ParseCanonicalTaskDocument(newKey, plan, input.ProjectID, input.PlanID, input.PlanRevision, input.PlanDigest)
	if err != nil || newKeyPlan.Nodes[0].Key != "new-task" {
		t.Fatalf("fully specified new task key was rejected: plan=%+v err=%v", newKeyPlan, err)
	}
	newNode := NodeSpec{Key: "documented-addition", Kind: NodeImplementation, Title: "Add documented feature", Description: "Implement the newly documented feature", Priority: 1, RequiredRoleFamily: "engineer", RequiredCapabilities: []string{"go"}, RequirementIDs: []string{"REQ-1"}, Risk: RiskMedium, MaxAttempts: 3, AcceptanceCriteria: []string{"Feature works"}}
	newNodeJSON, _ := json.Marshal(newNode)
	withNewNode := strings.Replace(content, "\n\n## Dependencies\n", "\n- [ ] "+string(newNodeJSON)+"\n\n## Dependencies\n", 1)
	withNewNodePlan, err := ParseCanonicalTaskDocument(withNewNode, plan, input.ProjectID, input.PlanID, input.PlanRevision, input.PlanDigest)
	if err != nil || len(withNewNodePlan.Nodes) != 3 || withNewNodePlan.Nodes[2].Key != newNode.Key || withNewNodePlan.Nodes[2].RequiredCapabilities[0] != "go" {
		t.Fatalf("new structured TASKS node was not losslessly parsed: plan=%+v err=%v", withNewNodePlan, err)
	}
	stale := strings.Replace(content, "plan_revision: 7", "plan_revision: 6", 1)
	if _, err := ParseCanonicalTaskDocument(stale, plan, input.ProjectID, input.PlanID, input.PlanRevision, input.PlanDigest); err == nil {
		t.Fatal("stale plan metadata accepted")
	}
}

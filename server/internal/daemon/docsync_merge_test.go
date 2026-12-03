package daemon

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/multica-ai/multica/server/internal/projectorchestration"
)

func TestMergeCanonicalDocumentSectionsPreservesDisjointEdits(t *testing.T) {
	base := "---\nmultica_project_id: project\nspec_revision: 1\nspec_digest: base\n---\n\n# Goal\n\nSummary.\n\n## Personas\n\n- Operators\n\n## Scope In\n\n- Search\n"
	local := strings.Replace(base, "- Operators", "- Operators\n- Reviewers", 1)
	platform := strings.Replace(base, "spec_revision: 1", "spec_revision: 2", 1)
	platform = strings.Replace(platform, "- Search", "- Search\n- Export", 1)

	got, ok := mergeCanonicalDocumentSections(projectorchestration.CanonicalPRDPath, base, local, platform)
	if !ok {
		t.Fatal("disjoint section changes were reported as a conflict")
	}
	for _, want := range []string{"spec_revision: 2", "- Reviewers", "- Export"} {
		if !strings.Contains(got, want) {
			t.Fatalf("merged document omitted %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "spec_revision: 1") {
		t.Fatalf("merged document retained stale platform metadata:\n%s", got)
	}
}

func TestMergeCanonicalDocumentSectionsConflictsOnConcurrentSameSectionEdits(t *testing.T) {
	base := "---\nmultica_project_id: project\nspec_revision: 1\nspec_digest: base\n---\n\n# Goal\n\nSummary.\n\n## Scope In\n\n- Search\n"
	local := strings.Replace(base, "- Search", "- Search and export", 1)
	platform := strings.Replace(base, "spec_revision: 1", "spec_revision: 2", 1)
	platform = strings.Replace(platform, "- Search", "- Search and audit", 1)
	if _, ok := mergeCanonicalDocumentSections(projectorchestration.CanonicalPRDPath, base, local, platform); ok {
		t.Fatal("different edits to the same section were silently merged")
	}
}

func TestMergeCanonicalDocumentSectionsRejectsStaleMetadataAndTasks(t *testing.T) {
	base := "---\nmultica_project_id: project\nspec_revision: 1\nspec_digest: base\n---\n\n# Goal\n\nSummary.\n\n## Scope In\n\n- Search\n"
	local := strings.Replace(base, "- Search", "- Search and export", 1)
	staleMetadata := strings.Replace(local, "spec_digest: base", "spec_digest: altered", 1)
	platform := strings.Replace(base, "spec_revision: 1", "spec_revision: 2", 1)
	if _, ok := mergeCanonicalDocumentSections(projectorchestration.CanonicalPRDPath, base, staleMetadata, platform); ok {
		t.Fatal("user-edited metadata was accepted")
	}
}

func TestMergeCanonicalTasksMergesDifferentNodesAndKeepsPlatformStatus(t *testing.T) {
	base := canonicalTasksFixture(t, "old", "before", false)
	local := canonicalTasksFixture(t, "local title", "before", false)
	platform := canonicalTasksFixture(t, "old", "platform description", true)
	got, ok := mergeCanonicalDocumentSections(projectorchestration.CanonicalTasksPath, base, local, platform)
	if !ok {
		t.Fatal("disjoint TASKS node edits were reported as a conflict")
	}
	if !strings.Contains(got, `"title":"local title"`) || !strings.Contains(got, `"description":"platform description"`) {
		t.Fatalf("merge omitted node updates:\n%s", got)
	}
	if !strings.Contains(got, "- [x] ") {
		t.Fatalf("merge lost DB-owned completion marker:\n%s", got)
	}
}

func TestMergeCanonicalTasksConflictsOnSameFieldAndCheckboxEdits(t *testing.T) {
	base := canonicalTasksFixture(t, "old", "before", false)
	local := canonicalTasksFixture(t, "local", "before", false)
	platform := canonicalTasksFixture(t, "platform", "before", false)
	if _, ok := mergeCanonicalDocumentSections(projectorchestration.CanonicalTasksPath, base, local, platform); ok {
		t.Fatal("divergent edits to one TASKS node field were silently merged")
	}
	toggled := strings.Replace(base, "- [ ] ", "- [x] ", 1)
	if _, ok := mergeCanonicalDocumentSections(projectorchestration.CanonicalTasksPath, base, toggled, base); ok {
		t.Fatal("user checkbox edit was accepted as execution state")
	}
}

func canonicalTasksFixture(t *testing.T, firstTitle, secondDescription string, secondCompleted bool) string {
	t.Helper()
	first := projectorchestration.NodeSpec{Key: "one", Kind: projectorchestration.NodeImplementation, Title: firstTitle, Description: "first", RequiredCapabilities: []string{}, AcceptanceCriteria: []string{}, Risk: projectorchestration.RiskLow, MaxAttempts: 1}
	second := projectorchestration.NodeSpec{Key: "two", Kind: projectorchestration.NodeImplementation, Title: "second", Description: secondDescription, RequiredCapabilities: []string{}, AcceptanceCriteria: []string{}, Risk: projectorchestration.RiskLow, MaxAttempts: 1}
	firstRaw, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	secondRaw, err := json.Marshal(second)
	if err != nil {
		t.Fatal(err)
	}
	marker := " "
	if secondCompleted {
		marker = "x"
	}
	return "---\nplan_id: \"p\"\nplan_revision: 1\nplan_digest: \"digest\"\nmultica_project_id: \"project\"\n---\n\n# \"goal\"\n\n## Tasks\n- [ ] " + string(firstRaw) + "\n- [" + marker + "] " + string(secondRaw) + "\n\n## Dependencies\n"
}

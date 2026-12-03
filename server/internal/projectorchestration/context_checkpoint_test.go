package projectorchestration

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestCompletedEpicCheckpointIsLoadedIntoNextContextBrainSection(t *testing.T) {
	fixture := newWave3ChangeFixture(t)
	content := json.RawMessage(`{"summary":"The foundation Epic established the repository boundary.","completed_node_keys":["storage","review"],"decisions":["Reuse the existing repository interface."],"architecture_choices":["Keep persistence isolated."],"open_risks":[]}`)
	source := MemorySource{
		SourceType: "epic_memory_checkpoint", SourceID: "plan-digest:foundation",
		CreatedByType: "agent", Authority: AuthorityAgentInference,
		Evidence:   json.RawMessage(`{"plan_revision":1,"epic_key":"foundation","completed_node_keys":["storage","review"]}`),
		ObservedAt: time.Now().UTC(),
	}
	_, err := fixture.store.RetainMemoryGoverned(fixture.ctx, fixture.workspaceID, fixture.projectID, MemoryCandidate{
		CanonicalKey: "epic-checkpoint-foundation", Type: "memory_checkpoint",
		Subject: "Foundation Epic checkpoint", Content: content, Confidence: 1, Importance: 0.95,
	}, source)
	if err != nil {
		t.Fatalf("persist governed Epic checkpoint: %v", err)
	}
	tx, err := fixture.pool.Begin(fixture.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	items, err := completedEpicMemoryCheckpoints(fixture.ctx, tx, fixture.workspaceID, fixture.projectID)
	if err != nil {
		t.Fatalf("load checkpoint into context: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("checkpoint context items = %d, want one", len(items))
	}
	item := items[0]
	if item.Source != "epic_memory_checkpoint" || item.Type != "memory_checkpoint" || item.Authority != string(AuthorityAgentInference) || item.Ref != source.SourceID {
		t.Fatalf("checkpoint context provenance = %+v", item)
	}
	if !strings.Contains(item.Text, "repository boundary") || !strings.Contains(item.Text, "completed_node_keys") {
		t.Fatalf("next context omitted checkpoint content: %q", item.Text)
	}
}

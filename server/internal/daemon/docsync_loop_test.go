package daemon

import (
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
)

func TestProjectDocSyncWatcherDebouncesCanonicalFiles(t *testing.T) {
	if projectDocSyncDebounce != 500*time.Millisecond {
		t.Fatalf("document watcher debounce = %s, want 500ms", projectDocSyncDebounce)
	}
	for _, path := range []string{
		"/workspace/docs/PRD.md",
		"/workspace/docs/ARCHITECTURE.md",
		"/workspace/docs/TASKS.md",
		"/workspace/.multica/contract.lock.json",
	} {
		if !isCanonicalDocWatchEvent(fsnotify.Event{Name: path, Op: fsnotify.Write}) {
			t.Errorf("canonical document event %q was ignored", path)
		}
	}
	for _, path := range []string{
		"/workspace/PRD.md",
		"/workspace/docs/notes.md",
		"/workspace/docs/.multica-tmp-123",
		"/workspace/.multica/other.json",
	} {
		if isCanonicalDocWatchEvent(fsnotify.Event{Name: path, Op: fsnotify.Write}) {
			t.Errorf("non-canonical event %q triggered sync", path)
		}
	}
	if isCanonicalDocWatchEvent(fsnotify.Event{Name: "/workspace/docs/PRD.md", Op: fsnotify.Chmod}) {
		t.Fatal("chmod-only event triggered sync")
	}
}

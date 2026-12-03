package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/multica-ai/multica/server/internal/projectorchestration"
)

const (
	projectDocSyncDebounce = 500 * time.Millisecond
	projectDocSyncRefresh  = 5 * time.Second
	projectDocSyncFallback = 30 * time.Second
)

func (d *Daemon) projectDocSyncLoop(ctx context.Context) {
	if d == nil || d.client == nil {
		return
	}
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		if d.logger != nil {
			d.logger.Warn("create project document watcher failed; using polling fallback", "error", err)
		}
		d.pollProjectDocs(ctx)
		return
	}
	defer watcher.Close()
	refresh := time.NewTicker(projectDocSyncRefresh)
	defer refresh.Stop()
	fallback := time.NewTicker(projectDocSyncFallback)
	defer fallback.Stop()
	var debounce *time.Timer
	var debounceC <-chan time.Time
	defer func() {
		if debounce != nil {
			debounce.Stop()
		}
	}()
	watched := map[string]struct{}{}
	d.syncProjectDocs(ctx)
	d.refreshProjectDocWatches(ctx, watcher, watched)
	for {
		select {
		case <-ctx.Done():
			return
		case <-refresh.C:
			d.refreshProjectDocWatches(ctx, watcher, watched)
		case <-fallback.C:
			d.syncProjectDocs(ctx)
		case event, ok := <-watcher.Events:
			if !ok {
				return
			}
			if !isCanonicalDocWatchEvent(event) {
				continue
			}
			if debounce == nil {
				debounce = time.NewTimer(projectDocSyncDebounce)
			} else {
				if !debounce.Stop() {
					select {
					case <-debounce.C:
					default:
					}
				}
				debounce.Reset(projectDocSyncDebounce)
			}
			debounceC = debounce.C
		case <-debounceC:
			debounceC = nil
			d.syncProjectDocs(ctx)
		case err, ok := <-watcher.Errors:
			if !ok {
				return
			}
			if d.logger != nil {
				d.logger.Warn("project document watcher error; polling fallback remains active", "error", err)
			}
		}
	}
}

func (d *Daemon) pollProjectDocs(ctx context.Context) {
	ticker := time.NewTicker(projectDocSyncRefresh)
	defer ticker.Stop()
	d.syncProjectDocs(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			d.syncProjectDocs(ctx)
		}
	}
}

func isCanonicalDocWatchEvent(event fsnotify.Event) bool {
	if event.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Rename|fsnotify.Remove) == 0 {
		return false
	}
	name := filepath.ToSlash(filepath.Clean(event.Name))
	if strings.Contains(name, "/.multica-tmp-") || strings.HasSuffix(name, ".multica-tmp-") {
		return false
	}
	for _, path := range []string{"docs/PRD.md", "docs/ARCHITECTURE.md", "docs/TASKS.md", ".multica/contract.lock.json"} {
		if name == path || strings.HasSuffix(name, "/"+path) {
			return true
		}
	}
	return false
}

func (d *Daemon) refreshProjectDocWatches(ctx context.Context, watcher *fsnotify.Watcher, watched map[string]struct{}) {
	wanted := make(map[string]struct{})
	for _, runtimeID := range d.allRuntimeIDs() {
		targets, err := d.client.ListProjectDocSyncWatch(ctx, runtimeID)
		if err != nil {
			if ctx.Err() == nil && d.logger != nil {
				d.logger.Warn("refresh project document watches failed", "runtime_id", runtimeID, "error", err)
			}
			continue
		}
		for _, target := range targets {
			root := strings.TrimSpace(target.RootPath)
			if root == "" || !filepath.IsAbs(root) {
				continue
			}
			for _, dir := range []string{root, filepath.Join(root, "docs"), filepath.Join(root, ".multica")} {
				info, err := os.Lstat(dir)
				if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
					continue
				}
				resolved, err := filepath.EvalSymlinks(dir)
				if err != nil || !filepath.IsAbs(resolved) {
					continue
				}
				wanted[resolved] = struct{}{}
			}
		}
	}
	for dir := range watched {
		if _, keep := wanted[dir]; !keep {
			_ = watcher.Remove(dir)
			delete(watched, dir)
		}
	}
	for dir := range wanted {
		if _, exists := watched[dir]; exists {
			continue
		}
		if err := watcher.Add(dir); err != nil {
			if d.logger != nil {
				d.logger.Warn("watch canonical project document directory failed", "path", dir, "error", err)
			}
			continue
		}
		watched[dir] = struct{}{}
	}
}

func (d *Daemon) syncProjectDocs(ctx context.Context) {
	for _, runtimeID := range d.allRuntimeIDs() {
		d.SyncProjectDocsForRuntime(ctx, runtimeID)
	}
}

// SyncProjectDocsForRuntime performs one filesystem↔server sync cycle for a
// runtime. The daemon loop and integration tests share this path so watch,
// ingest, claim, guarded write, and acknowledgement cannot drift apart.
func (d *Daemon) SyncProjectDocsForRuntime(ctx context.Context, runtimeID string) {
	if d == nil || d.client == nil || strings.TrimSpace(runtimeID) == "" {
		return
	}
	d.ingestProjectDocEdits(ctx, runtimeID)
	job, err := d.client.ClaimProjectDocSync(ctx, runtimeID)
	if err != nil {
		if ctx.Err() == nil && d.logger != nil {
			d.logger.Warn("claim canonical project document sync failed", "runtime_id", runtimeID, "error", err)
		}
		return
	}
	if job == nil {
		return
	}
	conflicts := []ProjectDocSyncConflict{}
	expected := map[string]projectorchestration.CanonicalDocument{}
	if len(job.Documents) > 0 {
		var err error
		conflicts, expected, err = writeCanonicalDocumentsWithBase(job.RootPath, job.Documents, job.PreviousDigests, job.BaseContents)
		if err != nil {
			if d.logger != nil {
				d.logger.Warn("write canonical project documents failed", "runtime_id", runtimeID, "outbox_id", job.ID, "error", err)
			}
			return
		}
	}
	synced := map[string]ProjectDocSyncSyncedDocument{}
	if len(conflicts) == 0 {
		for path, doc := range expected {
			content, digest, exists, err := readProjectDocCandidate(job.RootPath, path)
			if err != nil || !exists || digest != doc.Digest {
				conflicts = append(conflicts, ProjectDocSyncConflict{Path: path, Digest: digest})
				continue
			}
			synced[path] = ProjectDocSyncSyncedDocument{Content: string(content), Digest: digest}
		}
	} else {
		conflicted := map[string]bool{}
		for _, conflict := range conflicts {
			conflicted[conflict.Path] = true
		}
		for _, doc := range job.Documents {
			content, digest, exists, err := readProjectDocCandidate(job.RootPath, doc.Path)
			if err != nil || !exists {
				continue
			}
			if digest == doc.Digest {
				synced[doc.Path] = ProjectDocSyncSyncedDocument{Content: string(content), Digest: digest}
			} else if !conflicted[doc.Path] {
				conflicts = append(conflicts, ProjectDocSyncConflict{Path: doc.Path, Digest: digest})
			}
		}
	}
	if err := d.client.AckProjectDocSync(ctx, runtimeID, *job, conflicts, synced); err != nil && d.logger != nil {
		d.logger.Warn("acknowledge canonical project document sync failed", "runtime_id", runtimeID, "outbox_id", job.ID, "error", err)
	}
}

func (d *Daemon) ingestProjectDocEdits(ctx context.Context, runtimeID string) {
	targets, err := d.client.ListProjectDocSyncWatch(ctx, runtimeID)
	if err != nil {
		if ctx.Err() == nil && d.logger != nil {
			d.logger.Warn("list project document watch targets failed", "runtime_id", runtimeID, "error", err)
		}
		return
	}
	paths := []string{"docs/PRD.md", "docs/ARCHITECTURE.md", "docs/TASKS.md", ".multica/contract.lock.json"}
	for _, target := range targets {
		root := strings.TrimSpace(target.RootPath)
		if root == "" || !filepath.IsAbs(root) {
			continue
		}
		for _, rel := range paths {
			contentBytes, digest, exists, err := readProjectDocCandidate(root, rel)
			if err != nil || !exists {
				continue
			}
			previous := target.PreviousDigests[rel]
			if digest == previous {
				continue
			}
			if err := d.client.IngestProjectDocSync(ctx, runtimeID, target.ProjectID, root, rel, string(contentBytes), digest, previous); err != nil && ctx.Err() == nil && d.logger != nil {
				d.logger.Warn("ingest edited project document failed", "runtime_id", runtimeID, "project_id", target.ProjectID, "path", rel, "error", err)
			}
		}
	}
}

func readProjectDocCandidate(root, rel string) ([]byte, string, bool, error) {
	if rel != "docs/PRD.md" && rel != "docs/ARCHITECTURE.md" && rel != "docs/TASKS.md" && rel != ".multica/contract.lock.json" {
		return nil, "", false, os.ErrPermission
	}
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, "", false, err
	}
	if !filepath.IsAbs(resolved) {
		return nil, "", false, os.ErrPermission
	}
	parts := strings.Split(filepath.FromSlash(rel), string(filepath.Separator))
	current := resolved
	for _, part := range parts[:len(parts)-1] {
		current = filepath.Join(current, part)
		info, e := os.Lstat(current)
		if e != nil {
			return nil, "", false, e
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, "", false, os.ErrPermission
		}
	}
	filename := filepath.Join(current, parts[len(parts)-1])
	info, err := os.Lstat(filename)
	if err != nil {
		return nil, "", false, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() > 1<<20 {
		return nil, "", false, os.ErrPermission
	}
	content, err := os.ReadFile(filename)
	if err != nil {
		return nil, "", false, err
	}
	sum := sha256.Sum256(content)
	return content, hex.EncodeToString(sum[:]), true, nil
}

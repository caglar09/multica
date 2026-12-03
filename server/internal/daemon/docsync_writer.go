package daemon

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/multica-ai/multica/server/internal/projectorchestration"
)

// WriteCanonicalDocuments atomically writes only the four platform-owned
// project documents. It refuses symlink traversal so an edited repository
// cannot redirect the daemon's writes outside its assigned directory.
func WriteCanonicalDocuments(root string, docs []projectorchestration.CanonicalDocument, previousDigests map[string]string) ([]ProjectDocSyncConflict, error) {
	return WriteCanonicalDocumentsWithBase(root, docs, previousDigests, nil)
}

func WriteCanonicalDocumentsWithBase(root string, docs []projectorchestration.CanonicalDocument, previousDigests, baseContents map[string]string) ([]ProjectDocSyncConflict, error) {
	conflicts, _, err := writeCanonicalDocumentsWithBase(root, docs, previousDigests, baseContents)
	return conflicts, err
}

func writeCanonicalDocumentsWithBase(root string, docs []projectorchestration.CanonicalDocument, previousDigests, baseContents map[string]string) ([]ProjectDocSyncConflict, map[string]projectorchestration.CanonicalDocument, error) {
	root = strings.TrimSpace(root)
	if root == "" || !filepath.IsAbs(root) {
		return nil, nil, errors.New("document sync root must be an absolute path")
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve document sync root: %w", err)
	}
	rootInfo, err := os.Stat(resolvedRoot)
	if err != nil || !rootInfo.IsDir() {
		return nil, nil, errors.New("document sync root must be a directory")
	}
	if len(docs) == 0 || len(docs) > 4 {
		return nil, nil, errors.New("document sync batch must contain between one and four documents")
	}
	seen := make(map[string]struct{}, len(docs))
	for _, doc := range docs {
		if !canonicalDocPath(doc.Path) {
			return nil, nil, fmt.Errorf("unsupported canonical document path %q", doc.Path)
		}
		if _, ok := seen[doc.Path]; ok {
			return nil, nil, fmt.Errorf("duplicate canonical document path %q", doc.Path)
		}
		seen[doc.Path] = struct{}{}
		sum := sha256.Sum256([]byte(doc.Content))
		if doc.Digest != hex.EncodeToString(sum[:]) {
			return nil, nil, fmt.Errorf("canonical document digest does not match content for %s", doc.Path)
		}
	}
	conflicts := make([]ProjectDocSyncConflict, 0)
	currentDigests := make(map[string]string, len(docs))
	currentExists := make(map[string]bool, len(docs))
	writeDocs := append([]projectorchestration.CanonicalDocument(nil), docs...)
	for _, doc := range docs {
		content, current, exists, err := readCanonicalDocAtPath(resolvedRoot, doc.Path)
		if err != nil {
			return nil, nil, err
		}
		currentDigests[doc.Path] = current
		currentExists[doc.Path] = exists
		if current == doc.Digest {
			continue
		} // idempotent retry after a partial write/ack failure
		expected := previousDigests[doc.Path]
		if (!exists && expected == "") || (exists && current == expected) {
			continue
		}
		base := baseContents[doc.Path]
		if !exists || expected == "" || base == "" || digestText(base) != expected {
			conflicts = append(conflicts, ProjectDocSyncConflict{Path: doc.Path, Digest: current})
			continue
		}
		merged, ok := mergeCanonicalDocumentSections(doc.Path, base, string(content), doc.Content)
		if !ok {
			conflicts = append(conflicts, ProjectDocSyncConflict{Path: doc.Path, Digest: current})
			continue
		}
		for i := range writeDocs {
			if writeDocs[i].Path == doc.Path {
				writeDocs[i].Content = merged
				writeDocs[i].Digest = digestText(merged)
				break
			}
		}
	}
	if len(conflicts) > 0 {
		return conflicts, nil, nil
	}
	for _, doc := range writeDocs {
		if currentDigests[doc.Path] == doc.Digest {
			continue
		}
		if err := atomicWriteCanonicalDoc(resolvedRoot, doc.Path, []byte(doc.Content), currentDigests[doc.Path], currentExists[doc.Path]); err != nil {
			return nil, nil, err
		}
	}
	expected := make(map[string]projectorchestration.CanonicalDocument, len(writeDocs))
	for _, doc := range writeDocs {
		expected[doc.Path] = doc
	}
	return nil, expected, nil
}

func digestAtPath(root, rel string) (string, bool, error) {
	_, digest, exists, err := readCanonicalDocAtPath(root, rel)
	return digest, exists, err
}

func readCanonicalDocAtPath(root, rel string) ([]byte, string, bool, error) {
	parts := strings.Split(filepath.FromSlash(rel), string(filepath.Separator))
	current := root
	for _, part := range parts[:len(parts)-1] {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			return nil, "", false, nil
		}
		if err != nil {
			return nil, "", false, fmt.Errorf("inspect canonical document directory: %w", err)
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, "", false, fmt.Errorf("canonical document path traverses a non-directory or symlink at %q", current)
		}
	}
	target := filepath.Join(current, parts[len(parts)-1])
	info, err := os.Lstat(target)
	if errors.Is(err, os.ErrNotExist) {
		return nil, "", false, nil
	}
	if err != nil {
		return nil, "", false, fmt.Errorf("inspect canonical document target: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return nil, "", false, fmt.Errorf("canonical document target is not a regular file: %s", rel)
	}
	content, err := os.ReadFile(target)
	if err != nil {
		return nil, "", false, fmt.Errorf("read canonical document for conflict check: %w", err)
	}
	sum := sha256.Sum256(content)
	return content, hex.EncodeToString(sum[:]), true, nil
}

func digestText(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

func canonicalDocPath(path string) bool {
	switch filepath.ToSlash(filepath.Clean(path)) {
	case projectorchestration.CanonicalPRDPath, projectorchestration.CanonicalArchitecturePath,
		projectorchestration.CanonicalTasksPath, projectorchestration.CanonicalContractPath:
		return true
	default:
		return false
	}
}

func atomicWriteCanonicalDoc(root, rel string, content []byte, expectedDigest string, expectedExists bool) error {
	return atomicWriteCanonicalDocBeforeReplace(root, rel, content, expectedDigest, expectedExists, nil)
}

func atomicWriteCanonicalDocBeforeReplace(root, rel string, content []byte, expectedDigest string, expectedExists bool, beforeReplace func()) error {
	parts := strings.Split(filepath.FromSlash(rel), string(filepath.Separator))
	current := root
	for _, part := range parts[:len(parts)-1] {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			if err := os.Mkdir(current, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
				return fmt.Errorf("create canonical document directory: %w", err)
			}
			info, err = os.Lstat(current)
		}
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("canonical document path traverses a non-directory or symlink at %q", current)
		}
	}
	target := filepath.Join(current, parts[len(parts)-1])
	mode := os.FileMode(0o644)
	if info, err := os.Lstat(target); err == nil {
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("canonical document target is not a regular file: %s", rel)
		}
		mode = info.Mode().Perm()
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect canonical document target: %w", err)
	}
	tmp, err := os.CreateTemp(current, ".multica-tmp-*")
	if err != nil {
		return fmt.Errorf("create canonical document temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("set canonical document mode: %w", err)
	}
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write canonical document: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync canonical document: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close canonical document: %w", err)
	}
	if beforeReplace != nil {
		beforeReplace()
	}
	currentDigest, currentExists, err := digestAtPath(root, rel)
	if err != nil {
		return err
	}
	if currentDigest != expectedDigest || currentExists != expectedExists {
		return fmt.Errorf("canonical document changed while preparing write: %s", rel)
	}
	if err := os.Rename(tmpName, target); err != nil {
		return fmt.Errorf("atomically replace canonical document: %w", err)
	}
	dir, err := os.Open(current)
	if err != nil {
		return fmt.Errorf("open canonical document directory: %w", err)
	}
	defer dir.Close()
	if err := dir.Sync(); err != nil {
		return fmt.Errorf("sync canonical document directory: %w", err)
	}
	return nil
}

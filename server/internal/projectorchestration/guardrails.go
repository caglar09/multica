package projectorchestration

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var ErrWorktreeGuardrailViolation = errors.New("worktree guardrail violation")

type ProjectWriteBoundary struct {
	AllowedWriteGlobs []string `json:"allowed_write_globs"`
	ForbiddenGlobs    []string `json:"forbidden_globs,omitempty"`
	ForbiddenDeps     []string `json:"forbidden_deps,omitempty"`
	NonGoals          []string `json:"non_goals,omitempty"`
	ActorRole         string   `json:"actor_role,omitempty"`
	QAOwnedTestFiles  []string `json:"qa_owned_test_files,omitempty"`
}

func ProjectWriteBoundaryDigest(boundary ProjectWriteBoundary) string {
	raw, _ := json.Marshal(boundary)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

const maxGuardrailDiffBytes = 2 << 20

var skipTestCall = regexp.MustCompile(`(?i)(?:\b(?:it|test|describe)\s*\.\s*(?:skip|todo)\b|\b(?:xit|xtest|xdescribe)\s*\(|\bt\.\s*Skip(?:f|Now)?\s*\(|\bpytest\.(?:skip|importorskip)\s*\(|\bpytest\.mark\.(?:skip|skipif)\b|\b(?:unittest\.)?(?:skip|skipIf|skipUnless)\s*\(|\b(?:self\.)?skipTest\s*\(|\bmarkTestSkipped\s*\(|\bskip!\s*\(|\bSkip\s*=|(?m)^\s*#\s*\[ignore(?:\s*=|\s*\])|(?m)^\s*@(?:Ignore|Disabled)\b)`)

func VerifyWorktreeGuardrails(changedFiles, allowedGlobs, forbiddenGlobs []string) error {
	if len(changedFiles) == 0 || len(allowedGlobs) == 0 {
		return fmt.Errorf("%w: changed files and allowed write globs are required", ErrWorktreeGuardrailViolation)
	}
	for _, raw := range changedFiles {
		file := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
		clean := path.Clean(file)
		if file == "" || file != clean || strings.HasPrefix(clean, "/") || clean == ".." || strings.HasPrefix(clean, "../") {
			return fmt.Errorf("%w: non-canonical repository path %q", ErrWorktreeGuardrailViolation, raw)
		}
		if clean == "docs/PRD.md" || clean == ".multica/contract.lock.json" {
			return fmt.Errorf("%w: protected project contract file %q cannot be changed by an implementation task", ErrWorktreeGuardrailViolation, clean)
		}
		for _, pattern := range forbiddenGlobs {
			matched, err := matchWriteGlob(pattern, clean)
			if err != nil {
				return fmt.Errorf("%w: invalid forbidden glob %q: %v", ErrWorktreeGuardrailViolation, pattern, err)
			}
			if matched {
				return fmt.Errorf("%w: %q matches forbidden glob %q", ErrWorktreeGuardrailViolation, clean, pattern)
			}
		}
		allowed := false
		for _, pattern := range allowedGlobs {
			matched, err := matchWriteGlob(pattern, clean)
			if err != nil {
				return fmt.Errorf("%w: invalid allowed glob %q: %v", ErrWorktreeGuardrailViolation, pattern, err)
			}
			if matched {
				allowed = true
				break
			}
		}
		if !allowed {
			return fmt.Errorf("%w: %q is outside the agent's allowed write globs", ErrWorktreeGuardrailViolation, clean)
		}
	}
	return nil
}

func VerifyRecordedWorktreeGuardrails(ctx context.Context, commit TaskCommit, allowedGlobs, forbiddenGlobs, forbiddenDeps []string) error {
	if !gitCommitSHA.MatchString(commit.BaseSHA) || !gitCommitSHA.MatchString(commit.CommitSHA) {
		return fmt.Errorf("%w: full base and commit SHAs are required", ErrWorktreeGuardrailViolation)
	}
	worktree, _, err := validateQualityWorktree(ctx, commit.Worktree, commit.RepoPath, commit.CommitSHA)
	if err != nil {
		return fmt.Errorf("%w: validate recorded worktree: %v", ErrWorktreeGuardrailViolation, err)
	}
	nameStatus, err := qualityGitBytesBounded(ctx, worktree, maxGuardrailDiffBytes,
		"diff", "--no-ext-diff", "--no-renames", "--name-status", "-z", commit.BaseSHA, commit.CommitSHA)
	if err != nil {
		return fmt.Errorf("%w: read recorded commit paths: %v", ErrWorktreeGuardrailViolation, err)
	}
	changes, deletedTests, err := parseGuardrailNameStatus(nameStatus)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrWorktreeGuardrailViolation, err)
	}
	if deletedTests {
		return fmt.Errorf("%w: an existing test file was deleted", ErrWorktreeGuardrailViolation)
	}
	files := make([]string, 0, len(changes))
	for _, change := range changes {
		files = append(files, change.path)
	}
	if err := VerifyWorktreeGuardrails(files, allowedGlobs, forbiddenGlobs); err != nil {
		return err
	}
	if !samePaths(files, commit.ChangedFiles) {
		return fmt.Errorf("%w: daemon-reported changed files do not match the recorded commit diff", ErrWorktreeGuardrailViolation)
	}
	diff, err := qualityGitBytesBounded(ctx, worktree, maxGuardrailDiffBytes,
		"diff", "--no-ext-diff", "--no-renames", "--unified=0", "--no-color", commit.BaseSHA, commit.CommitSHA)
	if err != nil {
		return fmt.Errorf("%w: read recorded commit patch: %v", ErrWorktreeGuardrailViolation, err)
	}
	if err := verifyGuardrailPatch(diff); err != nil {
		return fmt.Errorf("%w: %v", ErrWorktreeGuardrailViolation, err)
	}
	if err := verifyForbiddenDependencyChanges(ctx, worktree, commit.BaseSHA, commit.CommitSHA, changes, forbiddenDeps); err != nil {
		return fmt.Errorf("%w: %v", ErrWorktreeGuardrailViolation, err)
	}
	return nil
}

// VerifyCommittedDiffGuardrails verifies an exact base..commit diff from the
// repository object database on the daemon that owns the worktree. It does not
// trust the daemon-reported changed-file list; that list is compared with Git.
func VerifyCommittedDiffGuardrails(ctx context.Context, repoPath, baseSHA, commitSHA string, reportedFiles, allowedGlobs, forbiddenGlobs, forbiddenDeps []string) error {
	_, err := VerifyCommittedDiffGuardrailsWithProof(ctx, repoPath, baseSHA, commitSHA, reportedFiles, allowedGlobs, forbiddenGlobs, forbiddenDeps)
	return err
}

func VerifyCommittedDiffGuardrailsWithProof(ctx context.Context, repoPath, baseSHA, commitSHA string, reportedFiles, allowedGlobs, forbiddenGlobs, forbiddenDeps []string) (GuardrailVerification, error) {
	return VerifyCommittedDiffAgainstBoundary(ctx, repoPath, baseSHA, commitSHA, reportedFiles, ProjectWriteBoundary{
		AllowedWriteGlobs: allowedGlobs,
		ForbiddenGlobs:    forbiddenGlobs,
		ForbiddenDeps:     forbiddenDeps,
	})
}

func VerifyCommittedDiffAgainstBoundary(ctx context.Context, repoPath, baseSHA, commitSHA string, reportedFiles []string, boundary ProjectWriteBoundary) (GuardrailVerification, error) {
	if !gitCommitSHA.MatchString(baseSHA) || !gitCommitSHA.MatchString(commitSHA) {
		return GuardrailVerification{}, fmt.Errorf("%w: full base and commit SHAs are required", ErrWorktreeGuardrailViolation)
	}
	repo, err := filepath.Abs(strings.TrimSpace(repoPath))
	if err != nil || strings.TrimSpace(repoPath) == "" {
		return GuardrailVerification{}, fmt.Errorf("%w: recorded repository path is invalid", ErrWorktreeGuardrailViolation)
	}
	repo, err = filepath.EvalSymlinks(repo)
	if err != nil {
		return GuardrailVerification{}, fmt.Errorf("%w: resolve recorded repository: %v", ErrWorktreeGuardrailViolation, err)
	}
	root, _, err := inspectQualityGitPath(ctx, repo)
	if err != nil || root != repo {
		return GuardrailVerification{}, fmt.Errorf("%w: recorded repository is not a Git root", ErrWorktreeGuardrailViolation)
	}
	for _, sha := range []string{baseSHA, commitSHA} {
		resolved, err := qualityGitOutput(ctx, repo, "rev-parse", "--verify", sha+"^{commit}")
		if err != nil || !strings.EqualFold(resolved, sha) {
			return GuardrailVerification{}, fmt.Errorf("%w: recorded commit %s is unavailable in the daemon repository", ErrWorktreeGuardrailViolation, sha)
		}
	}
	nameStatus, err := qualityGitBytesBounded(ctx, repo, maxGuardrailDiffBytes,
		"diff", "--no-ext-diff", "--no-renames", "--name-status", "-z", baseSHA, commitSHA)
	if err != nil {
		return GuardrailVerification{}, fmt.Errorf("%w: read daemon-observed commit paths: %v", ErrWorktreeGuardrailViolation, err)
	}
	changes, deletedTests, err := parseGuardrailNameStatus(nameStatus)
	if err != nil {
		return GuardrailVerification{}, fmt.Errorf("%w: %v", ErrWorktreeGuardrailViolation, err)
	}
	if deletedTests {
		return GuardrailVerification{}, fmt.Errorf("%w: an existing test file was deleted", ErrWorktreeGuardrailViolation)
	}
	files := make([]string, 0, len(changes))
	for _, change := range changes {
		files = append(files, change.path)
	}
	if err := VerifyQAOwnedTestFileGuardrail(files, boundary.QAOwnedTestFiles, boundary.ActorRole); err != nil {
		return GuardrailVerification{}, err
	}
	if len(files) == 0 {
		if len(boundary.AllowedWriteGlobs) == 0 {
			return GuardrailVerification{}, fmt.Errorf("%w: allowed write globs are required", ErrWorktreeGuardrailViolation)
		}
	} else if err := VerifyWorktreeGuardrails(files, boundary.AllowedWriteGlobs, boundary.ForbiddenGlobs); err != nil {
		return GuardrailVerification{}, err
	}
	if !samePaths(files, reportedFiles) {
		return GuardrailVerification{}, fmt.Errorf("%w: daemon-reported changed files do not match its Git diff", ErrWorktreeGuardrailViolation)
	}
	diff, err := qualityGitBytesBounded(ctx, repo, maxGuardrailDiffBytes,
		"diff", "--no-ext-diff", "--no-renames", "--unified=0", "--no-color", baseSHA, commitSHA)
	if err != nil {
		return GuardrailVerification{}, fmt.Errorf("%w: read daemon-observed commit patch: %v", ErrWorktreeGuardrailViolation, err)
	}
	if err := verifyGuardrailPatchWithPolicy(diff, boundary); err != nil {
		return GuardrailVerification{}, fmt.Errorf("%w: %v", ErrWorktreeGuardrailViolation, err)
	}
	if err := verifyForbiddenDependencyChanges(ctx, repo, baseSHA, commitSHA, changes, boundary.ForbiddenDeps); err != nil {
		return GuardrailVerification{}, fmt.Errorf("%w: %v", ErrWorktreeGuardrailViolation, err)
	}
	sum := sha256.Sum256(diff)
	return GuardrailVerification{Passed: true, Violations: []string{}, BaseSHA: baseSHA, CommitSHA: commitSHA,
		ChangedFiles: files, DiffDigest: hex.EncodeToString(sum[:])}, nil
}

type guardrailFileChange struct {
	status string
	path   string
}

func parseGuardrailNameStatus(raw []byte) ([]guardrailFileChange, bool, error) {
	parts := strings.Split(string(raw), "\x00")
	if len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	if len(parts)%2 != 0 {
		return nil, false, errors.New("git returned malformed name-status output")
	}
	changes := make([]guardrailFileChange, 0, len(parts)/2)
	deletedTest := false
	for i := 0; i < len(parts); i += 2 {
		status, file := parts[i], parts[i+1]
		changes = append(changes, guardrailFileChange{status: status, path: file})
		if status == "D" && isTestPath(file) {
			deletedTest = true
		}
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].path < changes[j].path })
	return changes, deletedTest, nil
}

func samePaths(actual, reported []string) bool {
	actual = append([]string(nil), actual...)
	reported = append([]string(nil), reported...)
	sort.Strings(actual)
	sort.Strings(reported)
	if len(actual) != len(reported) {
		return false
	}
	for i := range actual {
		if actual[i] != reported[i] {
			return false
		}
	}
	return true
}

func verifyGuardrailPatch(patch []byte) error {
	return verifyGuardrailPatchWithPolicy(patch, ProjectWriteBoundary{})
}

func verifyGuardrailPatchWithPolicy(patch []byte, boundary ProjectWriteBoundary) error {
	currentFile := ""
	addedLines := make([]string, 0)
	for _, line := range strings.Split(string(patch), "\n") {
		if strings.HasPrefix(line, "+++ b/") {
			currentFile = strings.TrimPrefix(line, "+++ b/")
			continue
		}
		if !strings.HasPrefix(line, "+") || strings.HasPrefix(line, "+++") {
			continue
		}
		added := strings.TrimPrefix(line, "+")
		addedLines = append(addedLines, added)
		if isTestPath(currentFile) && skipTestCall.MatchString(added) {
			return fmt.Errorf("added skip marker in protected test file %q", currentFile)
		}
	}
	if err := verifyNonGoalPatch(strings.Join(addedLines, "\n"), boundary.NonGoals); err != nil {
		return err
	}
	return nil
}

func VerifyQAOwnedTestFileGuardrail(changedFiles, qaOwnedTestFiles []string, actorRole string) error {
	if actorRole == "qa_engineer" || len(qaOwnedTestFiles) == 0 {
		return nil
	}
	owned := make(map[string]bool, len(qaOwnedTestFiles))
	for _, file := range qaOwnedTestFiles {
		if isTestPath(file) {
			owned[file] = true
		}
	}
	for _, file := range changedFiles {
		if owned[file] {
			return fmt.Errorf("%w: non-QA role cannot change QA-authored test file %q", ErrWorktreeGuardrailViolation, file)
		}
	}
	return nil
}

func verifyNonGoalPatch(patch string, nonGoals []string) error {
	added := normalizeGuardrailText(patch)
	if added == "" {
		return nil
	}
	for _, nonGoal := range nonGoals {
		phrase := normalizeGuardrailText(nonGoal)
		if len(phrase) >= 8 && strings.Contains(added, phrase) {
			return fmt.Errorf("added patch repeats project non-goal %q", strings.TrimSpace(nonGoal))
		}
	}
	return nil
}

var camelCaseBoundary = regexp.MustCompile(`([a-z0-9])([A-Z])`)
var guardrailPunctuation = regexp.MustCompile(`[^a-z0-9]+`)

func normalizeGuardrailText(value string) string {
	value = camelCaseBoundary.ReplaceAllString(value, "$1 $2")
	value = strings.ToLower(value)
	return strings.TrimSpace(guardrailPunctuation.ReplaceAllString(value, " "))
}

func isTestPath(file string) bool {
	base := path.Base(file)
	lower := strings.ToLower(base)
	for _, part := range strings.Split(strings.ToLower(path.Dir(file)), "/") {
		if part == "test" || part == "tests" || part == "__tests__" || part == "e2e" {
			return true
		}
	}
	return strings.HasSuffix(lower, "_test.go") || strings.HasSuffix(lower, "_test.py") ||
		strings.HasSuffix(lower, "_tests.rs") || strings.HasSuffix(lower, "test.java") ||
		strings.HasSuffix(lower, "_test.rb") || strings.HasSuffix(lower, "test.php") ||
		(strings.HasPrefix(lower, "test_") && strings.HasSuffix(lower, ".py")) ||
		strings.Contains(lower, ".test.") || strings.Contains(lower, ".spec.")
}

func IsTestPath(file string) bool { return isTestPath(file) }

func isDependencyManifest(file string) bool {
	base := path.Base(file)
	if base == "package.json" || base == "go.mod" || base == "pyproject.toml" || base == "Cargo.toml" {
		return true
	}
	if strings.HasPrefix(base, "requirements") && strings.HasSuffix(base, ".txt") {
		return true
	}
	for _, name := range []string{"Pipfile", "Pipfile.lock", "poetry.lock", "uv.lock", "setup.py", "setup.cfg",
		"package-lock.json", "pnpm-lock.yaml", "yarn.lock", "Cargo.lock", "composer.json", "composer.lock",
		"Gemfile", "Gemfile.lock", "pom.xml", "gradle.lockfile", "build.gradle", "build.gradle.kts"} {
		if base == name {
			return true
		}
	}
	return false
}

func verifyForbiddenDependencyChanges(ctx context.Context, worktree, baseSHA, commitSHA string, changes []guardrailFileChange, forbidden []string) error {
	if len(forbidden) == 0 {
		return nil
	}
	for _, change := range changes {
		if !isDependencyManifest(change.path) || change.status == "D" {
			continue
		}
		var before []byte
		if change.status != "A" {
			var err error
			before, err = qualityGitBytesBounded(ctx, worktree, maxGuardrailDiffBytes, "show", baseSHA+":"+change.path)
			if err != nil {
				return fmt.Errorf("read base dependency manifest %q: %w", change.path, err)
			}
		}
		after, err := qualityGitBytesBounded(ctx, worktree, maxGuardrailDiffBytes, "show", commitSHA+":"+change.path)
		if err != nil {
			return fmt.Errorf("read committed dependency manifest %q: %w", change.path, err)
		}
		beforeDeps, err := parseDependencyManifest(change.path, before)
		if err != nil {
			return fmt.Errorf("parse base dependency manifest %q: %w", change.path, err)
		}
		afterDeps, err := parseDependencyManifest(change.path, after)
		if err != nil {
			return fmt.Errorf("parse committed dependency manifest %q: %w", change.path, err)
		}
		for dependency := range afterDeps {
			if _, existed := beforeDeps[dependency]; existed {
				continue
			}
			for _, blocked := range forbidden {
				if dependency == normalizeDependency(change.path, strings.TrimSpace(blocked)) {
					return fmt.Errorf("added forbidden dependency %q in %q", blocked, change.path)
				}
			}
		}
	}
	return nil
}

func parseDependencyManifest(file string, raw []byte) (map[string]struct{}, error) {
	dependencies := map[string]struct{}{}
	if len(raw) == 0 {
		return dependencies, nil
	}
	switch path.Base(file) {
	case "package.json":
		var document map[string]json.RawMessage
		if err := json.Unmarshal(raw, &document); err != nil {
			return nil, err
		}
		for _, section := range []string{"dependencies", "devDependencies", "optionalDependencies", "peerDependencies"} {
			var entries map[string]json.RawMessage
			if value := document[section]; len(value) > 0 {
				if err := json.Unmarshal(value, &entries); err != nil {
					return nil, fmt.Errorf("%s must be a dependency map: %w", section, err)
				}
				for name := range entries {
					dependencies[name] = struct{}{}
				}
			}
		}
	case "go.mod":
		inRequire := false
		scanner := bufio.NewScanner(strings.NewReader(string(raw)))
		for scanner.Scan() {
			line := strings.TrimSpace(strings.SplitN(scanner.Text(), "//", 2)[0])
			if line == "" {
				continue
			}
			if line == ")" {
				inRequire = false
				continue
			}
			if strings.HasPrefix(line, "require (") {
				inRequire = true
				continue
			}
			fields := strings.Fields(line)
			if strings.HasPrefix(line, "require ") {
				fields = strings.Fields(strings.TrimSpace(strings.TrimPrefix(line, "require ")))
				if len(fields) != 2 {
					return nil, fmt.Errorf("unsupported require directive %q", line)
				}
				dependencies[fields[0]] = struct{}{}
				continue
			}
			if inRequire {
				if len(fields) < 2 {
					return nil, fmt.Errorf("unsupported require entry %q", line)
				}
				dependencies[fields[0]] = struct{}{}
			}
		}
		if err := scanner.Err(); err != nil {
			return nil, err
		}
		if inRequire {
			return nil, errors.New("unterminated require block")
		}
	case "Cargo.toml":
		section := ""
		scanner := bufio.NewScanner(strings.NewReader(string(raw)))
		for scanner.Scan() {
			line := strings.TrimSpace(strings.SplitN(scanner.Text(), "#", 2)[0])
			if line == "" {
				continue
			}
			if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
				section = strings.ToLower(strings.Trim(line, "[]"))
				continue
			}
			if !strings.Contains(section, "dependenc") {
				continue
			}
			key, _, ok := strings.Cut(line, "=")
			if !ok {
				return nil, fmt.Errorf("unsupported dependency entry %q", line)
			}
			dependencies[strings.Trim(strings.TrimSpace(key), `"'`)] = struct{}{}
		}
		if err := scanner.Err(); err != nil {
			return nil, err
		}
	case "pyproject.toml":
		section, pendingArray := "", false
		scanner := bufio.NewScanner(strings.NewReader(string(raw)))
		for scanner.Scan() {
			line := strings.TrimSpace(strings.SplitN(scanner.Text(), "#", 2)[0])
			if line == "" {
				continue
			}
			if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
				section = strings.ToLower(strings.Trim(line, "[]"))
				pendingArray = false
				continue
			}
			if pendingArray {
				if err := addPythonArrayDependencies(dependencies, line); err != nil {
					return nil, err
				}
				pendingArray = !strings.Contains(line, "]")
				continue
			}
			key, value, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			key = strings.Trim(strings.TrimSpace(key), `"'`)
			value = strings.TrimSpace(value)
			if section == "project" && key == "dependencies" || strings.Contains(section, "optional-dependencies") {
				if strings.HasPrefix(value, "[") {
					if err := addPythonArrayDependencies(dependencies, strings.TrimPrefix(value, "[")); err != nil {
						return nil, err
					}
					pendingArray = !strings.Contains(value, "]")
				} else if section == "project" || strings.Contains(section, "optional-dependencies") {
					return nil, fmt.Errorf("unsupported PEP 621 dependency declaration %q", line)
				}
				continue
			}
			if strings.Contains(section, "tool.poetry") && strings.Contains(section, "dependencies") && key != "python" {
				dependencies[normalizePythonDependency(key)] = struct{}{}
			}
		}
		if err := scanner.Err(); err != nil {
			return nil, err
		}
		if pendingArray {
			return nil, errors.New("unterminated PEP 621 dependency array")
		}
	default:
		return nil, fmt.Errorf("unsupported dependency manifest format %q", path.Base(file))
	}
	return dependencies, nil
}

var pythonRequirementName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*`)

func addPythonArrayDependencies(dependencies map[string]struct{}, line string) error {
	for _, match := range regexp.MustCompile(`"([^"]+)"|'([^']+)'`).FindAllStringSubmatch(line, -1) {
		value := match[1]
		if value == "" {
			value = match[2]
		}
		name := pythonRequirementName.FindString(value)
		if name == "" {
			return fmt.Errorf("unsupported PEP dependency %q", value)
		}
		dependencies[normalizePythonDependency(name)] = struct{}{}
	}
	if strings.Contains(line, "[") && !strings.Contains(line, "]") || strings.Contains(line, ",") && !strings.Contains(line, "\"") && !strings.Contains(line, "'") {
		return fmt.Errorf("unsupported PEP dependency array fragment %q", line)
	}
	return nil
}

func normalizePythonDependency(value string) string {
	name := pythonRequirementName.FindString(strings.TrimSpace(value))
	return strings.NewReplacer("-", "", "_", "", ".", "").Replace(strings.ToLower(name))
}

func normalizeDependency(file, value string) string {
	if path.Base(file) == "pyproject.toml" {
		return normalizePythonDependency(value)
	}
	return strings.TrimSpace(value)
}

func matchWriteGlob(pattern, file string) (bool, error) {
	pattern = strings.TrimSpace(strings.ReplaceAll(pattern, "\\", "/"))
	if pattern == "" || strings.HasPrefix(pattern, "/") || path.Clean(pattern) != pattern || pattern == ".." || strings.HasPrefix(pattern, "../") {
		return false, fmt.Errorf("pattern must be a canonical relative path")
	}
	return matchWriteGlobParts(strings.Split(pattern, "/"), strings.Split(file, "/"))
}

func matchWriteGlobParts(pattern, file []string) (bool, error) {
	if len(pattern) == 0 {
		return len(file) == 0, nil
	}
	if pattern[0] == "**" {
		if matched, err := matchWriteGlobParts(pattern[1:], file); err != nil || matched {
			return matched, err
		}
		if len(file) == 0 {
			return false, nil
		}
		return matchWriteGlobParts(pattern, file[1:])
	}
	if len(file) == 0 {
		return false, nil
	}
	matched, err := path.Match(pattern[0], file[0])
	if err != nil || !matched {
		return matched, err
	}
	return matchWriteGlobParts(pattern[1:], file[1:])
}

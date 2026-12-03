package projectorchestration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	CanonicalPRDPath          = "docs/PRD.md"
	CanonicalArchitecturePath = "docs/ARCHITECTURE.md"
	CanonicalTasksPath        = "docs/TASKS.md"
	CanonicalContractPath     = ".multica/contract.lock.json"
)

// CanonicalDocsInput must contain only the currently approved specification and
// plan. Draft or imported disk content must never be passed as canonical input.
type CanonicalDocsInput struct {
	WorkspaceID         string
	ProjectID           string
	Specification       ProjectSpecification
	SpecificationRev    int64
	SpecificationDigest string
	Plan                Plan
	PlanID              string
	PlanRevision        int64
	PlanDigest          string
	CompletedNodeKeys   map[string]bool
	TeamDigest          string
}

type CanonicalDocument struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	Digest  string `json:"digest"`
}

type CanonicalDocTree struct {
	Documents []CanonicalDocument `json:"documents"`
}

type contractLock struct {
	Version               int      `json:"version"`
	WorkspaceID           string   `json:"workspace_id"`
	ProjectID             string   `json:"project_id"`
	SpecificationRevision int64    `json:"specification_revision"`
	SpecificationDigest   string   `json:"specification_digest"`
	TeamDigest            string   `json:"team_digest,omitempty"`
	PlanID                string   `json:"plan_id,omitempty"`
	PlanRevision          int64    `json:"plan_revision,omitempty"`
	PlanDigest            string   `json:"plan_digest,omitempty"`
	NonGoals              []string `json:"non_goals"`
	Constraints           []string `json:"constraints"`
	ForbiddenDeps         []string `json:"forbidden_deps"`
}

// EnqueueCanonicalDocRenderTx couples approved state changes to eventual disk
// rendering. Callers must invoke this inside the same transaction that records
// the human approval or changes the approved head.
func EnqueueCanonicalDocRenderTx(ctx context.Context, tx pgx.Tx, workspaceID, projectID pgtype.UUID, eventKey string, payload any) error {
	if tx == nil || !workspaceID.Valid || !projectID.Valid || strings.TrimSpace(eventKey) == "" {
		return errors.New("document sync outbox requires transaction, project identity, and event key")
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode document sync event: %w", err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO autonomous_project_doc_sync_outbox(workspace_id,project_id,target_daemon_id,event_type,event_key,payload)
		SELECT $1,$2,targets.daemon_id,'render_canonical_docs',$3,$4
		FROM (
			SELECT DISTINCT resource_ref->>'daemon_id' AS daemon_id
			FROM project_resource
			WHERE workspace_id=$1 AND project_id=$2 AND resource_type='local_directory'
			  AND COALESCE(resource_ref->>'daemon_id','') <> ''
		) targets
		ON CONFLICT (workspace_id,project_id,target_daemon_id,event_key) DO NOTHING
	`, workspaceID, projectID, eventKey, raw)
	return err
}

func RenderCanonicalDocs(input CanonicalDocsInput) (CanonicalDocTree, error) {
	if strings.TrimSpace(input.WorkspaceID) == "" || strings.TrimSpace(input.ProjectID) == "" || input.SpecificationRev < 1 {
		return CanonicalDocTree{}, errors.New("canonical docs require workspace, project, and approved specification revision")
	}
	if err := ValidateProjectSpecification(input.Specification); err != nil {
		return CanonicalDocTree{}, fmt.Errorf("validate canonical specification: %w", err)
	}
	if !isDigest(input.SpecificationDigest) {
		return CanonicalDocTree{}, errors.New("canonical docs require the approved specification digest")
	}
	if input.PlanRevision > 0 {
		if strings.TrimSpace(input.PlanID) == "" || !isDigest(input.PlanDigest) {
			return CanonicalDocTree{}, errors.New("canonical plan requires id and approved digest")
		}
	}
	prd := renderPRD(input)
	architecture := renderArchitecture(input)
	tasks := ""
	if input.PlanRevision > 0 {
		var err error
		tasks, err = renderTasks(input)
		if err != nil {
			return CanonicalDocTree{}, err
		}
	}
	lock, err := json.MarshalIndent(contractLock{
		Version: 1, WorkspaceID: input.WorkspaceID, ProjectID: input.ProjectID,
		SpecificationRevision: input.SpecificationRev, SpecificationDigest: input.SpecificationDigest,
		TeamDigest: input.TeamDigest, PlanID: input.PlanID, PlanRevision: input.PlanRevision,
		PlanDigest: input.PlanDigest, NonGoals: input.Specification.NonGoals,
		Constraints:   input.Specification.Constraints,
		ForbiddenDeps: input.Specification.ArchitectureContract.ForbiddenDeps,
	}, "", "  ")
	if err != nil {
		return CanonicalDocTree{}, fmt.Errorf("encode canonical contract lock: %w", err)
	}
	docs := []CanonicalDocument{
		canonicalDocument(CanonicalPRDPath, prd),
		canonicalDocument(CanonicalArchitecturePath, architecture),
	}
	if input.PlanRevision > 0 {
		docs = append(docs, canonicalDocument(CanonicalTasksPath, tasks))
	}
	docs = append(docs, canonicalDocument(CanonicalContractPath, string(lock)+"\n"))
	return CanonicalDocTree{Documents: docs}, nil
}

// ParseCanonicalSpecificationDocument derives only fields represented by the
// canonical PRD or architecture renderer. It rejects stale metadata, unknown
// sections, malformed values, and any syntax that cannot round-trip exactly.
func ParseCanonicalSpecificationDocument(path, content string, base ProjectSpecification, workspaceID, projectID string, revision int64, digest string) (ProjectSpecification, []string, error) {
	if path != CanonicalPRDPath && path != CanonicalArchitecturePath {
		return ProjectSpecification{}, nil, errors.New("document does not contain a project specification")
	}
	if workspaceID == "" || projectID == "" || revision < 1 || !isDigest(digest) {
		return ProjectSpecification{}, nil, errors.New("canonical specification base metadata is incomplete")
	}
	metadata := fmt.Sprintf("---\nmultica_project_id: %s\nspec_revision: %d\nspec_digest: %s\n---\n\n", yamlString(projectID), revision, yamlString(digest))
	if !strings.HasPrefix(content, metadata) {
		return ProjectSpecification{}, nil, errors.New("document metadata does not match the current approved specification")
	}
	body := strings.TrimPrefix(content, metadata)
	candidate := base
	var err error
	if path == CanonicalPRDPath {
		if !strings.HasPrefix(body, "# ") {
			return ProjectSpecification{}, nil, errors.New("PRD must begin with the canonical project goal heading")
		}
		body = strings.TrimPrefix(body, "# ")
		parts := strings.SplitN(body, "\n\n", 2)
		if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" {
			return ProjectSpecification{}, nil, errors.New("PRD goal and summary are incomplete")
		}
		candidate.Goal, err = parseCanonicalQuotedString(strings.TrimSpace(parts[0]))
		if err != nil {
			return ProjectSpecification{}, nil, fmt.Errorf("PRD goal: %w", err)
		}
		rest := parts[1]
		summary := rest
		sectionBody := ""
		if sectionStart := strings.Index(rest, "\n\n## "); sectionStart >= 0 {
			summary = rest[:sectionStart]
			sectionBody = rest[sectionStart+2:]
		} else {
			summary = strings.TrimSuffix(summary, "\n")
		}
		sections, err := parseCanonicalMarkdownSections(sectionBody)
		if err != nil {
			return ProjectSpecification{}, nil, err
		}
		allowed := map[string]bool{"Personas": true, "Scope In": true, "MVP Requirements": true, "Scope Out": true, "Non-functional Requirements": true, "Constraints": true, "Definition of Done": true, "Acceptance Expectations": true, "Deferred Features": true}
		if err := rejectUnknownCanonicalSections(sections, allowed); err != nil {
			return ProjectSpecification{}, nil, err
		}
		candidate.Summary, err = parseCanonicalSummary(summary)
		if err != nil {
			return ProjectSpecification{}, nil, err
		}
		candidate.Personas, err = sections.list("Personas")
		if err != nil {
			return ProjectSpecification{}, nil, err
		}
		candidate.ScopeIn, err = sections.list("Scope In")
		if err != nil {
			return ProjectSpecification{}, nil, err
		}
		candidate.NonGoals, err = sections.list("Scope Out")
		if err != nil {
			return ProjectSpecification{}, nil, err
		}
		candidate.NonFunctionalRequirements, err = sections.list("Non-functional Requirements")
		if err != nil {
			return ProjectSpecification{}, nil, err
		}
		candidate.Constraints, err = sections.list("Constraints")
		if err != nil {
			return ProjectSpecification{}, nil, err
		}
		candidate.DefinitionOfDone, err = sections.list("Definition of Done")
		if err != nil {
			return ProjectSpecification{}, nil, err
		}
		candidate.AcceptanceExpectations, err = sections.list("Acceptance Expectations")
		if err != nil {
			return ProjectSpecification{}, nil, err
		}
		candidate.DeferredFeatures, err = sections.list("Deferred Features")
		if err != nil {
			return ProjectSpecification{}, nil, err
		}
		candidate.Requirements, err = parseCanonicalRequirements(sections.sections["MVP Requirements"], base.Requirements)
		if err != nil {
			return ProjectSpecification{}, nil, err
		}
	} else {
		if !strings.HasPrefix(body, "# Architecture Contract\n") {
			return ProjectSpecification{}, nil, errors.New("architecture document must begin with the canonical contract heading")
		}
		sections, err := parseCanonicalMarkdownSections(strings.TrimPrefix(body, "# Architecture Contract\n"))
		if err != nil {
			return ProjectSpecification{}, nil, err
		}
		allowed := map[string]bool{"Target Platforms": true, "Technology Stack": true, "Directory Structure": true, "Forbidden Dependencies": true, "Active ADRs": true, "Constraints": true}
		if err := rejectUnknownCanonicalSections(sections, allowed); err != nil {
			return ProjectSpecification{}, nil, err
		}
		if strings.TrimSpace(sections.preamble) != "" {
			return ProjectSpecification{}, nil, errors.New("unsupported content before architecture sections")
		}
		candidate.ArchitectureContract.TargetPlatforms, err = sections.list("Target Platforms")
		if err != nil {
			return ProjectSpecification{}, nil, err
		}
		candidate.ArchitectureContract.TechnologyStack, err = sections.list("Technology Stack")
		if err != nil {
			return ProjectSpecification{}, nil, err
		}
		candidate.ArchitectureContract.DirectoryStructure, err = sections.list("Directory Structure")
		if err != nil {
			return ProjectSpecification{}, nil, err
		}
		candidate.ArchitectureContract.ForbiddenDeps, err = sections.list("Forbidden Dependencies")
		if err != nil {
			return ProjectSpecification{}, nil, err
		}
		candidate.ArchitectureContract.ActiveADRs, err = sections.list("Active ADRs")
		if err != nil {
			return ProjectSpecification{}, nil, err
		}
		candidate.Constraints, err = sections.list("Constraints")
		if err != nil {
			return ProjectSpecification{}, nil, err
		}
	}
	if err := ValidateProjectSpecification(candidate); err != nil {
		return ProjectSpecification{}, nil, fmt.Errorf("invalid structured specification candidate: %w", err)
	}
	input := CanonicalDocsInput{WorkspaceID: workspaceID, ProjectID: projectID, Specification: candidate, SpecificationRev: revision, SpecificationDigest: digest}
	var rendered string
	if path == CanonicalPRDPath {
		rendered = renderPRD(input)
	} else {
		rendered = renderArchitecture(input)
	}
	if rendered != content {
		return ProjectSpecification{}, nil, errors.New("document contains noncanonical or unsupported formatting")
	}
	return candidate, changedProjectSpecificationFields(base, candidate, path), nil
}

// ParseCanonicalTaskDocument reads the complete canonical task structure.
// Each list item is a canonical JSON NodeSpec or EdgeSpec, so adding a node or
// dependency never relies on inferred defaults for hidden planning fields.
func ParseCanonicalTaskDocument(content string, base Plan, projectID, planID string, revision int64, digest string) (Plan, error) {
	return ParseCanonicalTaskDocumentWithCompletion(content, base, projectID, planID, revision, digest, nil)
}

// ParseCanonicalTaskDocumentWithCompletion preserves DB-owned completion
// markers while deriving only editable plan fields from a disk document.
func ParseCanonicalTaskDocumentWithCompletion(content string, base Plan, projectID, planID string, revision int64, digest string, completedNodeKeys map[string]bool) (Plan, error) {
	if projectID == "" || planID == "" || revision < 1 || !isDigest(digest) {
		return Plan{}, errors.New("canonical task base metadata is incomplete")
	}
	metadata := fmt.Sprintf("---\nplan_id: %s\nplan_revision: %d\nplan_digest: %s\nmultica_project_id: %s\n---\n\n", yamlString(planID), revision, yamlString(digest), yamlString(projectID))
	if !strings.HasPrefix(content, metadata) {
		return Plan{}, errors.New("TASKS metadata does not match the current plan revision")
	}
	body := strings.TrimPrefix(content, metadata)
	if !strings.HasPrefix(body, "# ") {
		return Plan{}, errors.New("TASKS must begin with the canonical plan goal heading")
	}
	goalAndSections := strings.TrimPrefix(body, "# ")
	goal, sections, hasSections := strings.Cut(goalAndSections, "\n\n## Tasks\n")
	if !hasSections || strings.TrimSpace(goal) == "" {
		return Plan{}, errors.New("TASKS goal or structured sections are incomplete")
	}
	parsedGoal, err := parseCanonicalQuotedString(strings.TrimSpace(goal))
	if err != nil {
		return Plan{}, fmt.Errorf("TASKS goal: %w", err)
	}
	if parsedGoal != base.Goal {
		return Plan{}, errors.New("TASKS cannot change the approved plan goal")
	}
	taskSection, edgeSection, hasEdges := strings.Cut(sections, "\n\n## Dependencies\n")
	if !hasEdges {
		return Plan{}, errors.New("TASKS dependency section is missing")
	}
	nodes := []NodeSpec{}
	for _, line := range strings.Split(strings.TrimSuffix(taskSection, "\n"), "\n") {
		if line == "" {
			continue
		}
		completed := false
		raw := ""
		switch {
		case strings.HasPrefix(line, "- [ ] "):
			raw = strings.TrimPrefix(line, "- [ ] ")
		case strings.HasPrefix(line, "- [x] "):
			completed = true
			raw = strings.TrimPrefix(line, "- [x] ")
		default:
			return Plan{}, fmt.Errorf("unsupported TASKS node entry %q", line)
		}
		var node NodeSpec
		if err := json.Unmarshal([]byte(raw), &node); err != nil {
			return Plan{}, fmt.Errorf("invalid structured TASKS node: %w", err)
		}
		canonical, _ := json.Marshal(node)
		if string(canonical) != raw {
			return Plan{}, errors.New("TASKS node JSON is not canonical or contains unsupported fields")
		}
		if completed != completedNodeKeys[node.Key] {
			return Plan{}, fmt.Errorf("TASKS completion marker for %q does not match current execution state", node.Key)
		}
		nodes = append(nodes, node)
	}
	for key, completed := range completedNodeKeys {
		if !completed {
			continue
		}
		found := false
		for _, node := range nodes {
			if node.Key == key {
				found = true
				break
			}
		}
		if !found {
			return Plan{}, fmt.Errorf("completed TASKS node %q cannot be removed", key)
		}
	}
	edges := []EdgeSpec{}
	for _, line := range strings.Split(strings.TrimSuffix(edgeSection, "\n"), "\n") {
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "- ") {
			return Plan{}, fmt.Errorf("unsupported TASKS dependency entry %q", line)
		}
		raw := strings.TrimPrefix(line, "- ")
		var edge EdgeSpec
		if err := json.Unmarshal([]byte(raw), &edge); err != nil {
			return Plan{}, fmt.Errorf("invalid structured TASKS dependency: %w", err)
		}
		canonical, _ := json.Marshal(edge)
		if string(canonical) != raw {
			return Plan{}, errors.New("TASKS dependency JSON is not canonical or contains unsupported fields")
		}
		edges = append(edges, edge)
	}
	candidate := base
	candidate.Goal, candidate.Nodes, candidate.Edges = parsedGoal, nodes, edges
	input := CanonicalDocsInput{ProjectID: projectID, PlanID: planID, PlanRevision: revision, PlanDigest: digest, Plan: candidate, CompletedNodeKeys: completedNodeKeys}
	rendered, err := renderTasks(input)
	if err != nil {
		return Plan{}, err
	}
	if rendered != content {
		return Plan{}, errors.New("TASKS contains noncanonical or unsupported formatting")
	}
	return candidate, nil
}

type canonicalMarkdownSections struct {
	preamble string
	sections map[string]string
}

func parseCanonicalMarkdownSections(body string) (canonicalMarkdownSections, error) {
	if strings.HasPrefix(body, "\n## ") {
		body = body[1:]
	}
	if strings.HasPrefix(body, "## ") {
		body = "\n" + body
	}
	parts := strings.Split(body, "\n## ")
	result := canonicalMarkdownSections{preamble: parts[0], sections: map[string]string{}}
	for _, part := range parts[1:] {
		heading, values, ok := strings.Cut(part, "\n")
		if !ok || strings.TrimSpace(heading) == "" {
			return canonicalMarkdownSections{}, errors.New("malformed canonical section")
		}
		if _, exists := result.sections[heading]; exists {
			return canonicalMarkdownSections{}, fmt.Errorf("duplicate canonical section %q", heading)
		}
		result.sections[heading] = values
	}
	return result, nil
}

func rejectUnknownCanonicalSections(sections canonicalMarkdownSections, allowed map[string]bool) error {
	for heading := range sections.sections {
		if !allowed[heading] {
			return fmt.Errorf("unsupported canonical section %q", heading)
		}
	}
	return nil
}

func (sections canonicalMarkdownSections) list(heading string) ([]string, error) {
	raw, exists := sections.sections[heading]
	if !exists {
		return []string{}, nil
	}
	values := []string{}
	for _, line := range strings.Split(strings.TrimSuffix(raw, "\n"), "\n") {
		if !strings.HasPrefix(line, "- ") || strings.TrimSpace(strings.TrimPrefix(line, "- ")) == "" {
			return nil, fmt.Errorf("unsupported value in canonical section %q", heading)
		}
		value, err := parseCanonicalQuotedString(strings.TrimPrefix(line, "- "))
		if err != nil {
			return nil, fmt.Errorf("canonical section %q: %w", heading, err)
		}
		values = append(values, value)
	}
	return values, nil
}

func parseCanonicalSummary(raw string) (string, error) {
	if strings.Contains(raw, "\n") || strings.TrimSpace(raw) == "" {
		return "", errors.New("PRD summary must be one non-empty paragraph")
	}
	return parseCanonicalQuotedString(strings.TrimSpace(raw))
}

func parseCanonicalRequirements(raw string, base []SpecificationRequirement) ([]SpecificationRequirement, error) {
	if raw == "" {
		return []SpecificationRequirement{}, nil
	}
	byID := make(map[string]SpecificationRequirement, len(base))
	for _, item := range base {
		byID[item.ID] = item
	}
	out := []SpecificationRequirement{}
	lines := strings.Split(strings.TrimSuffix(raw, "\n"), "\n")
	for i := 0; i < len(lines); {
		line := lines[i]
		if !strings.HasPrefix(line, "- **") {
			return nil, errors.New("unsupported MVP requirement format")
		}
		idRaw, text, ok := strings.Cut(strings.TrimPrefix(line, "- **"), ":** ")
		id, idErr := parseCanonicalQuotedString(idRaw)
		if !ok || idErr != nil || id == "" || strings.TrimSpace(text) == "" {
			return nil, errors.New("malformed MVP requirement")
		}
		text, err := parseCanonicalQuotedString(text)
		if err != nil {
			return nil, fmt.Errorf("requirement %q text: %w", id, err)
		}
		if i+2 >= len(lines) || !strings.HasPrefix(lines[i+1], "  - Rationale: ") || !strings.HasPrefix(lines[i+2], "  - Source: ") {
			return nil, fmt.Errorf("requirement %q is missing rationale or source", id)
		}
		rationale, err := parseCanonicalQuotedString(strings.TrimPrefix(lines[i+1], "  - Rationale: "))
		if err != nil {
			return nil, fmt.Errorf("requirement %q rationale: %w", id, err)
		}
		source, err := parseCanonicalQuotedString(strings.TrimPrefix(lines[i+2], "  - Source: "))
		if err != nil {
			return nil, fmt.Errorf("requirement %q source: %w", id, err)
		}
		item, exists := byID[id]
		if !exists {
			item = SpecificationRequirement{ID: id}
		}
		item.Text, item.Rationale, item.Source = text, rationale, source
		out = append(out, item)
		i += 3
	}
	return out, nil
}

func parseCanonicalQuotedString(raw string) (string, error) {
	var value string
	if err := json.Unmarshal([]byte(raw), &value); err != nil || strconv.Quote(value) != raw {
		return "", errors.New("value must be a canonical JSON string")
	}
	return value, nil
}

func changedProjectSpecificationFields(base, candidate ProjectSpecification, path string) []string {
	fields := []string{}
	add := func(name string, before, after any) {
		if !reflect.DeepEqual(before, after) {
			fields = append(fields, name)
		}
	}
	addStrings := func(name string, before, after []string) {
		if len(before) != len(after) {
			fields = append(fields, name)
			return
		}
		for i := range before {
			if before[i] != after[i] {
				fields = append(fields, name)
				return
			}
		}
	}
	if path == CanonicalPRDPath {
		add("goal", base.Goal, candidate.Goal)
		add("summary", base.Summary, candidate.Summary)
		addStrings("personas", base.Personas, candidate.Personas)
		addStrings("scope_in", base.ScopeIn, candidate.ScopeIn)
		if !equalRequirements(base.Requirements, candidate.Requirements) {
			fields = append(fields, "requirements")
		}
		addStrings("non_goals", base.NonGoals, candidate.NonGoals)
		addStrings("non_functional_requirements", base.NonFunctionalRequirements, candidate.NonFunctionalRequirements)
		addStrings("constraints", base.Constraints, candidate.Constraints)
		addStrings("definition_of_done", base.DefinitionOfDone, candidate.DefinitionOfDone)
		addStrings("acceptance_expectations", base.AcceptanceExpectations, candidate.AcceptanceExpectations)
		addStrings("deferred_features", base.DeferredFeatures, candidate.DeferredFeatures)
	} else {
		addStrings("constraints", base.Constraints, candidate.Constraints)
		addStrings("architecture_contract.target_platforms", base.ArchitectureContract.TargetPlatforms, candidate.ArchitectureContract.TargetPlatforms)
		addStrings("architecture_contract.technology_stack", base.ArchitectureContract.TechnologyStack, candidate.ArchitectureContract.TechnologyStack)
		addStrings("architecture_contract.directory_structure", base.ArchitectureContract.DirectoryStructure, candidate.ArchitectureContract.DirectoryStructure)
		addStrings("architecture_contract.forbidden_deps", base.ArchitectureContract.ForbiddenDeps, candidate.ArchitectureContract.ForbiddenDeps)
		addStrings("architecture_contract.active_adrs", base.ArchitectureContract.ActiveADRs, candidate.ArchitectureContract.ActiveADRs)
	}
	return fields
}

func equalRequirements(a, b []SpecificationRequirement) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func canonicalDocument(path, content string) CanonicalDocument {
	sum := sha256.Sum256([]byte(content))
	return CanonicalDocument{Path: path, Content: content, Digest: hex.EncodeToString(sum[:])}
}

func renderPRD(input CanonicalDocsInput) string {
	var b strings.Builder
	fmt.Fprintf(&b, "---\nmultica_project_id: %s\nspec_revision: %d\nspec_digest: %s\n---\n\n# %s\n\n%s\n", yamlString(input.ProjectID), input.SpecificationRev, yamlString(input.SpecificationDigest), strconv.Quote(input.Specification.Goal), strconv.Quote(input.Specification.Summary))
	writeMarkdownList(&b, "Personas", input.Specification.Personas)
	writeMarkdownList(&b, "Scope In", input.Specification.ScopeIn)
	writeRequirementList(&b, input.Specification.Requirements)
	writeMarkdownList(&b, "Scope Out", input.Specification.NonGoals)
	writeMarkdownList(&b, "Non-functional Requirements", input.Specification.NonFunctionalRequirements)
	writeMarkdownList(&b, "Constraints", input.Specification.Constraints)
	writeMarkdownList(&b, "Definition of Done", input.Specification.DefinitionOfDone)
	writeMarkdownList(&b, "Acceptance Expectations", input.Specification.AcceptanceExpectations)
	writeMarkdownList(&b, "Deferred Features", input.Specification.DeferredFeatures)
	return b.String()
}

func renderArchitecture(input CanonicalDocsInput) string {
	var b strings.Builder
	fmt.Fprintf(&b, "---\nmultica_project_id: %s\nspec_revision: %d\nspec_digest: %s\n---\n\n# Architecture Contract\n\n", yamlString(input.ProjectID), input.SpecificationRev, yamlString(input.SpecificationDigest))
	contract := input.Specification.ArchitectureContract
	writeMarkdownList(&b, "Target Platforms", contract.TargetPlatforms)
	writeMarkdownList(&b, "Technology Stack", contract.TechnologyStack)
	writeMarkdownList(&b, "Directory Structure", contract.DirectoryStructure)
	writeMarkdownList(&b, "Forbidden Dependencies", contract.ForbiddenDeps)
	writeMarkdownList(&b, "Active ADRs", contract.ActiveADRs)
	writeMarkdownList(&b, "Constraints", input.Specification.Constraints)
	return b.String()
}

func renderTasks(input CanonicalDocsInput) (string, error) {
	if input.PlanRevision < 1 {
		return "", errors.New("canonical tasks require an approved plan revision")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "---\nplan_id: %s\nplan_revision: %d\nplan_digest: %s\nmultica_project_id: %s\n---\n\n# %s\n\n## Tasks\n", yamlString(input.PlanID), input.PlanRevision, yamlString(input.PlanDigest), yamlString(input.ProjectID), strconv.Quote(input.Plan.Goal))
	for _, node := range input.Plan.Nodes {
		raw, err := json.Marshal(node)
		if err != nil {
			return "", fmt.Errorf("encode TASKS node %q: %w", node.Key, err)
		}
		marker := " "
		if input.CompletedNodeKeys[node.Key] {
			marker = "x"
		}
		fmt.Fprintf(&b, "- [%s] %s\n", marker, raw)
	}
	b.WriteString("\n## Dependencies\n")
	for _, edge := range input.Plan.Edges {
		raw, err := json.Marshal(edge)
		if err != nil {
			return "", fmt.Errorf("encode TASKS dependency %q to %q: %w", edge.From, edge.To, err)
		}
		fmt.Fprintf(&b, "- %s\n", raw)
	}
	return b.String(), nil
}

func writeMarkdownList(b *strings.Builder, heading string, values []string) {
	if len(values) == 0 {
		return
	}
	fmt.Fprintf(b, "\n## %s\n", heading)
	for _, value := range values {
		fmt.Fprintf(b, "- %s\n", strconv.Quote(value))
	}
}

func writeRequirementList(b *strings.Builder, values []SpecificationRequirement) {
	if len(values) == 0 {
		return
	}
	b.WriteString("\n## MVP Requirements\n")
	for i, requirement := range values {
		id := strings.TrimSpace(requirement.ID)
		if id == "" {
			id = fmt.Sprintf("REQ-%03d", i+1)
		}
		fmt.Fprintf(b, "- **%s:** %s\n  - Rationale: %s\n  - Source: %s\n", strconv.Quote(id), strconv.Quote(requirement.Text), strconv.Quote(requirement.Rationale), strconv.Quote(requirement.Source))
	}
}

func yamlString(value string) string { return strconv.Quote(value) }

func isDigest(value string) bool {
	if len(value) != 64 || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

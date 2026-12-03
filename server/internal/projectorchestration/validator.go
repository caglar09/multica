package projectorchestration

import (
	"errors"
	"fmt"
	"strings"
)

var ErrInvalidPlan = errors.New("invalid autonomous project plan")

const DefaultMaxNodes = 100

var validKinds = map[NodeKind]struct{}{
	NodeResearch: {}, NodeProduct: {}, NodeArchitecture: {}, NodeDesign: {},
	NodeImplementation: {}, NodeMigration: {}, NodeIntegration: {}, NodeReview: {},
	NodeQA: {}, NodeSecurity: {}, NodeRelease: {}, NodeDeploy: {}, NodeObserve: {},
	NodeIncident: {},
}

var validRisks = map[RiskLevel]struct{}{
	RiskLow: {}, RiskMedium: {}, RiskHigh: {}, RiskCritical: {},
}

var validDependencies = map[DependencyType]struct{}{
	DependencyHard: {}, DependencySoft: {}, DependencyArtifact: {},
}

var validArtifactTypes = map[string]struct{}{
	"product_spec": {}, "architecture": {}, "api_contract": {}, "data_model": {},
	"test_plan": {}, "implementation_handoff": {}, "review": {}, "security_review": {},
	"qa_report": {}, "qa_handoff": {}, "integration_report": {}, "release_manifest": {},
	"deployment_record": {}, "incident_report": {}, "postmortem": {}, "generic": {},
}

func DefaultPolicy() Policy {
	return Policy{
		Autonomy:        AutonomyDevelopment,
		Runtime:         RuntimeInheritMika,
		SkillsAutomatic: true,
		Approvals: ApprovalPolicy{
			DatabaseMigration: true,
			ProductionDeploy:  true,
			MajorDependency:   true,
			CriticalRisk:      true,
		},
		Budget: BudgetPolicy{
			MaxParallelNodes: 4,
			MaxTotalAttempts: 100,
		},
	}
}

func ValidatePlan(plan Plan, maxNodes int) error {
	if plan.Version != CurrentPlanVersion {
		return fmt.Errorf("%w: unsupported version %d", ErrInvalidPlan, plan.Version)
	}
	if strings.TrimSpace(plan.Goal) == "" {
		return fmt.Errorf("%w: goal is required", ErrInvalidPlan)
	}
	if strings.TrimSpace(plan.Specification.Summary) == "" {
		return fmt.Errorf("%w: specification.summary is required", ErrInvalidPlan)
	}
	if len(plan.Specification.Requirements) == 0 {
		return fmt.Errorf("%w: at least one requirement is required", ErrInvalidPlan)
	}
	if len(plan.Specification.DefinitionOfDone) == 0 {
		return fmt.Errorf("%w: definition_of_done is required", ErrInvalidPlan)
	}
	if maxNodes <= 0 {
		maxNodes = DefaultMaxNodes
	}
	if len(plan.Nodes) == 0 || len(plan.Nodes) > maxNodes {
		return fmt.Errorf("%w: node count must be between 1 and %d", ErrInvalidPlan, maxNodes)
	}
	if err := validatePolicy(plan.Policy); err != nil {
		return err
	}

	nodes := make(map[string]NodeSpec, len(plan.Nodes))
	hasEpic := false
	for i, node := range plan.Nodes {
		node.Key = strings.TrimSpace(node.Key)
		if node.Key == "" {
			return fmt.Errorf("%w: nodes[%d].key is required", ErrInvalidPlan, i)
		}
		if _, exists := nodes[node.Key]; exists {
			return fmt.Errorf("%w: duplicate node key %q", ErrInvalidPlan, node.Key)
		}
		trimmedParentEpicKey := strings.TrimSpace(node.ParentEpicKey)
		if trimmedParentEpicKey != node.ParentEpicKey {
			return fmt.Errorf("%w: node %q has a non-canonical parent_epic_key", ErrInvalidPlan, node.Key)
		}
		node.ParentEpicKey = trimmedParentEpicKey
		hasEpic = hasEpic || node.IsEpic
		if node.IsEpic && node.ParentEpicKey != "" {
			return fmt.Errorf("%w: epic node %q cannot have a parent epic", ErrInvalidPlan, node.Key)
		}
		if !node.IsEpic && node.ParentEpicKey == node.Key {
			return fmt.Errorf("%w: node %q cannot be its own epic", ErrInvalidPlan, node.Key)
		}
		if _, ok := validKinds[node.Kind]; !ok {
			return fmt.Errorf("%w: node %q has unsupported kind %q", ErrInvalidPlan, node.Key, node.Kind)
		}
		if strings.TrimSpace(node.Title) == "" {
			return fmt.Errorf("%w: node %q title is required", ErrInvalidPlan, node.Key)
		}
		if _, ok := validRisks[node.Risk]; !ok {
			return fmt.Errorf("%w: node %q has unsupported risk %q", ErrInvalidPlan, node.Key, node.Risk)
		}
		if node.MaxAttempts <= 0 || node.MaxAttempts > 20 {
			return fmt.Errorf("%w: node %q max_attempts must be between 1 and 20", ErrInvalidPlan, node.Key)
		}
		if requiresAcceptance(node.Kind) && len(node.AcceptanceCriteria) == 0 {
			return fmt.Errorf("%w: node %q requires acceptance criteria", ErrInvalidPlan, node.Key)
		}
		nodes[node.Key] = node
	}
	if hasEpic {
		for _, node := range nodes {
			if !node.IsEpic && node.ParentEpicKey == "" {
				return fmt.Errorf("%w: Task node %q must belong to an Epic", ErrInvalidPlan, node.Key)
			}
		}
	}
	for _, node := range nodes {
		if node.ParentEpicKey == "" {
			continue
		}
		parent, ok := nodes[node.ParentEpicKey]
		if !ok || !parent.IsEpic {
			return fmt.Errorf("%w: node %q references unknown parent epic %q", ErrInvalidPlan, node.Key, node.ParentEpicKey)
		}
		if node.IsEpic {
			return fmt.Errorf("%w: nested epics are not supported", ErrInvalidPlan)
		}
	}

	seenEdges := make(map[string]struct{}, len(plan.Edges))
	adj := make(map[string][]string, len(nodes))
	indegree := make(map[string]int, len(nodes))
	for key := range nodes {
		indegree[key] = 0
	}
	for i, edge := range plan.Edges {
		edge.From = strings.TrimSpace(edge.From)
		edge.To = strings.TrimSpace(edge.To)
		if edge.From == "" || edge.To == "" || edge.From == edge.To {
			return fmt.Errorf("%w: edges[%d] has invalid endpoints", ErrInvalidPlan, i)
		}
		if _, ok := nodes[edge.From]; !ok {
			return fmt.Errorf("%w: edge source %q is unknown", ErrInvalidPlan, edge.From)
		}
		if _, ok := nodes[edge.To]; !ok {
			return fmt.Errorf("%w: edge target %q is unknown", ErrInvalidPlan, edge.To)
		}
		if _, ok := validDependencies[edge.Type]; !ok {
			return fmt.Errorf("%w: edge %s -> %s has invalid type %q", ErrInvalidPlan, edge.From, edge.To, edge.Type)
		}
		edge.RequiredArtifactType = strings.TrimSpace(edge.RequiredArtifactType)
		if edge.Type == DependencyArtifact {
			if _, ok := validArtifactTypes[edge.RequiredArtifactType]; !ok {
				return fmt.Errorf("%w: artifact edge %s -> %s requires a supported required_artifact_type", ErrInvalidPlan, edge.From, edge.To)
			}
		} else if edge.RequiredArtifactType != "" {
			return fmt.Errorf("%w: non-artifact edge %s -> %s cannot declare required_artifact_type", ErrInvalidPlan, edge.From, edge.To)
		}
		identity := edge.From + "\x00" + edge.To + "\x00" + string(edge.Type) + "\x00" + edge.RequiredArtifactType
		if _, exists := seenEdges[identity]; exists {
			return fmt.Errorf("%w: duplicate edge %s -> %s", ErrInvalidPlan, edge.From, edge.To)
		}
		seenEdges[identity] = struct{}{}
		if edge.Type == DependencyHard || edge.Type == DependencyArtifact {
			adj[edge.From] = append(adj[edge.From], edge.To)
			indegree[edge.To]++
		}
	}

	queue := make([]string, 0, len(nodes))
	for key, degree := range indegree {
		if degree == 0 {
			queue = append(queue, key)
		}
	}
	visited := 0
	for len(queue) > 0 {
		key := queue[0]
		queue = queue[1:]
		visited++
		for _, next := range adj[key] {
			indegree[next]--
			if indegree[next] == 0 {
				queue = append(queue, next)
			}
		}
	}
	if visited != len(nodes) {
		return fmt.Errorf("%w: hard dependency graph contains a cycle", ErrInvalidPlan)
	}

	if err := validateLifecycle(plan); err != nil {
		return err
	}
	if len(plan.Specification.RequirementDetails) == 0 {
		return fmt.Errorf("%w: %w: rich specification requirements are required for new plans", ErrInvalidPlan, ErrInvalidRequirementCoverage)
	}
	for _, node := range plan.Nodes {
		if !node.IsEpic && requiresRequirementTraceability(node.Kind) && len(node.RequirementIDs) == 0 {
			return fmt.Errorf("%w: %w: node %q requires at least one requirement ID", ErrInvalidPlan, ErrInvalidRequirementCoverage, node.Key)
		}
	}
	if err := ValidateRequirementCoverage(plan); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidPlan, err)
	}
	return nil
}

func requiresRequirementTraceability(kind NodeKind) bool {
	switch kind {
	case NodeImplementation, NodeMigration, NodeReview, NodeQA:
		return true
	default:
		return false
	}
}

func validatePolicy(policy Policy) error {
	switch policy.Autonomy {
	case AutonomyAssisted, AutonomyDevelopment, AutonomyDelivery, AutonomyClosedLoop:
	default:
		return fmt.Errorf("%w: invalid autonomy level %q", ErrInvalidPlan, policy.Autonomy)
	}
	switch policy.Runtime {
	case RuntimeManual, RuntimeInheritMika, RuntimeAuto:
	default:
		return fmt.Errorf("%w: invalid runtime policy %q", ErrInvalidPlan, policy.Runtime)
	}
	if policy.Budget.MaxParallelNodes <= 0 || policy.Budget.MaxParallelNodes > 64 {
		return fmt.Errorf("%w: max_parallel_nodes must be between 1 and 64", ErrInvalidPlan)
	}
	if policy.Budget.MaxTotalAttempts <= 0 {
		return fmt.Errorf("%w: max_total_attempts must be positive", ErrInvalidPlan)
	}
	return nil
}

func HardenPlan(plan Plan) Plan {
	for i := range plan.Nodes {
		impact := AssessImpact(plan.Nodes[i], plan.Policy)
		if riskRank(impact.Level) > riskRank(plan.Nodes[i].Risk) {
			plan.Nodes[i].Risk = impact.Level
		}
	}
	return plan
}

// EnsureLifecycle deterministically completes mandatory safety/quality stages
// that the planner omitted. The LLM remains responsible for decomposition, but
// backend-owned safeguards must not depend on a second model repair succeeding.
//
// Synthesized nodes are terminal/downstream nodes with deterministic keys, so
// adding them cannot create a cycle. A later validator pass remains
// authoritative and rejects the plan if any other invariant is still broken.
func EnsureLifecycle(plan Plan) Plan {
	for pass := 0; pass < 3; pass++ {
		byKey := make(map[string]NodeSpec, len(plan.Nodes))
		adj := make(map[string][]string, len(plan.Nodes))
		for _, node := range plan.Nodes {
			byKey[node.Key] = node
		}
		for _, edge := range plan.Edges {
			if edge.Type == DependencyHard || edge.Type == DependencyArtifact {
				adj[edge.From] = append(adj[edge.From], edge.To)
			}
		}

		changed := false
		addGate := func(source NodeSpec, kind NodeKind, suffix, title, family string, risk RiskLevel, criteria string) {
			if kind == NodeReview {
				hasDirectReview := false
				for _, targetKey := range adj[source.Key] {
					target, exists := byKey[targetKey]
					if !exists || target.Kind != NodeReview {
						continue
					}
					hasDirectReview = true
					target.AcceptanceCriteria = append([]string(nil), source.AcceptanceCriteria...)
					target.RequirementIDs = append([]string(nil), source.RequirementIDs...)
					byKey[targetKey] = target
					for i := range plan.Nodes {
						if plan.Nodes[i].Key == targetKey {
							plan.Nodes[i] = target
							changed = true
							break
						}
					}
				}
				if hasDirectReview {
					return
				}
			} else if hasDownstreamKind(source.Key, kind, byKey, adj) {
				return
			}
			key := source.Key + "__" + suffix
			for collision := 2; ; collision++ {
				_, exists := byKey[key]
				if !exists && !hasPath(key, source.Key, adj) {
					break
				}
				key = fmt.Sprintf("%s__%s_%d", source.Key, suffix, collision)
			}
			acceptanceCriteria := []string{criteria}
			if kind == NodeReview {
				acceptanceCriteria = append([]string(nil), source.AcceptanceCriteria...)
			}
			gate := NodeSpec{
				Key:                  key,
				ParentEpicKey:        source.ParentEpicKey,
				RequirementIDs:       append([]string(nil), source.RequirementIDs...),
				Kind:                 kind,
				Title:                title + ": " + source.Title,
				Description:          "Backend-synthesized mandatory lifecycle gate for " + source.Key + ".",
				Priority:             source.Priority,
				RequiredRoleFamily:   family,
				RequiredCapabilities: []string{suffix},
				AcceptanceCriteria:   acceptanceCriteria,
				Risk:                 risk,
				MaxAttempts:          3,
			}
			plan.Nodes = append(plan.Nodes, gate)
			plan.Edges = append(plan.Edges, EdgeSpec{
				From: source.Key, To: key, Type: DependencyHard,
			})
			byKey[key] = gate
			adj[source.Key] = append(adj[source.Key], key)
			changed = true
		}

		// Snapshot the pass input; newly synthesized integration nodes are
		// processed on the next pass and receive their own independent review.
		nodes := append([]NodeSpec(nil), plan.Nodes...)
		for _, node := range nodes {
			if node.IsEpic {
				continue
			}
			if node.Kind != NodeImplementation && node.Kind != NodeMigration && node.Kind != NodeIntegration {
				continue
			}
			addGate(
				node, NodeReview, "independent_review", "Independent review", "review",
				RiskMedium, "Independent reviewer verifies acceptance criteria and reports a pass/fail verdict.",
			)
			impact := AssessImpact(node, plan.Policy)
			for _, gate := range impact.RequiredGates {
				switch gate {
				case "security":
					addGate(
						node, NodeSecurity, "security_gate", "Security verification", "security",
						RiskHigh, "Security-sensitive behavior is verified with recorded evidence.",
					)
				case "acceptance":
					addGate(
						node, NodeQA, "qa_gate", "Acceptance QA", "qa",
						RiskMedium, "Acceptance criteria are verified with reproducible evidence.",
					)
				case "integration_test", "migration":
					if node.Kind != NodeIntegration {
						addGate(
							node, NodeIntegration, "integration_gate", "Integration verification", "",
							RiskMedium, "Affected components integrate successfully and regression checks pass.",
						)
					}
				}
			}
		}
		if !changed {
			break
		}
	}
	return plan
}

func hasPath(from, to string, adj map[string][]string) bool {
	visited := make(map[string]struct{})
	stack := []string{from}
	for len(stack) > 0 {
		last := len(stack) - 1
		current := stack[last]
		stack = stack[:last]
		if current == to {
			return true
		}
		if _, ok := visited[current]; ok {
			continue
		}
		visited[current] = struct{}{}
		stack = append(stack, adj[current]...)
	}
	return false
}

func validateLifecycle(plan Plan) error {
	byKey := make(map[string]NodeSpec, len(plan.Nodes))
	adj := make(map[string][]string, len(plan.Nodes))
	for _, node := range plan.Nodes {
		byKey[node.Key] = node
	}
	for _, edge := range plan.Edges {
		if edge.Type == DependencyHard || edge.Type == DependencyArtifact {
			adj[edge.From] = append(adj[edge.From], edge.To)
		}
	}

	hasImplementation := false
	for _, node := range plan.Nodes {
		if node.IsEpic {
			continue
		}
		switch node.Kind {
		case NodeImplementation, NodeMigration, NodeIntegration:
			hasImplementation = true
		case NodeDeploy:
			if plan.Policy.Autonomy == AutonomyAssisted || plan.Policy.Autonomy == AutonomyDevelopment {
				return fmt.Errorf("%w: deploy node requires delivery or closed_loop autonomy", ErrInvalidPlan)
			}
		case NodeObserve, NodeIncident:
			if plan.Policy.Autonomy != AutonomyClosedLoop {
				return fmt.Errorf("%w: %s node requires closed_loop autonomy", ErrInvalidPlan, node.Kind)
			}
		}
	}

	if hasImplementation {
		for _, node := range plan.Nodes {
			if node.IsEpic {
				continue
			}
			if node.Kind != NodeImplementation && node.Kind != NodeMigration && node.Kind != NodeIntegration {
				continue
			}
			hasDirectReview := false
			for _, targetKey := range adj[node.Key] {
				target, exists := byKey[targetKey]
				if !exists || target.Kind != NodeReview {
					continue
				}
				hasDirectReview = true
				if !sameStringSet(node.AcceptanceCriteria, target.AcceptanceCriteria) || !sameStringSet(node.RequirementIDs, target.RequirementIDs) {
					return fmt.Errorf("%w: review node %q must use the acceptance criteria and requirement IDs from implementation node %q", ErrInvalidPlan, target.Key, node.Key)
				}
			}
			if !hasDirectReview {
				return fmt.Errorf("%w: node %q requires a directly linked independent review", ErrInvalidPlan, node.Key)
			}
			impact := AssessImpact(node, plan.Policy)
			for _, gate := range impact.RequiredGates {
				switch gate {
				case "security":
					if !hasDownstreamKind(node.Key, NodeSecurity, byKey, adj) {
						return fmt.Errorf("%w: node %q requires a downstream security node", ErrInvalidPlan, node.Key)
					}
				case "acceptance":
					if !hasDownstreamKind(node.Key, NodeQA, byKey, adj) {
						return fmt.Errorf("%w: node %q requires a downstream QA node", ErrInvalidPlan, node.Key)
					}
				case "integration_test", "migration":
					if node.Kind != NodeIntegration && !hasDownstreamKind(node.Key, NodeIntegration, byKey, adj) {
						return fmt.Errorf("%w: node %q requires a downstream integration node", ErrInvalidPlan, node.Key)
					}
				}
			}
		}
	}
	return nil
}

func hasDownstreamKind(
	start string,
	want NodeKind,
	nodes map[string]NodeSpec,
	adj map[string][]string,
) bool {
	seen := map[string]struct{}{start: {}}
	queue := append([]string(nil), adj[start]...)
	for len(queue) > 0 {
		key := queue[0]
		queue = queue[1:]
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		if node, ok := nodes[key]; ok && node.Kind == want {
			return true
		}
		queue = append(queue, adj[key]...)
	}
	return false
}

func requiresAcceptance(kind NodeKind) bool {
	switch kind {
	case NodeResearch, NodeProduct, NodeArchitecture, NodeDesign, NodeObserve:
		return false
	default:
		return true
	}
}

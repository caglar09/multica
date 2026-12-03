package projectorchestration

import "strings"

const ScopingReadinessThreshold = 85

type ScopingQuestion struct {
	ID               string   `json:"id"`
	Question         string   `json:"question"`
	SuggestedAnswers []string `json:"suggested_answers,omitempty"`
}

type ScopingAssessment struct {
	ReadinessScore    int               `json:"readiness_score"`
	MissingDimensions []string          `json:"missing_dimensions"`
	Questions         []ScopingQuestion `json:"questions"`
	Ready             bool              `json:"ready"`
}

func AssessScoping(spec ProjectSpecification) ScopingAssessment {
	dimensions := []struct {
		id    string
		ready bool
		q     ScopingQuestion
	}{
		{"goal", strings.TrimSpace(spec.Goal) != "", ScopingQuestion{ID: "goal", Question: "What outcome should this project deliver?"}},
		{"personas", len(nonEmpty(spec.Personas)) > 0, ScopingQuestion{ID: "personas", Question: "Who will use this product?"}},
		{"scope_in", len(nonEmpty(spec.ScopeIn)) > 0, ScopingQuestion{ID: "scope_in", Question: "What should the first version include?"}},
		{"non_goals", len(nonEmpty(spec.NonGoals)) > 0, ScopingQuestion{ID: "non_goals", Question: "What should this project leave out?"}},
		{"requirements", len(spec.Requirements) > 0, ScopingQuestion{ID: "requirements", Question: "What must the product do?"}},
		{"non_functional_requirements", len(nonEmpty(spec.NonFunctionalRequirements)) > 0, ScopingQuestion{ID: "non_functional_requirements", Question: "What quality, security, performance, or reliability expectations must it meet?"}},
		{"constraints", len(nonEmpty(spec.Constraints)) > 0, ScopingQuestion{ID: "constraints", Question: "What constraints must the team follow?"}},
		{"definition_of_done", len(nonEmpty(spec.DefinitionOfDone)) > 0, ScopingQuestion{ID: "definition_of_done", Question: "How will you know the work is complete?"}},
		{"target_platforms", len(nonEmpty(spec.ArchitectureContract.TargetPlatforms)) > 0, ScopingQuestion{ID: "target_platforms", Question: "Which platforms should the first version support?"}},
	}
	result := ScopingAssessment{MissingDimensions: []string{}, Questions: []ScopingQuestion{}}
	readyCount := 0
	for _, dimension := range dimensions {
		if dimension.ready {
			readyCount++
			continue
		}
		result.MissingDimensions = append(result.MissingDimensions, dimension.id)
		result.Questions = append(result.Questions, dimension.q)
	}
	result.ReadinessScore = readyCount * 100 / len(dimensions)
	result.Ready = result.ReadinessScore >= ScopingReadinessThreshold && len(nonEmpty(spec.NonFunctionalRequirements)) > 0
	return result
}

func nonEmpty(values []string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			result = append(result, value)
		}
	}
	return result
}

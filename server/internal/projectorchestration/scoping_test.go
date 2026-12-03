package projectorchestration

import "testing"

func TestAssessScopingRequiresReadinessThreshold(t *testing.T) {
	spec := ProjectSpecification{
		Goal: "Ship a usable product", Personas: []string{"operators"}, ScopeIn: []string{"dashboard"},
		Requirements: []SpecificationRequirement{{ID: "REQ-001", Text: "Users can sign in"}},
		Constraints:  []string{"Use existing auth"}, DefinitionOfDone: []string{"Tests pass"},
	}
	assessment := AssessScoping(spec)
	if assessment.Ready || assessment.ReadinessScore != 66 || len(assessment.MissingDimensions) != 3 {
		t.Fatalf("unexpected partial scoping assessment: %+v", assessment)
	}
	spec.NonGoals = []string{"native app"}
	spec.ArchitectureContract.TargetPlatforms = []string{"web"}
	assessment = AssessScoping(spec)
	if assessment.Ready || assessment.ReadinessScore != 88 || !containsScopingDimension(assessment.MissingDimensions, "non_functional_requirements") {
		t.Fatalf("scoping became ready without an explicit NFR answer: %+v", assessment)
	}
	spec.NonFunctionalRequirements = []string{"No additional performance requirements for the MVP."}
	assessment = AssessScoping(spec)
	if !assessment.Ready || assessment.ReadinessScore != 100 || len(assessment.Questions) != 0 {
		t.Fatalf("complete specification was not ready: %+v", assessment)
	}
}

func containsScopingDimension(dimensions []string, want string) bool {
	for _, dimension := range dimensions {
		if dimension == want {
			return true
		}
	}
	return false
}

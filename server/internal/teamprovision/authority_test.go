package teamprovision

import "testing"

func TestValidatePlanRequiresEngineeringAndIndependentVerification(t *testing.T) {
	plan := Plan{ImplementationRole: RoleBackendEngineer, Roles: []RoleSpec{
		roleSpec(RoleProductManager), roleSpec(RoleBackendEngineer), roleSpec(RoleQAEngineer),
	}}
	if err := ValidatePlan(plan); err != nil {
		t.Fatalf("valid team rejected: %v", err)
	}
	plan.Roles = plan.Roles[:2]
	if err := ValidatePlan(plan); err == nil {
		t.Fatal("team without verification role accepted")
	}
}

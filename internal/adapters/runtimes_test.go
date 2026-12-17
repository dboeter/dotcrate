package adapters

import (
	"slices"
	"testing"

	"github.com/dboeter/dotcrate/internal/plan"
)

// An adapter that registered its planner without registerRuntime would
// plan installs yet be missing from dotcrate init's install.yml.
func TestEveryPlannerButSharedIsARuntime(t *testing.T) {
	var names []string
	for _, rt := range Runtimes() {
		if rt.Marker == "" {
			t.Errorf("runtime %s has no detection marker", rt.Name)
		}
		names = append(names, rt.Name)
	}
	owners := slices.DeleteFunc(plan.Owners(), func(o string) bool { return o == "shared" })
	if len(names) == 0 || !slices.Equal(names, owners) {
		t.Fatalf("Runtimes() = %v, planners other than shared = %v", names, owners)
	}
}

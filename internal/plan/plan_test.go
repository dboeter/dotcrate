package plan

import (
	"fmt"
	"strings"
	"testing"
)

func resetPlanners() { planners = map[string]PlannerFunc{} }

func TestLine(t *testing.T) {
	r := Record{
		Kind:        "render",
		Owner:       "shared",
		Source:      "/repo/skills/a/SKILL.md",
		Destination: "/home/u/.rt/skills/a/SKILL.md",
		Argument:    "managed",
		Renderer:    "identity",
	}
	want := "render|shared|/repo/skills/a/SKILL.md|/home/u/.rt/skills/a/SKILL.md|managed"
	if line := r.Line(); line != want {
		t.Fatalf("Line() = %q, want %q", line, want)
	}
}

func TestComposeSharedFirstThenSortedOwners(t *testing.T) {
	resetPlanners()
	one := func(owner string) PlannerFunc {
		return func(cfg Config, home string) ([]Record, error) {
			return []Record{{Kind: "seed", Owner: owner, Source: "/r/s", Destination: "/h/" + owner}}, nil
		}
	}
	RegisterPlanner("bbb", one("bbb"))
	RegisterPlanner("shared", one("shared"))
	RegisterPlanner("aaa", one("aaa"))
	records, err := Compose(Config{RepoRoot: "/r"}, "/h")
	if err != nil {
		t.Fatal(err)
	}
	var owners []string
	for _, r := range records {
		owners = append(owners, r.Owner)
	}
	if got, want := strings.Join(owners, ","), "shared,aaa,bbb"; got != want {
		t.Fatalf("compose order = %s, want %s", got, want)
	}
}

// matrix: block
func TestComposeRejectsNondeterministicPlanner(t *testing.T) {
	resetPlanners()
	n := 0
	RegisterPlanner("flaky", func(cfg Config, home string) ([]Record, error) {
		n++
		return []Record{{Kind: "seed", Owner: "flaky", Source: fmt.Sprintf("/r/%d", n), Destination: "/h/x"}}, nil
	})
	_, err := Compose(Config{RepoRoot: "/r"}, "/h")
	if err == nil || !strings.Contains(err.Error(), "flaky") || !strings.Contains(err.Error(), "nondeterministic") {
		t.Fatalf("want nondeterminism error naming the owner, got %v", err)
	}
}

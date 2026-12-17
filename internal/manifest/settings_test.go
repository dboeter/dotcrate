package manifest

import (
	"slices"
	"strings"
	"testing"
)

func TestSaveInstallKeepsSettings(t *testing.T) {
	orig := []byte("runtimes:\n  claude:\n    skills: all\n    settings: settings/claude.json\n    instructions: instructions/claude.md\n")
	in, err := ParseInstall(orig)
	if err != nil {
		t.Fatal(err)
	}
	if in.Runtimes["claude"].Settings != "settings/claude.json" || !slices.Equal(in.Runtimes["claude"].Instructions, FileList{"instructions/claude.md"}) {
		t.Fatalf("parsed %+v", in.Runtimes["claude"])
	}
	rt := in.Runtimes["claude"].Clone()
	rt.SetList("skills", IncludeList{Names: []string{"a"}})
	in.Runtimes["claude"] = rt
	out, err := SaveInstall(orig, in)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "settings: settings/claude.json") || !strings.Contains(string(out), "skills: [a]") ||
		!strings.Contains(string(out), "instructions: instructions/claude.md") {
		t.Fatalf("saved:\n%s", out)
	}
}

// instructions takes a sequence of files, kept in order, and a save of
// another key keeps the sequence as written.
func TestInstructionsListParsesAndSurvivesASave(t *testing.T) {
	orig := []byte("runtimes:\n  claude:\n    skills: all\n    instructions:\n      - instructions/shared.md\n      - instructions/claude.md\n")
	in, err := ParseInstall(orig)
	if err != nil {
		t.Fatal(err)
	}
	if got := in.Runtimes["claude"].Instructions; !slices.Equal(got, FileList{"instructions/shared.md", "instructions/claude.md"}) {
		t.Fatalf("parsed %v", got)
	}
	rt := in.Runtimes["claude"].Clone()
	rt.SetList("skills", IncludeList{Names: []string{"a"}})
	in.Runtimes["claude"] = rt
	out, err := SaveInstall(orig, in)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "    instructions:\n      - instructions/shared.md\n      - instructions/claude.md\n") {
		t.Fatalf("saved:\n%s", out)
	}
	for _, bad := range []string{"instructions: {a: b}", "instructions: [a, \"\"]"} {
		if _, err := ParseInstall([]byte("runtimes:\n  claude:\n    " + bad + "\n")); err == nil {
			t.Fatalf("%s parsed", bad)
		}
	}
}

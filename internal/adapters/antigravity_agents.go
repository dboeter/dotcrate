package adapters

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// The translation from a Claude Code agent definition to an agy agent.md
// follows agy's own Claude migration guide (agy 1.5.12 built-in docs, read
// 2026-11-19). It is a mapping between runtimes, which ADR 0011 rejected
// for hooks; chosen here as the cheap first step, replaceable by
// per-runtime frontmatter blocks.

// agyTools maps a Claude Code tool grant to agy's tool names.
var agyTools = map[string][]string{
	"Read":      {"read_file"},
	"Glob":      {"read_file"},
	"Grep":      {"read_file"},
	"Edit":      {"edit_file"},
	"MultiEdit": {"edit_file"},
	"Write":     {"write_file"},
	"Bash":      {"run_command", "manage_task"},
	"WebSearch": {"search_web"},
	"WebFetch":  {"search_web"},
}

// agyAllTools stands in for an absent tools key: Claude Code reads that as
// every tool, agy as a small read-only default.
var agyAllTools = []string{"read_file", "edit_file", "write_file", "run_command", "manage_task", "search_web"}

// agyBuiltinAgents are agy's agent names a custom agent must not take.
var agyBuiltinAgents = []string{"self", "browser", "research", "deepagent", "review-agent"}

// agyAgent is the frontmatter dotcrate writes, in this key order.
type agyAgent struct {
	Name        string   `yaml:"name"`
	Description string   `yaml:"description"`
	Subagent    bool     `yaml:"subagent"`
	MainAgent   bool     `yaml:"mainAgent"`
	Tools       []string `yaml:"tools,flow"`
}

// translateAntigravityAgent translates a Claude Code agent definition into
// agy's agent.md: the installed name from the destination's folder, a
// required description, a subagent, tools mapped to agy's names. model,
// color and effort have no agy meaning and are dropped. Any other key,
// and any grant without a mapping, fails: dropping either would change
// what the agent may do. The body passes through byte for byte.
func translateAntigravityAgent(data []byte, destination string) ([]byte, error) {
	src, err := readClaudeAgent(data, "antigravity", "agy")
	if err != nil {
		return nil, err
	}
	a := agyAgent{Name: filepath.Base(filepath.Dir(destination)), Subagent: true}
	if slices.Contains(agyBuiltinAgents, a.Name) {
		return nil, fmt.Errorf("name %q is a built-in agy agent; rename it with an override", a.Name)
	}
	if _, ok := src.fm["skills"]; ok {
		return nil, errors.New("skills: agy's skills key takes paths, not skill names; remove it or exclude the agent definition for antigravity")
	}
	if err := src.checkKeys(); err != nil {
		return nil, err
	}
	if a.Description, err = src.description(); err != nil {
		return nil, err
	}
	if a.Tools, err = agyToolList(src); err != nil {
		return nil, err
	}
	out, err := yaml.Marshal(a)
	if err != nil {
		return nil, err
	}
	return []byte("---\n" + string(out) + src.closing + src.body), nil
}

// agyToolList maps an agent definition's grants to agy's tool names,
// each once, in first-grant order.
func agyToolList(src claudeAgent) ([]string, error) {
	grants, listed, err := src.grants()
	if err != nil || !listed {
		return agyAllTools, err
	}
	var out []string
	for _, g := range grants {
		mapped, ok := agyTools[g]
		if !ok {
			return nil, fmt.Errorf("tool grant %q has no agy equivalent; remove it or exclude the agent definition for antigravity", g)
		}
		for _, m := range mapped {
			if !slices.Contains(out, m) {
				out = append(out, m)
			}
		}
	}
	return out, nil
}

// splitFrontmatter returns a file's frontmatter text, its closing ---
// line with its own line ending, and every byte after it.
func splitFrontmatter(s string) (head, closing, body string, err error) {
	lines := strings.SplitAfter(s, "\n")
	if strings.TrimRight(lines[0], "\r\n") != "---" {
		return "", "", "", errors.New("no frontmatter")
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], "\r\n") == "---" {
			return strings.Join(lines[1:i], ""), lines[i], strings.Join(lines[i+1:], ""), nil
		}
	}
	return "", "", "", errors.New("frontmatter has no closing ---")
}

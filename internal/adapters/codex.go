package adapters

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"unicode"

	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/plan"
)

func init() {
	registerRuntime("codex", ".codex", codexDestinations, CodexPlan)
	registerDiagnosis("codex", "codex", runtimeCheck{contentInstructions, codexReadsAgentsMD})
	core.RegisterRenderer("codex-agent", agentTranslation(translateCodexAgent))
	core.RegisterRenderer(codexHooks.renderer, renderCodexHooks)
	core.RegisterRenderer("codex-agents-md", renderCodexAgentsMD)
	registerInstructions("codex", codexInstructionsLimit)
	// Codex keys each hook's approval by its position in hooks.json plus a
	// hash of that entry, so any change can leave a hook waiting for review.
	registerInstallNote(func(home string) string { return filepath.Join(home, ".codex", "hooks.json") },
		"changed; Codex skips a new or changed hook until you trust it: run /hooks in Codex")
}

// codexHooks is Codex's hook format, from openai/codex rust-v0.169.0
// (protocol/src/hooks.rs HookEventsToml; hooks/src/engine/discovery.rs
// for handler types), read 2026-11-15. prompt and agent handlers parse but
// Codex skips them.
var codexHooks = hookFormat{
	runtime:  "codex",
	renderer: "codex-hooks",
	events: []string{
		"PreModelRequest", "PostModelRequest", "PreToolUse", "PermissionRequest", "PostToolUse",
		"PreCompact", "PostCompact", "SessionStart", "SessionEnd", "UserPromptSubmit",
		"SubagentStart", "SubagentStop", "Stop", "Interrupt",
	},
	handlers: []string{"command", "mcp_tool", "prompt", "agent"},
}

// renderCodexHooks builds the hook registration for ~/.codex/hooks.json.
// The hooks directory sits beside the destination, as CodexPlan places it.
func renderCodexHooks(cfg plan.Config, _, destination string) ([]byte, error) {
	frag, err := hookFragment(cfg, codexHooks, filepath.Join(filepath.Dir(destination), "hooks"))
	if err == nil && frag == nil {
		err = errors.New("no selected hook has a codex: block")
	}
	return frag, err
}

// codexInstructionsMax is Codex's default project_doc_max_bytes, 32 KiB
// (openai/codex config/src/config_toml.rs at ae5fc446). Codex's docs
// count the global ~/.codex/AGENTS.md in that budget; its source and a
// local run with codex-cli 0.170.0 (2026-12-06) load the global file
// whole and limit only project files. dotcrate follows the stricter reading
// and refuses a larger file rather than let a later Codex truncate it.
const codexInstructionsMax = 32 * 1024

func codexInstructionsLimit(data []byte) ([]byte, error) {
	if len(data) > codexInstructionsMax {
		return nil, fmt.Errorf("the instruction file is %d bytes; Codex's documented limit (project_doc_max_bytes) is %d bytes, so shorten it", len(data), codexInstructionsMax)
	}
	return data, nil
}

// renderCodexAgentsMD is one instruction file, passed through within
// Codex's limit.
func renderCodexAgentsMD(_ plan.Config, source, _ string) ([]byte, error) {
	data, err := os.ReadFile(source)
	if err != nil {
		return nil, err
	}
	return codexInstructionsLimit(data)
}

// codexAgentsMDRule is the rule codexReadsAgentsMD applies, with where it
// was confirmed.
const codexAgentsMDRule = "Codex reads only the first non-empty file of AGENTS.override.md and AGENTS.md in ~/.codex (learn.chatgpt.com/docs/agent-configuration/agents-md; observed with codex-cli 0.177.4)"

// codexReadsAgentsMD predicts whether Codex reads the global AGENTS.md at
// path. Codex's docs give the precedence above. Its source gives the
// rest (openai/codex codex-rs/codex-home/src/instructions/mod.rs at
// rust-v0.177.4, read 2026-12-17): a file holding only white space is
// empty, anything but a regular file is skipped, and a file it cannot
// read is skipped with a warning.
//
// CODEX_HOME moves the whole directory. dotcrate sees only the variable of
// its own environment, so the answer holds for a Codex started from there.
func codexReadsAgentsMD(path string) Diagnostic {
	if other := codexHomeElsewhere(filepath.Dir(path)); other != "" {
		return Diagnostic{
			State:    DiagIgnored,
			Evidence: "CODEX_HOME is set to " + other + " in this environment, so a Codex started from it reads that directory and nothing in " + filepath.Dir(path),
			Next:     "unset CODEX_HOME where you start Codex, or keep it if you mean Codex to use " + other,
		}
	}
	override := sibling(path, "AGENTS.override.md")
	switch text, err := codexInstructionText(override); {
	case err != nil:
		return Diagnostic{
			State:    DiagFailed,
			Evidence: "cannot read " + override + ": " + err.Error() + ". If it holds text and Codex can read it, Codex ignores AGENTS.md",
			Next:     "make " + override + " readable, or remove it if you do not need it, then run this again",
		}
	case text:
		return Diagnostic{
			State:    DiagIgnored,
			Evidence: override + " holds text. " + codexAgentsMDRule,
			Next:     "move what you want to keep from " + override + " into the instructions file in your config, then remove the override; or keep it if you mean it to replace AGENTS.md",
		}
	}
	switch text, err := codexInstructionText(path); {
	case err != nil:
		return Diagnostic{
			State:    DiagFailed,
			Evidence: "cannot read the installed file: " + err.Error(),
			Next:     "make " + path + " readable, then run this again",
		}
	case !text:
		return Diagnostic{
			State:    DiagUntested,
			Evidence: "the installed file is missing or empty, so there is nothing for Codex to read",
			Next:     "run dotcrate status to see whether the file is installed as planned",
		}
	}
	if damage, err := notUTF8(path); err != nil || damage != "" {
		if err != nil {
			damage = "cannot read the installed file to its end: " + err.Error()
		}
		return Diagnostic{
			State:    DiagFailed,
			Evidence: damage + ". Codex replaces what it cannot decode, so it gets damaged instructions or none that make sense",
			Next:     "save the instructions file in your config as UTF-8, then run dotcrate install",
		}
	}
	return Diagnostic{
		State:    DiagRead,
		Evidence: "no AGENTS.override.md with text replaces it. " + codexAgentsMDRule,
	}
}

// notUTF8 says what in the file at path is not UTF-8 text, or "". A NUL
// counts: UTF-16 text without its mark is valid UTF-8 with NULs in it.
// Codex 0.177.4 reads such files and passes the damaged text on.
func notUTF8(path string) (string, error) {
	f, err := core.OpenRead(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	at := int64(0)
	for r := bufio.NewReader(f); ; {
		c, n, err := r.ReadRune()
		switch {
		case err == io.EOF:
			return "", nil
		case err != nil:
			return "", err
		case c == unicode.ReplacementChar && n == 1, c == 0:
			return fmt.Sprintf("%s is not UTF-8 text (byte %d)", path, at+1), nil
		}
		at += int64(n)
	}
}

// codexInstructionText reports whether Codex finds instructions in the
// file at path. A missing file and anything but a regular file hold none.
func codexInstructionText(path string) (bool, error) {
	fi, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !fi.Mode().IsRegular() {
		return false, nil
	}
	f, err := core.OpenRead(path) // it may have become a FIFO since
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()
	if fi, err = f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return false, err
	}
	// rune by rune: the file can be of any size, and the first text settles it
	for r := bufio.NewReader(f); ; {
		c, _, err := r.ReadRune()
		if err == io.EOF {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if !unicode.IsSpace(c) {
			return true, nil
		}
	}
}

// codexHomeElsewhere returns CODEX_HOME when it is set and names another
// directory than dir. Codex then reads nothing from dir.
func codexHomeElsewhere(dir string) string {
	set := os.Getenv("CODEX_HOME")
	if set == "" {
		return ""
	}
	a, errA := os.Stat(set)
	b, errB := os.Stat(dir)
	if errA == nil && errB == nil && os.SameFile(a, b) {
		return ""
	}
	return set
}

// codexMachineKeys are config.toml tables Codex writes per machine:
// project trust ([projects."<path>"]), hook approvals ([hooks.state]),
// and dismissed notices ([notice]) (openai/codex core/src/config/edit.rs
// and config/src/hook_config.rs at ae5fc446, read 2026-12-06). A shared
// fragment may not own them; hooks register through hooks.json instead.
var codexMachineKeys = []string{"projects", "hooks", "notice"}

// CodexPlan places skills into the runtime's native skills dir under
// home: ~/.codex/skills/<installed name>/. Hook components install into
// ~/.codex/hooks/<name>/ and register in ~/.codex/hooks.json. The
// instructions file installs as ~/.codex/AGENTS.md, Codex's global
// instructions, read unless ~/.codex/AGENTS.override.md holds text; dotcrate
// never writes the override (learn.chatgpt.com/docs/agent-configuration/
// agents-md and a local run, 2026-12-06). A settings
// fragment, in TOML, owns its keys of ~/.codex/config.toml (ADR 0016),
// which Codex also writes; the tables it keeps per machine stay its own.
// An agent definition installs as the agent role file
// ~/.codex/agents/<installed name>.toml, translated (agents_more.go).
func CodexPlan(cfg plan.Config, home string) ([]plan.Record, error) {
	return planTypes(cfg, "codex", codexDestinations(home))
}

func codexDestinations(home string) destinations {
	return destinations{
		roots: map[components.Type]string{
			components.Skill: filepath.Join(home, ".codex", "skills"),
			components.Agent: filepath.Join(home, ".codex", "agents"),
			components.Hook:  filepath.Join(home, ".codex", "hooks"),
		},
		agentFile:      func(installed string) string { return installed + ".toml" },
		agentRenderer:  "codex-agent",
		agentTranslate: translateCodexAgent,
		hooks:          &codexHooks,
		hooksFile:      filepath.Join(home, ".codex", "hooks.json"),
		settings:       filepath.Join(home, ".codex", "config.toml"),
		instructions:   filepath.Join(home, ".codex", "AGENTS.md"),
		// the limit check needs a renderer; it passes the bytes through
		instructionsRenderer: "codex-agents-md",
		settingsFormat:       core.FormatTOML,
		machineKeys:          codexMachineKeys,
		unsupported: []unsupportedFile{{LocationInstructions, filepath.Join(home, ".codex", "AGENTS.override.md"),
			"Codex reads it in place of AGENTS.md; DotCrate manages AGENTS.md only"}},
	}
}

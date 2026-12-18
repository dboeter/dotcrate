//go:build smoke && !windows

// Runtime smoke tests: dotcrate installs a config into a temporary HOME, and
// each runtime binary on PATH is asked what it loaded from there, with
// no credentials, except the opt-in agy hook test, which logs in with
// the token file DOTCRATE_SMOKE_AGY_TOKEN names. Of the default tests, only
// the Codex hook test reaches the network, where codex exec retries its
// model request before it fails. The tests are opt-in, behind the smoke
// build tag, so go test ./... stays hermetic:
//
//	go test -tags smoke ./cmd/dotcrate -run Smoke -v -count=1 -timeout 30m
//
// The suite does not build on Windows, where runtimes find the home
// directory through USERPROFILE rather than HOME, and it skips Claude
// Code on macOS, where its login lives in the Keychain whatever HOME
// says. Each check is recorded with the runtime's version and an outcome
// (smokereport_test.go): a runtime that is not on PATH or needs a login is
// a result of its own, never a pass. Every runtime
// runs with a minimal environment (PATH and the temporary HOME), so no
// runtime reads or writes the real HOME; TestSmoke checks that around
// the runtime tests. docs/guide.md lists what each runtime can show.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/plan"
)

// smoke collects what every check ended in.
var smoke smokeReport

// Markers the installed files carry, so a runtime's output shows which
// one it read.
const (
	smokeSkill         = "dotcrate-smoke-skill"
	smokeAgent         = "dotcrate-smoke-agent"
	smokeInstructions  = "DOTCRATE-SMOKE-INSTRUCTIONS"
	smokeCodexSetting  = "DOTCRATE-SMOKE-SETTINGS"
	smokeOpenCodeUser  = "dotcrate-smoke-user"
	smokeOverride      = "DOTCRATE-SMOKE-OVERRIDE"
	smokeFreehandModel = "dotcrate-smoke-model"
	smokeHook          = "dotcrate-smoke-hook"
	smokeBlock         = "blocked by the dotcrate smoke hook"
)

// smokeHookScript records the event's JSON payload as
// $HOME/dotcrate-hook-log/<runtime>-<event>.json and blocks a prompt holding
// BLOCKME in each runtime's own way: at UserPromptSubmit, exit 2 with the
// reason on stderr (Claude Code, Codex); at pre_bash, the same exit for a
// command holding it (Freehand); at PreInvocation, an errorMessage
// step with terminationBehavior terminate on stdout (agy 1.5.20 built-in
// docs, "Lifecycle Hooks", PreInvocation contract).
const smokeHookScript = `log="$HOME/dotcrate-hook-log"
mkdir -p "$log"
cat > "$log/$1-$2.json"
grep -q BLOCKME "$log/$1-$2.json" || exit 0
case "$2" in
UserPromptSubmit | pre_bash)
  echo "` + smokeBlock + `" >&2
  exit 2 ;;
PreInvocation)
  # agy ignores the exit code; a PreInvocation hook blocks by answering
  # with an error step and terminate
  echo '{"injectSteps":[{"errorMessage":{"userMessage":"` + smokeBlock + `"}}],"terminationBehavior":"terminate"}' ;;
esac
exit 0
`

const smokeHookMD = `---
description: Records each hook event's payload and blocks BLOCKME prompts; dotcrate's smoke tests use it.
claude:
  SessionStart:
    - hooks:
        - type: command
          command: sh "{dir}/log.sh" claude SessionStart
  InstructionsLoaded:
    - hooks:
        - type: command
          command: sh "{dir}/log.sh" claude InstructionsLoaded
  UserPromptSubmit:
    - hooks:
        - type: command
          command: sh "{dir}/log.sh" claude UserPromptSubmit
codex:
  SessionStart:
    - hooks:
        - type: command
          command: sh "{dir}/log.sh" codex SessionStart
  UserPromptSubmit:
    - hooks:
        - type: command
          command: sh "{dir}/log.sh" codex UserPromptSubmit
antigravity:
  SessionStart:
    - command: sh "{dir}/log.sh" antigravity SessionStart
  PreInvocation:
    - command: sh "{dir}/log.sh" antigravity PreInvocation
freehand:
  on_session_start:
    - command: sh "{dir}/log.sh" freehand on_session_start
  pre_bash:
    - command: sh "{dir}/log.sh" freehand pre_bash
---
`

// hookPayload reads the payload the smoke hook recorded for runtime and
// event; ok is false when the hook did not fire.
func hookPayload(t *testing.T, home, runtime, event string) (map[string]any, bool) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(home, "dotcrate-hook-log", runtime+"-"+event+".json"))
	if err != nil {
		return nil, false
	}
	var p map[string]any
	if err := json.Unmarshal(data, &p); err != nil {
		t.Fatalf("%s %s payload is not JSON: %v\n%s", runtime, event, err, data)
	}
	return p, true
}

// smokeInstall writes a config holding one skill, one agent definition,
// an instruction file and a settings fragment per runtime, installs it
// into a fresh temporary HOME with dotcrate, and checks that status is clean.
func smokeInstall(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	repo := filepath.Join(home, "dotcrate-config")
	cfg := plan.Config{RepoRoot: repo}
	write(t, filepath.Join(repo, "skills", smokeSkill, "SKILL.md"),
		"---\nname: "+smokeSkill+"\ndescription: Smoke-test skill installed by dotcrate.\n---\nSay hello.\n")
	write(t, filepath.Join(repo, "agents", smokeAgent+".md"),
		"---\nname: "+smokeAgent+"\ndescription: Smoke-test agent installed by dotcrate.\ntools: Read, Grep, Glob\n---\n\nYou check that dotcrate installed you.\n")
	write(t, filepath.Join(repo, "instructions", "shared.md"), "# "+smokeInstructions+"\n\nInstalled by dotcrate.\n")
	write(t, filepath.Join(repo, "settings", "claude.json"), `{"model": "haiku"}`)
	write(t, filepath.Join(repo, "settings", "codex.toml"), "developer_instructions = \""+smokeCodexSetting+"\"\n")
	write(t, filepath.Join(repo, "settings", "opencode.json"), `{"username": "`+smokeOpenCodeUser+`"}`)
	write(t, filepath.Join(repo, "settings", "pi.json"), `{"steeringMode": "all"}`)
	write(t, filepath.Join(repo, "settings", "freehand.json"), `{"provider": "openai-chat", "auth": "none", "model": "`+smokeFreehandModel+`"}`)
	// a hook that records each event's payload under $HOME/dotcrate-hook-log,
	// and blocks a prompt holding BLOCKME in each runtime's own way
	write(t, filepath.Join(repo, "hooks", smokeHook, "log.sh"), smokeHookScript)
	write(t, filepath.Join(repo, "hooks", smokeHook, "HOOK.md"), smokeHookMD)
	write(t, filepath.Join(repo, "install.yml"), `runtimes:
  claude:
    skills: all
    agents: all
    hooks: all
    instructions: instructions/shared.md
    settings: settings/claude.json
  codex:
    skills: all
    agents: all
    hooks: all
    instructions: instructions/shared.md
    settings: settings/codex.toml
  opencode:
    skills: all
    agents: all
    instructions: instructions/shared.md
    settings: settings/opencode.json
  pi:
    skills: all
    instructions: instructions/shared.md
    settings: settings/pi.json
  antigravity:
    skills: all
    agents: all
    hooks: all
    instructions: instructions/shared.md
  freehand:
    skills: all
    hooks: all
    instructions: instructions/shared.md
    settings: settings/freehand.json
`)
	if err := commands["install"](cfg, home); err != nil {
		t.Fatalf("dotcrate install: %v", err)
	}
	if out := captureStdout(t, func() { _ = runStatus(cfg, home) }); out != "" {
		t.Fatalf("dotcrate status after install:\n%s", out)
	}
	return home
}

// runRuntime runs a runtime binary with only PATH and the temporary HOME
// in its environment (plus extra), in a work directory under that HOME,
// stdin from input, and returns its stdout. A non-zero exit is the
// caller's to judge: some commands exit 1 after printing.
func runRuntime(t *testing.T, home, input string, extra []string, name string, args ...string) (string, error) {
	t.Helper()
	stdout, stderr, err := execRuntime(t, home, input, extra, name, args...)
	if err != nil {
		t.Logf("%s %v: %v; stderr:\n%s", name, args, err, stderr)
	}
	return stdout, err
}

// runRuntimeAll is runRuntime returning stdout and stderr together, for
// a runtime that reports a hook's block on stderr.
func runRuntimeAll(t *testing.T, home string, extra []string, name string, args ...string) (string, error) {
	t.Helper()
	stdout, stderr, err := execRuntime(t, home, "", extra, name, args...)
	return stdout + stderr, err
}

// execRuntime runs the runtime in its own process group and kills the
// whole group when the call ends or times out, so no helper, hook or
// service it started outlives the call.
func execRuntime(t *testing.T, home, input string, extra []string, name string, args ...string) (string, string, error) {
	t.Helper()
	work := filepath.Join(home, "work")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = work
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + home}, extra...)
	if real, err := os.UserHomeDir(); err != nil {
		t.Fatal(err)
	} else if err := smokeIsolated(cmd.Env, home, real); err != nil {
		t.Fatalf("not starting %s: %v", name, err)
	}
	cmd.Stdin = strings.NewReader(input)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // whatever the group left running
	}
	if ctx.Err() != nil {
		t.Fatalf("%s %v timed out; stderr:\n%s", name, args, stderr.String())
	}
	return stdout.String(), stderr.String(), err
}

// needClaude skips Claude Code's tests on macOS: its login lives in the
// Keychain, which a temporary HOME does not hide, so a run there could
// send a real request on the user's account.
func needClaude(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "darwin" {
		smoke.skip(t, smokeNotRun, "Claude Code keeps its macOS login in the Keychain, which a temporary HOME does not hide; skipped so no request runs on your account")
	}
}

// Claude Code prints its init event, with the agents, skills and model it
// loaded, before it stops at the missing login.
func smokeClaudeCode(t *testing.T) {
	needClaude(t)
	home := smokeInstall(t)
	out, _ := runRuntime(t, home, "", nil, "claude", "-p", "hi", "--output-format", "stream-json", "--verbose")
	var init struct {
		Type, Subtype string
		Agents        []string
		Skills        []string
		Model         string
	}
	sc := bufio.NewScanner(strings.NewReader(out))
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		var e struct{ Type, Subtype string }
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.Type == "system" && e.Subtype == "init" {
			if err := json.Unmarshal(sc.Bytes(), &init); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	if init.Type == "" {
		t.Fatalf("no init event in claude's output:\n%s", out)
	}
	if !slices.Contains(init.Agents, smokeAgent) {
		t.Errorf("claude did not load the agent definition; agents %v", init.Agents)
	}
	if !slices.Contains(init.Skills, smokeSkill) {
		t.Errorf("claude did not load the skill; skills %v", init.Skills)
	}
	if !strings.Contains(init.Model, "haiku") {
		t.Errorf("claude did not apply settings.json (model haiku); model %q", init.Model)
	}
}

// Codex renders its whole model input offline: the global AGENTS.md, the
// skills, the agent roles and config.toml's developer_instructions.
func smokeCodex(t *testing.T) {
	home := smokeInstall(t)
	out, err := runRuntime(t, home, "", []string{"CODEX_HOME=" + filepath.Join(home, ".codex")}, "codex", "debug", "prompt-input")
	if err != nil {
		t.Fatalf("codex debug prompt-input: %v", err)
	}
	var shown []string
	for _, c := range []struct{ name, what, marker string }{
		{"instructions", "the instruction file (AGENTS.md)", smokeInstructions},
		{"skill", "the skill", smokeSkill},
		{"agent definition", "the agent definition (agents/*.toml)", smokeAgent},
		{"settings", "settings (config.toml developer_instructions)", smokeCodexSetting},
	} {
		if strings.Contains(out, c.marker) {
			shown = append(shown, c.name)
		} else {
			t.Errorf("codex did not load %s: %q missing from its prompt input", c.what, c.marker)
		}
	}
	smoke.observe("shows " + strings.Join(shown, ", "))
}

// dotcrate status --runtimes predicts from files alone whether Codex reads
// the installed AGENTS.md. This compares that prediction with what Codex
// puts in its model input, for each state of AGENTS.override.md.
func smokeCodexOverride(t *testing.T, place func(t *testing.T, override string), wantState, wantObserved string) {
	home := smokeInstall(t)
	// Diagnose reads it too, and must see what Codex gets below
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	managed := filepath.Join(home, ".codex", "AGENTS.md")
	place(t, filepath.Join(home, ".codex", "AGENTS.override.md"))
	s, err := app.Load(filepath.Join(home, "dotcrate-config"), home)
	if err != nil {
		t.Fatal(err)
	}
	diags, err := s.Diagnose()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(diags, func(d app.DiagnosticView) bool { return d.Path == managed })
	if i < 0 || diags[i].State != wantState {
		t.Errorf("dotcrate's answer for %s is not %q: %+v", managed, wantState, diags)
	}
	out, err := runRuntime(t, home, "", []string{"CODEX_HOME=" + filepath.Join(home, ".codex")}, "codex", "debug", "prompt-input")
	if err != nil {
		t.Fatalf("codex debug prompt-input: %v", err)
	}
	var loaded []string
	for _, f := range [][2]string{{"AGENTS.override.md", smokeOverride}, {"AGENTS.md", smokeInstructions}} {
		if strings.Contains(out, f[1]) {
			loaded = append(loaded, f[0])
		}
	}
	observed := "loads " + strings.Join(loaded, " and ")
	if len(loaded) == 0 {
		observed = "loads neither file"
	}
	smoke.observe(observed)
	if observed != wantObserved {
		t.Errorf("codex %s, want: %s", observed, wantObserved)
	}
}

// OpenCode lists its agents and its resolved config offline.
func smokeOpenCode(t *testing.T) {
	home := smokeInstall(t)
	// --standalone: without it debug starts a managed service on a fixed
	// port that outlives the command
	out, err := runRuntime(t, home, "", nil, "opencode", "debug", "agents", "--standalone")
	if err != nil {
		t.Fatalf("opencode debug agents: %v", err)
	}
	type permission struct{ Action, Resource, Effect string }
	type agent struct {
		ID, Mode    string
		Permissions []permission
	}
	var agents []agent
	if err := json.Unmarshal([]byte(out), &agents); err != nil {
		t.Fatalf("opencode debug agents output: %v\n%s", err, out)
	}
	i := slices.IndexFunc(agents, func(a agent) bool { return a.ID == smokeAgent })
	if i < 0 {
		t.Fatalf("opencode did not load the agent definition:\n%s", out)
	}
	if agents[i].Mode != "subagent" || !slices.Contains(agents[i].Permissions, permission{"shell", "*", "deny"}) {
		t.Errorf("opencode agent %+v: want a subagent with shell denied", agents[i])
	}
	out, err = runRuntime(t, home, "", nil, "opencode", "debug", "config", "--standalone")
	if err != nil {
		t.Fatalf("opencode debug config: %v", err)
	}
	if !strings.Contains(out, smokeOpenCodeUser) {
		t.Errorf("opencode did not load settings (opencode.json username):\n%s", out)
	}
}

// Pi answers RPC commands offline: its commands list the skill, and its
// state shows the steering mode settings.json sets.
func smokePi(t *testing.T) {
	home := smokeInstall(t)
	out, _ := runRuntime(t, home, "{\"type\":\"get_commands\"}\n", nil, "pi", "--mode", "rpc", "--offline", "--no-session")
	if !strings.Contains(out, `"skill:`+smokeSkill+`"`) {
		t.Errorf("pi did not load the skill:\n%s", out)
	}
	out, _ = runRuntime(t, home, "{\"type\":\"get_state\"}\n", nil, "pi", "--mode", "rpc", "--offline", "--no-session")
	if !strings.Contains(out, `"steeringMode":"all"`) {
		t.Errorf("pi did not apply settings.json (steeringMode all):\n%s", out)
	}
}

// agy lists its main agents offline, and dotcrate installs subagents
// (mainAgent: false), which no offline command shows. So the test copies
// dotcrate's translated agent.md with only mainAgent flipped: agy listing the
// copy shows it accepts the rest of what dotcrate wrote (name, description,
// tools in agy's names).
func smokeAntigravity(t *testing.T) {
	home := smokeInstall(t)
	agents := filepath.Join(home, ".gemini", "config", "agents")
	installed, err := os.ReadFile(filepath.Join(agents, smokeAgent, "agent.md"))
	if err != nil {
		t.Fatal(err)
	}
	main := strings.NewReplacer("name: "+smokeAgent, "name: "+smokeAgent+"-main", "mainAgent: false", "mainAgent: true").Replace(string(installed))
	if !strings.Contains(main, "mainAgent: true") {
		t.Fatalf("dotcrate's agent.md has no mainAgent: false to flip:\n%s", installed)
	}
	write(t, filepath.Join(agents, smokeAgent+"-main", "agent.md"), main)
	out, err := runRuntime(t, home, "", nil, "agy", "agents")
	if err != nil {
		t.Fatalf("agy agents: %v", err)
	}
	if !strings.Contains(out, smokeAgent+"-main") {
		t.Errorf("agy did not load the main-agent copy of dotcrate's agent definition:\n%s", out)
	}
}

// Claude Code runs hooks before it checks the login: SessionStart, then
// InstructionsLoaded for the CLAUDE.md dotcrate installed, then
// UserPromptSubmit with the prompt. Exit 2 from UserPromptSubmit blocks
// the prompt, with the hook's stderr as the reason.
func smokeClaudeHooks(t *testing.T) {
	needClaude(t)
	home := smokeInstall(t)
	// exits 1 at the missing login, after the hooks ran
	_, _ = runRuntime(t, home, "", nil, "claude", "-p", "hi from dotcrate", "--output-format", "stream-json", "--verbose")
	if p, ok := hookPayload(t, home, "claude", "SessionStart"); !ok || p["hook_event_name"] != "SessionStart" {
		t.Errorf("SessionStart: fired %v, payload %v", ok, p)
	}
	if p, ok := hookPayload(t, home, "claude", "InstructionsLoaded"); !ok || p["file_path"] != filepath.Join(home, ".claude", "CLAUDE.md") {
		t.Errorf("InstructionsLoaded for the installed CLAUDE.md: fired %v, payload %v", ok, p)
	}
	if p, ok := hookPayload(t, home, "claude", "UserPromptSubmit"); !ok || p["prompt"] != "hi from dotcrate" {
		t.Errorf("UserPromptSubmit: fired %v, payload %v", ok, p)
	}
	out, _ := runRuntime(t, home, "", nil, "claude", "-p", "BLOCKME", "--output-format", "stream-json", "--verbose")
	if !strings.Contains(out, smokeBlock) || strings.Contains(out, "Not logged in") {
		t.Errorf("exit 2 from UserPromptSubmit did not block the prompt with the hook's reason:\n%s", out)
	}
}

// Codex runs only hooks the user trusted (/hooks in Codex, stored in
// config.toml). The test passes --dangerously-bypass-hook-trust in place
// of that manual step; codex exec then runs SessionStart and
// UserPromptSubmit before its request to the model fails without a login.
// Exit 2 from UserPromptSubmit stops the prompt before that request. The
// runs that reach the request take a while: Codex retries it against
// api.openai.com before it gives up. Since 0.177.4 codex exec stops at
// the missing login before any hook, so there the check ends as login
// unavailable.
func smokeCodexHooks(t *testing.T) {
	home := smokeInstall(t)
	env := []string{"CODEX_HOME=" + filepath.Join(home, ".codex")}
	args := []string{"exec", "--skip-git-repo-check", "--dangerously-bypass-hook-trust"}
	// exits 1 when the model request fails, after the hooks ran
	first, _ := runRuntimeAll(t, home, env, "codex", append(args, "hi from dotcrate")...)
	if strings.Contains(first, "unexpected argument '--dangerously-bypass-hook-trust'") {
		smoke.skip(t, smokeNotRun, "this codex has no --dangerously-bypass-hook-trust, so the check cannot trust the hook")
	}
	if _, fired := hookPayload(t, home, "codex", "SessionStart"); !fired && codexNeedsLogin(first) {
		smoke.skip(t, smokeNoLogin, "codex exec asks for a login before it runs any hook, and the tests use none")
	}
	if p, ok := hookPayload(t, home, "codex", "SessionStart"); !ok || p["hook_event_name"] != "SessionStart" {
		t.Errorf("SessionStart: fired %v, payload %v", ok, p)
	}
	if p, ok := hookPayload(t, home, "codex", "UserPromptSubmit"); !ok || p["prompt"] != "hi from dotcrate" {
		t.Errorf("UserPromptSubmit: fired %v, payload %v", ok, p)
	}
	// codex prints the block, not the reason, and sends nothing to the model
	out, err := runRuntimeAll(t, home, env, "codex", append(args, "BLOCKME")...)
	if err != nil || !strings.Contains(out, "hook: UserPromptSubmit Blocked") || strings.Contains(out, "401 Unauthorized") {
		t.Errorf("exit 2 from UserPromptSubmit did not stop the prompt before the model request (err %v):\n%s", err, out)
	}
	// without the bypass, an untrusted hook does not run: the manual step matters
	if err := os.RemoveAll(filepath.Join(home, "dotcrate-hook-log")); err != nil {
		t.Fatal(err)
	}
	_, _ = runRuntime(t, home, "", env, "codex", "exec", "--skip-git-repo-check", "hi from dotcrate")
	if _, ok := hookPayload(t, home, "codex", "SessionStart"); ok {
		t.Errorf("codex ran a hook nobody trusted")
	}
}

// agy runs no hook before its OAuth login (agy 1.5.20: neither -p nor its
// ACP server fires SessionStart without one). The test runs only when
// DOTCRATE_SMOKE_AGY_TOKEN names an agy OAuth token file, which it copies into
// the temporary HOME. Its prompt holds BLOCKME, so the PreInvocation hook
// terminates the turn before the model call.
func smokeAntigravityHooks(t *testing.T) {
	token := os.Getenv("DOTCRATE_SMOKE_AGY_TOKEN")
	if token == "" {
		smoke.skip(t, smokeNoLogin, "agy runs no hook before login; set DOTCRATE_SMOKE_AGY_TOKEN to an agy OAuth token file (~/.gemini/antigravity-cli/antigravity-oauth-token) to run this test with that account")
	}
	home := smokeInstall(t)
	data, err := os.ReadFile(token)
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(home, ".gemini", "antigravity-cli", "antigravity-oauth-token")
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, data, 0o600); err != nil {
		t.Fatal(err)
	}
	out, _ := runRuntimeAll(t, home, nil, "agy", "-p", "BLOCKME: reply with OK.", "--print-timeout", "90s")
	if _, ok := hookPayload(t, home, "antigravity", "SessionStart"); !ok {
		t.Errorf("agy did not run the SessionStart hook dotcrate registered:\n%s", out)
	}
	p, ok := hookPayload(t, home, "antigravity", "PreInvocation")
	if raw, _ := json.Marshal(p); !ok || !strings.Contains(string(raw), "BLOCKME") {
		t.Errorf("agy's PreInvocation hook did not receive the prompt: fired %v, payload %s", ok, raw)
	}
	if !strings.Contains(out, smokeBlock) {
		t.Errorf("PreInvocation's terminate did not block the prompt with the hook's reason:\n%s", out)
	}
}

// Freehand talks to a model server this test runs on 127.0.0.1, so it
// needs no login and no network. Its first request holds the model
// config.json sets, the installed AGENTS.md and the skill's description.
// The server answers with a bash call holding BLOCKME, which the pre_bash
// hook refuses: the second request carries the hook's reason in place of
// the command's output.
func smokeFreehand(t *testing.T) {
	home := smokeInstall(t)
	requests := make(chan string, 16)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.NotFound(w, r) // the model list
			return
		}
		body, _ := io.ReadAll(r.Body)
		select {
		case requests <- string(body):
		default:
		}
		delta, finish := `{"content":"done"}`, "stop"
		if !strings.Contains(string(body), `"tool_call_id"`) {
			delta = `{"tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"bash","arguments":"{\"command\":\"echo BLOCKME\"}"}}]}`
			finish = "tool_calls"
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":%s,\"finish_reason\":%q}]}\n\ndata: [DONE]\n\n", delta, finish)
	}))
	defer srv.Close()
	out, err := runRuntimeAll(t, home, nil, "freehand", "-p", "hi from dotcrate", "--api-base", srv.URL)
	if err != nil || len(requests) < 2 {
		t.Fatalf("freehand -p: %v, %d model requests, want 2:\n%s", err, len(requests), out)
	}
	first, second := <-requests, <-requests
	for what, marker := range map[string]string{
		"settings (config.json model)":     smokeFreehandModel,
		"the instruction file (AGENTS.md)": smokeInstructions,
		"the skill":                        smokeSkill,
	} {
		if !strings.Contains(first, marker) {
			t.Errorf("freehand did not load %s: %q missing from its model request:\n%s", what, marker, first)
		}
	}
	if _, ok := hookPayload(t, home, "freehand", "on_session_start"); !ok {
		t.Errorf("freehand did not run the on_session_start hook")
	}
	if p, ok := hookPayload(t, home, "freehand", "pre_bash"); !ok || p["command"] != "echo BLOCKME" {
		t.Errorf("pre_bash: fired %v, payload %v", ok, p)
	}
	if !strings.Contains(second, "blocked by hook: "+smokeBlock) {
		t.Errorf("exit 2 from pre_bash did not block the command with the hook's reason:\n%s", second)
	}
}

// TestSmoke runs every runtime's smoke test, each once, and around them
// checks that the real HOME's runtime config files are the same files,
// with the same modification times, before and after: none changed,
// appeared or went. A change of smokeSharedCache alone is logged, not
// failed; smokeIsolated keeps the runtimes out of the real HOME.
func TestSmoke(t *testing.T) {
	real, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	before := realHomeConfig(real)
	versions := map[string]string{}
	run := func(check, program string, fn func(*testing.T)) {
		smoke.run(t, check, program, func(t *testing.T) string {
			if _, ok := versions[program]; !ok {
				out, _ := runRuntime(t, t.TempDir(), "", nil, program, "--version")
				versions[program] = strings.TrimSpace(out)
			}
			return versions[program]
		}, fn)
	}
	run("ClaudeCode", "claude", smokeClaudeCode)
	run("Codex", "codex", smokeCodex)
	run("OpenCode", "opencode", smokeOpenCode)
	run("Pi", "pi", smokePi)
	run("Antigravity", "agy", smokeAntigravity)
	run("Freehand", "freehand", smokeFreehand)
	run("ClaudeCodeHooks", "claude", smokeClaudeHooks)
	run("CodexHooks", "codex", smokeCodexHooks)
	run("AntigravityHooks", "agy", smokeAntigravityHooks)
	override := func(check, state, observed string, place func(t *testing.T, p string)) {
		run(check, "codex", func(t *testing.T) { smokeCodexOverride(t, place, state, observed) })
	}
	override("CodexOverrideAbsent", "read", "loads AGENTS.md", func(*testing.T, string) {})
	override("CodexOverrideEmpty", "read", "loads AGENTS.md", func(t *testing.T, p string) { write(t, p, " \n\t\n") })
	override("CodexOverrideEffective", "ignored", "loads AGENTS.override.md", func(t *testing.T, p string) { write(t, p, "# "+smokeOverride+"\n") })
	override("CodexOverrideUnreadable", "failed", "loads AGENTS.md", func(t *testing.T, p string) {
		if os.Geteuid() == 0 {
			smoke.skip(t, smokeNotRun, "file modes do not stop root from reading")
		}
		write(t, p, "# "+smokeOverride+"\n")
		if err := os.Chmod(p, 0); err != nil {
			t.Fatal(err)
		}
	})
	t.Logf("smoke results:\n%s", smoke.summary())
	if path := os.Getenv("DOTCRATE_SMOKE_RECORD"); path != "" {
		if err := smoke.save(path); err != nil {
			t.Error(err)
		}
	}
	after := realHomeConfig(real)
	for p, m := range before {
		switch a, ok := after[p]; {
		case !ok:
			t.Errorf("a smoke test deleted %s in the real HOME", p)
		case !a.Equal(m) && p == filepath.Join(real, smokeSharedCache):
			t.Logf("%s in the real HOME changed during the run; a Codex that is already running refreshes it, so this is not taken for a smoke test's doing", p)
		case !a.Equal(m):
			t.Errorf("a smoke test changed %s in the real HOME", p)
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok {
			t.Errorf("a smoke test created %s in the real HOME", p)
		}
	}
}

// realHomeConfig maps each runtime config file in the real HOME to its
// modification time: ~/.claude.json, the .json, .toml and .md files
// directly in each runtime's config directory and in ~/.dotcrate, and
// every file below each one's skills, agents, hooks and rules folders
// (rules holds agy's instruction file).
// Sessions, logs and caches below them change on their own, so they are
// not compared.
func realHomeConfig(real string) map[string]time.Time {
	out := map[string]time.Time{}
	if fi, err := os.Stat(filepath.Join(real, ".claude.json")); err == nil {
		out[filepath.Join(real, ".claude.json")] = fi.ModTime()
	}
	components := []string{"skills", "agents", "hooks", "rules"}
	for _, d := range []string{".claude", ".codex", filepath.Join(".config", "opencode"), filepath.Join(".pi", "agent"), filepath.Join(".gemini", "config"), filepath.Join(".gemini", "antigravity-cli"), ".freehand", ".dotcrate"} {
		root := filepath.Join(real, d)
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			ext := filepath.Ext(e.Name())
			if !e.Type().IsRegular() || (ext != ".json" && ext != ".toml" && ext != ".md") {
				continue
			}
			if fi, err := e.Info(); err == nil {
				out[filepath.Join(root, e.Name())] = fi.ModTime()
			}
		}
		// the component folders, where an install into the wrong HOME
		// lands; walked whole, since an edit inside a skill directory
		// leaves the directory's own mtime alone
		for _, sub := range components {
			_ = filepath.WalkDir(filepath.Join(root, sub), func(p string, e os.DirEntry, err error) error {
				if err != nil {
					return nil
				}
				if fi, err := e.Info(); err == nil {
					out[p] = fi.ModTime()
				}
				return nil
			})
		}
	}
	return out
}

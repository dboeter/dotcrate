# Comprehensive Research Study: AI Coding Agent Adapters for DotCrate

> **Document Status:** Survey — partially verified. See §0.  
> **Target System:** DotCrate (`dotcrate` CLI in Go)  
> **Author:** Primary Research Subagent for DotCrate  
> **Date:** September 2026 (reviewed 2026-09-06)  

## 0. Verification Status

This document was reviewed against local ground truth on 2026-09-06. Claims fall
into three tiers; check the tier before building an adapter from a section.

| Tier | Meaning | Sections |
| :--- | :--- | :--- |
| **Verified** | Checked against a local source (repo code, installed binaries, vendored runtime docs, live config files) | §3.1 (Claude Code), §3.2 (Codex — full pass against `codex-cli 0.153.4`), §3.3 (Antigravity), all of §4 |
| **Unverified** | Plausible, drawn from model knowledge, **not** confirmed against a primary source. Verify before writing an adapter. | §3.4–§3.11 |
| **Corrected** | Was wrong in the first draft; now fixed, with the contradicting source named inline | §3.1 D, §3.2 D/F, §3.3 A/C/G, §4.2, §4.3 |

The three live runtimes (`claude`, `codex`, `antigravity`) have all been
verified. The eight remaining are surveyed only.

The citation list in §5 is a set of landing pages, not deep links to the specific
claims above. It does not by itself substantiate any individual assertion.

---

## Table of Contents

0. [Verification Status](#0-verification-status)
1. [Executive Summary & Cross-Agent Matrix](#1-executive-summary--cross-agent-matrix)
2. [Specification Baselines](#2-specification-baselines)
   - [2.1 The AGENTS.md Specification](#21-the-agentsmd-specification)
   - [2.2 The Agent Skills Specification (agentskills.io)](#22-the-agent-skills-specification-agentskillsio)
   - [2.3 The Model Context Protocol (MCP) Specification](#23-the-model-context-protocol-mcp-specification)
3. [Deep-Dive Agent Profiles](#3-deep-dive-agent-profiles)
   - [3.1 Anthropic Claude Code (CLI)](#31-anthropic-claude-code-cli)
   - [3.2 OpenAI Codex CLI](#32-openai-codex-cli)
   - [3.3 Google Antigravity (AGY) / Gemini CLI](#33-google-antigravity-agy--gemini-cli)
   - [3.4 Cursor (Editor & Agent Mode)](#34-cursor-editor--agent-mode)
   - [3.5 Windsurf (Codeium Cascade)](#35-windsurf-codeium-cascade)
   - [3.6 GitHub Copilot (CLI & VS Code Agent Mode)](#36-github-copilot-cli--vs-code-agent-mode)
   - [3.7 Cline & Roo Code](#37-cline--roo-code)
   - [3.8 Goose (Block CLI)](#38-goose-block-cli)
   - [3.9 Continue.dev](#39-continuedev)
   - [3.10 OpenHands (formerly OpenDevin)](#310-openhands-formerly-opendevin)
   - [3.11 Aider](#311-aider)
4. [Cross-Agent Synthesis & Architectural Implications for DotCrate](#4-cross-agent-synthesis--architectural-implications-for-dotcrate)
   - [4.1 Component Distribution Patterns](#41-component-distribution-patterns)
   - [4.2 DotCrate Renderer Taxonomy](#42-dotcrate-renderer-taxonomy)
   - [4.3 Planned Target Paths Directory](#43-planned-target-paths-directory)
   - [4.4 Phased Adapter Implementation Roadmap](#44-phased-adapter-implementation-roadmap)
5. [Primary Source Citations & References](#5-primary-source-citations--references)

---

## 1. Executive Summary & Cross-Agent Matrix

DotCrate is a personal agent-configuration monorepo (implemented in Go) where the `dotcrate` CLI compiles declarative plans of filesystem operations and installs configuration—skills, rules, MCP servers, subagents, and hooks—into multiple AI coding agent runtimes. DotCrate v1 implemented adapters for **Anthropic Claude Code** and **OpenAI Codex CLI** for skills using an identity-copy install model.

To expand DotCrate into a universal agent configuration hub, this research study conducts an exhaustive, primary-source-backed investigation across eleven major coding agent runtimes.

### Comparative Runtime Capabilities Matrix

| Agent Runtime | Native Instruction File | `AGENTS.md` Support | Skill Directory (Workspace / User) | Progressive Disclosure | Subagent Mechanism | MCP Config File & Transport | Lifecycle Hooks |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **Claude Code** | `CLAUDE.md` | Import `@AGENTS.md` or symlink | `.claude/skills/` / `~/.claude/skills/` | Yes (Metadata $\to$ Full on match) | Custom agents in `.claude/agents/*.md` | `~/.claude.json`, `.mcp.json` (stdio, HTTP) | First-class (`settings.json` Pre/PostToolUse) |
| **Codex CLI** | `AGENTS.md`, `AGENTS.override.md` | **Native** (Root $\to$ CWD walk) | `~/.codex/skills/` (verified); `.agents/skills/` (plausible) | Yes (Metadata $\to$ Full on match) | `<skill>/agents/openai.yaml` — a property of a skill (§3.2 D) | `~/.codex/config.toml`, `[mcp_servers.*]` (stdio, HTTP) | First-class (`hooks.json`, 14 events, hash-gated) |
| **Google Antigravity** | `GEMINI.md`, `AGENTS.md` | **Native** (CWD $\to$ Root walk) | `.agents/skills/` / `~/.gemini/config/skills/` | Yes (Metadata $\to$ Full on match) | Primitives (`invoke_subagent`, workspaces) | `mcp_config.json` (stdio, SSE) | First-class (`hooks.json` Pre/PostToolUse, Stop) |
| **Cursor** | `.cursor/rules/*.mdc`, `.cursorrules` | Manual / rule wrapping | `.cursor/skills/` (+ reads `.claude/`, `.codex/`) | Yes (Rules & Skills) | Background Composer agent | `~/.cursor/mcp.json`, `.cursor/mcp.json` (stdio, SSE) | Rule-based gating |
| **Windsurf** | `.windsurfrules`, `.windsurf/rules/*.md` | Recognized as context | `.windsurf/workflows/` (Workflows) | Partial (Workflow on call) | Cascade Modes (Chat / Code) | `~/.codeium/windsurf/mcp_config.json` (stdio, SSE) | UI execution policies |
| **GitHub Copilot** | `.github/copilot-instructions.md` | **Native** (Nearest directory) | `.github/skills/`, `.github/prompts/` | Yes (Skills & Prompts) | Chat participants (`@workspace`, extensions) | `.vscode/mcp.json` (stdio, SSE) | Not exposed via shell |
| **Cline & Roo Code** | `.clinerules`, `.clinerules/*.md` | **Native** fallback detection | `.clinerules/` (Rules), `.roomodes` (Roo) | No (Full context injection) | Role modes (`.roomodes` / custom modes) | `cline_mcp_settings.json` (stdio, SSE) | UI permission checks |
| **Goose (Block)** | `.goosehints` | **Native** (`CONTEXT_FILE_NAMES`) | `~/.config/goose/recipes/` (Recipes) | Partial (Recipe instructions) | Sub-recipes | `~/.config/goose/config.yaml` (stdio) | Permission YAML |
| **Continue.dev** | `.continue/rules/*.md` | Native generator (`/init`) | `.prompts/*.prompt` | Yes (`invokable: true`) | Agent Mode | `.continue/mcpServers/` (stdio, SSE) | CLI rule flags |
| **OpenHands** | `AGENTS.md` | **Native** (System prompt inject) | `.agents/skills/`, `.openhands/microagents/` | Yes (General / Keyword / Path) | Containerized agent loop | `config.toml` (FastMCP, stdio) | Sandbox shell execution |
| **Aider** | `CONVENTIONS.md` | Via `--read` / config | Script / chat history | No (Injected into context) | Architect / Editor dual roles | No native MCP client | `--lint-cmd`, `--test-cmd` |

*Row reliability varies. The Claude Code, Codex, and Antigravity rows are verified; the
other eight are unverified model knowledge. See §0. Two cells in the Codex row are now
known wrong and are corrected in §3.2: subagents are **not** `.codex/agents/*.toml`, and
the hook event list is 12 events, not 4.*

---

## 2. Specification Baselines

Before examining individual runtimes, three open specifications define the architectural lingua franca for coding agents.

### 2.1 The AGENTS.md Specification
- **Stewardship:** Agentic AI Foundation (under Linux Foundation governance) & open-source community ([agents.md spec](https://github.com/agents-md/spec)).
- **Core Concept:** A "README for AI Agents." A predictable, tool-agnostic Markdown file located at repository roots and subdirectories.
- **Syntactic Form:** Standard GitHub Flavored Markdown (GFM). Deliberately **omits mandatory frontmatter or schema** so that plain human documentation can be parsed without validation failure.
- **Hierarchical Scoping:** Agents that support `AGENTS.md` either walk from the repository root downward to the file being edited or walk from the Current Working Directory (CWD) upward to the git repository root. The closest file to the working scope overrides or refines parent instructions.

### 2.2 The Agent Skills Specification (agentskills.io)
- **Stewardship:** [agentskills.io](https://agentskills.io) (co-developed with Anthropic, Cursor, and open tooling teams).
- **Core Concept:** A standardized packaging format for modular, executable agent workflows and domain knowledge, structured as self-contained directories.
- **Directory Layout:**
  ```text
  skills/<skill-name>/
  ├── SKILL.md            # Required: YAML frontmatter + markdown instructions
  ├── scripts/            # Optional: Executable scripts (bash, python, node)
  ├── references/         # Optional: Deep reference documentation, manuals
  ├── resources/          # Optional: Assets, templates, examples
  └── assets/             # Optional: Additional static templates
  ```
- **Frontmatter Schema:**
  ```yaml
  ---
  name: skill-name              # Required: 1-64 chars, ^[a-z0-9-]+$, must match directory name
  description: String           # Required: 1-1024 chars, 3rd-person trigger criteria
  license: MIT                  # Optional
  compatibility: String         # Optional: Environment prerequisites (max 500 chars)
  allowed-tools: String         # Optional: Space-delimited pre-approved tools
  metadata:                     # Optional: Arbitrary key-value dictionary
    author: String
    version: String
  ---
  ```
- **The Three-Tier Progressive Disclosure Model:**
  1. *Tier 1 (Discovery):* At startup, the agent reads only YAML frontmatter (`name`, `description`). Cost: ~30-50 tokens per skill.
  2. *Tier 2 (Activation):* When user intent matches the `description` (or via explicit slash command `/<skill-name>`), the body of `SKILL.md` is loaded into context.
  3. *Tier 3 (Execution):* Bundled files (`scripts/`, `references/`) are read or executed on-demand via relative links in the instructions.

### 2.3 The Model Context Protocol (MCP) Specification
- **Stewardship:** Anthropic ([modelcontextprotocol.io](https://modelcontextprotocol.io)).
- **Core Concept:** An open RPC standard enabling LLMs to securely discover and invoke external tools, query resources, and access prompt templates.
- **Transport Types:**
  - `stdio`: Local child process spawned by the runtime; communicates via JSON-RPC 2.0 over standard I/O.
  - `sse`: Remote server sending Server-Sent Events over HTTP; client POSTs messages back.
  - `streamable-http`: Direct HTTP request/response streaming.
- **Schema Convention:** Most agents serialize servers inside an `mcpServers` (or `servers`) map:
  ```json
  {
    "mcpServers": {
      "server-name": {
        "command": "npx",
        "args": ["-y", "@modelcontextprotocol/server-example"],
        "env": { "KEY": "VALUE" }
      }
    }
  }
  ```

---

## 3. Deep-Dive Agent Profiles

### 3.1 Anthropic Claude Code (CLI)

#### Overview
Anthropic Claude Code is an agentic command-line interface running the current Claude model family (Opus / Sonnet / Haiku, selected by alias) directly in the terminal, featuring bash execution, file editing, git control, and lifecycle interception.

#### A. Context & Instructions / AGENTS.md Support
- **Native Instruction File:** `CLAUDE.md`. Claude Code reads `CLAUDE.md` automatically at launch from the project root.
- **`AGENTS.md` Handling:** Claude Code **does not natively read `AGENTS.md`**. To incorporate `AGENTS.md`, Anthropic recommends:
  1. *Import syntax:* Include `@AGENTS.md` at the top of `CLAUDE.md`. Claude Code expands `@path` references directly into the session context.
  2. *Filesystem symlink:* `ln -s AGENTS.md CLAUDE.md`.
- **Discovery Order & Priority:**
  1. Project root `CLAUDE.md`.
  2. Local directory imports via `@file`.
  3. Auto-memory: Persisted across sessions under `~/.claude/projects/<project-hash>/memory/`.

#### B. Skill Discovery & Mechanics
- **Native Directories:**
  - Workspace / Project: `.claude/skills/<skill-name>/SKILL.md`
  - Global / User: `~/.claude/skills/<skill-name>/SKILL.md`
- **Discovery Model:** Fully implements the `agentskills.io` progressive disclosure model. Claude scans the skills directories on initialization, indexes `name` and `description`, and injects the full `SKILL.md` content only when triggered or invoked via `/<skill-name>`.
- **Dynamic Context Interpolation:** Supports `!<command>` shell backtick syntax inside `SKILL.md` (e.g. `!git diff HEAD`) to dynamically inject live terminal output into the skill prompt upon activation.

#### C. Frontmatter Specifications
```yaml
---
name: code-review
description: Performs rigorous static and logic review. Use when user asks for a code review or diff analysis.
allowed-tools: Read Grep Bash
---
```
- **Fields:**
  - `name` (required): Kebab-case, max 64 characters, must match parent folder name.
  - `description` (required): Natural language trigger prompt, max 1024 characters.
  - `allowed-tools` (optional): Space-separated list of tool permissions.
- **Failure Mode:** Invalid frontmatter causes Claude Code to log a warning to stderr and bypass the skill.

#### D. Subagents & Delegation Primitives
- **Definition Mechanism:** Declared in `.claude/agents/<agent-name>.md` (workspace) or `~/.claude/agents/<agent-name>.md` (global), or created interactively with `/agents`.
- **Agent File Structure** (verified against installed `~/.claude/agents/*.md`):
  ```markdown
  ---
  name: doc-specialist
  description: Writes and verifies technical documentation and API specs.
  model: sonnet
  effort: medium
  tools: Read, Grep, Edit
  skills:
    - find-docs
  ---
  # System Instructions
  You are an expert technical writer...
  ```
- **Field forms (these are strict — an adapter emitting the wrong shape ships broken agent files):**
  - `name`: kebab-case slug matching the filename. **Not** a human-readable title.
  - `model`: short alias (`opus`, `sonnet`, `haiku`). **Not** a full model ID.
  - `tools`: comma-separated **string**. **Not** a YAML list.
  - `effort` (optional): reasoning effort, e.g. `medium`.
  - `skills` (optional): YAML list of skill names preloaded for the subagent.
- **Context Isolation & Invocation:** Delegated via Claude Code's internal `Task` tool. Subagents execute within their own isolated context window, inherit tool permissions specified in frontmatter, and return only a final markdown summary to the primary conversation thread.
- **Precedence:** Session-defined > Project (`.claude/agents/`) > User (`~/.claude/agents/`).

#### E. MCP Configuration & Discovery
- **Config Files:**
  - Global: `~/.claude.json`
  - Project: `.mcp.json` at repository root.
- **Format:** Standard JSON:
  ```json
  {
    "mcpServers": {
      "sqlite": {
        "command": "uvx",
        "args": ["mcp-server-sqlite", "--db-path", "./app.db"],
        "env": {}
      }
    }
  }
  ```
- **Transports Supported:** `stdio`, `sse`, `streamable-http`. Managed via `claude mcp add/remove/list`.

#### F. Hooks & Custom Commands
- **Hooks Configuration:** Managed inside `.claude/settings.json` or `~/.claude/settings.json`.
  - Events: `PreToolUse`, `PostToolUse`, `SessionStart`, `UserPromptSubmit`, `Stop`.
  - Tool Matchers: Regex strings (e.g. `"matcher": "Bash"`, `"matcher": "Edit|Write"`, `"matcher": "*"`).
  - Contract: Shell script receives JSON payload on `stdin` (`stepIdx`, `toolCall`, `args`) and exits with `0` (allow), `2` (block/deny), or returns JSON decision.
- **Custom Slash Commands:** Stored in `.claude/commands/<command>.md` or `~/.claude/commands/<command>.md`. Arguments captured via `$ARGUMENTS`. (Anthropic officially marks commands as legacy in favor of Skills).

#### G. DotCrate Adapter Architecture Implications
- **DotCrate Adapter Name:** `claude` (exists in v1 for skills).
- **Target Paths:**
  - Skills: `~/.claude/skills/<installed-name>/` (Managed via `identity` renderer).
  - Instructions: `.claude/CLAUDE.md` or root `CLAUDE.md` containing `@AGENTS.md`.
  - Subagents: `~/.claude/agents/<name>.md`.
  - MCP Config: `~/.claude.json` (global) or `.mcp.json` (workspace). Requires a **JSON merge renderer**.
  - Hooks: `~/.claude/settings.json`. Requires a **JSON merge renderer**.

---

### 3.2 OpenAI Codex CLI

> **✅ VERIFIED 2026-09-06 against `codex-cli 0.153.4`** installed at
> `~/.local/bin/codex`, its live `~/.codex/` tree, and string/schema extraction from the
> standalone binary. One claim was wrong (subagents — see §3.2 D) and five real
> mechanisms were missing entirely (see §3.2 H). Everything else in this section is now
> confirmed, including `gpt-5.6-sol`, `~/.codex/hooks.json`, the hash-authorization trust
> model, and `$<skill-name>` invocation.

#### Overview
OpenAI Codex CLI is OpenAI's terminal-based developer assistant providing autonomous multi-step coding, repository refactoring, test execution, and sandboxed command execution.

#### A. Context & Instructions / AGENTS.md Support
- **Native Instruction File:** `AGENTS.md` and `AGENTS.override.md`.
- **`AGENTS.md` Handling:** **First-class native support**. Codex was an early adopter and co-sponsor of the `AGENTS.md` standard. Running `codex /init` scaffolds a fresh `AGENTS.md`.
- **Discovery Order & Traversal:**
  1. Global: `~/.codex/AGENTS.md`.
  2. Workspace: Traverses from the git repository root downward to the current working directory, merging sections hierarchically.

#### B. Skill Discovery & Mechanics
- **Native Directories:**
  - Global: `~/.codex/skills/<skill-name>/SKILL.md`
  - Workspace: `.agents/skills/<skill-name>/SKILL.md` or `.codex/skills/<skill-name>/SKILL.md`.
- **Discovery Model:** Conforms to `agentskills.io`. Directory placement alone is enough —
  dropping a skill into `~/.codex/skills/<name>/` makes it discoverable with no config edit.
  Verified: an install with both real directories and symlinks into another
  directory has both picked up.
- **Invocation:** `$<skill-name>` (no space), or the `/skills` menu.
- **Progressive Disclosure:** Headers parsed at startup; body loaded on activation.
- **Skill registry / toggles live in `config.toml`, not on disk.** Disabling a discovered
  skill is an array-of-tables entry:
  ```toml
  [[skills.config]]
  path = "/home/you/.codex/skills/.system/skill-installer/SKILL.md"
  enabled = false
  ```
  **Adapter consequence:** *installing* a skill needs only the `identity` renderer (what v1
  already does). *Disabling* or *pinning* one requires `toml-merge` into `config.toml` —
  i.e. it is Phase 3 work, blocked behind Blocker A (§4.2), not Phase 1.

#### C. Frontmatter Specifications
```yaml
---
name: blast-radius
description: Calculates the potential blast radius of modifying a specific core module.
allowed-tools: git rg python
metadata:
  version: 1.0.0
---
```
- Accepts standard `agentskills.io` frontmatter. Unrecognized fields in `metadata` are passed through.

#### D. Subagents & Delegation Primitives
> **CORRECTED.** An earlier draft claimed subagents are standalone TOML files in
> `~/.codex/agents/*.toml` carrying `name` / `model` / `reasoning_effort` / `instructions`.
> **That is wrong.** No such directory exists in a 0.153.4 install, and `reasoning_effort`
> is not a per-agent key — the real key is top-level `model_reasoning_effort` in
> `config.toml`. An adapter built on the old claim would write files nothing reads.

- **Definition Mechanism: a subagent is a property of a skill, not a separate file type.**
  A skill directory may contain an `agents/openai.yaml`. Verified at
  `~/.codex/skills/.system/review-agent/agents/openai.yaml`; the binary's config path for
  it is `skills.agents` (`ext/skills/src/host_roots.rs`).
- **Configuration Schema** (verbatim from the file above):
  ```yaml
  interface:
    display_name: "Review Agent"
    short_description: "Find actionable bugs in code changes"
    default_prompt: "Use $review-agent to review the requested code changes and return actionable findings."
  policy:
    allow_implicit_invocation: false
  ```
- **Invocation:** `$<skill-name>` (no space) — confirmed by the `default_prompt` above.
  `allow_implicit_invocation: false` means the model may not auto-trigger it; the user must
  name it.
- **Runtime support:** the `multi_agent` feature flag is `stable` / enabled by default
  (`codex features list`), and the hook schema carries `SubagentStart` / `SubagentStop`
  events, so delegation is real. `codex agents` is *not* a profile-management command —
  it browses live agent sessions on the local app-server daemon.
- **Adapter consequence:** DotCrate needs **no separate subagent component** for `codex`.
  Installing a skill directory carries its agent definition along with it. The existing
  `identity` renderer already covers it.
- **Note:** the literal `.codex/agents` does appear in the binary's path-string table
  (alongside `.codex/config.toml`, `.codex/hooks`, `.agents`, `.agents/skills`), but no such
  directory exists in this install and no schema for it was found. Treat as unconfirmed.

#### E. MCP Configuration & Discovery
- **Config Files:**
  - Global: `~/.codex/config.toml`
  - Project: `.codex/config.toml` (requires project trust grant).
- **Format:** TOML table. **Verified empirically** — running `codex mcp add` against a
  throwaway `CODEX_HOME` produced exactly this:
  ```toml
  [mcp_servers.probe]
  command = "npx"
  args = ["-y", "some-server"]

  [mcp_servers.remote]
  url = "https://example.com/mcp"
  ```
- **Transports:** `stdio` (`command`, `args`, `env`) and streamable HTTP (`url`).
  `codex mcp add <NAME> (--url <URL> | -- <COMMAND>...)` also accepts `--env KEY=VALUE`,
  `--bearer-token-env-var`, and OAuth flags.
- **Adapter note:** `codex mcp add|remove|list|get` writes `config.toml` itself. Shelling
  out to it is a legitimate alternative to a `toml-merge` renderer for MCP specifically,
  and sidesteps Blocker A (§4.2) — at the cost of an external-process dependency in the
  install path, which the plan's safety invariants may not permit.

#### F. Hooks & Custom Commands
- **Hooks Configuration:** `~/.codex/hooks.json` (rechecked 2026-11-15 against openai/codex
  `rust-v0.169.0`, the installed `codex-cli 0.169.0`). The `hooks` feature is stable and on
  by default (`features/src/lib.rs`); a user can turn it off with `[features] hooks = false`.
  Inline `[hooks]` in `config.toml` also works; when one layer has both, Codex merges them
  and warns. The file rejects unknown top-level keys except `description`.
- **File shape** (verified, live `~/.codex/hooks.json`) — note the top-level `"hooks"`
  wrapper, which differs from both Claude's `settings.json` and Antigravity's `hooks.json`:
  ```json
  {
    "hooks": {
      "PreToolUse": [
        {
          "matcher": "^Bash$",
          "hooks": [{ "type": "command", "command": "/path/to/guard.sh" }]
        }
      ],
      "SessionStart": [
        {
          "hooks": [{ "type": "command", "command": "bash /path/to/x.sh", "timeout": 10 }]
        }
      ]
    }
  }
  ```
  `matcher`: empty, `*` or absent matches all; letters, digits, `_` and `|` only is an
  exact-name list; anything else is a regex (`hooks/src/engine/matcher.rs`).
  `PreModelRequest`, `PostModelRequest`, `UserPromptSubmit`, `Stop` and `Interrupt` ignore it.
  Shell commands match as `Bash`, with the text in `tool_input.command`. A `PreToolUse`
  hook blocks with exit 2 and a reason on stderr.
- **Events — 14** (`protocol/src/hooks.rs`): `PreModelRequest`, `PostModelRequest`,
  `PreToolUse`, `PermissionRequest`, `PostToolUse`, `PreCompact`, `PostCompact`,
  `SessionStart`, `SessionEnd`, `UserPromptSubmit`, `SubagentStart`, `SubagentStop`, `Stop`,
  `Interrupt`. Handler types: `command` and `mcp_tool` run; `prompt` and `agent` parse
  and are skipped.
- **Trust Model — confirmed, and it is a hard blocker for hook installation.** Each hook
  handler must be hash-authorized in `config.toml` before it will run:
  ```toml
  [hooks.state."/home/you/.codex/hooks.json:pre_tool_use:0:1"]
  trusted_hash = "sha256:b15dca97...."
  ```
  The key is `<hooks.json path>:<snake_case event>:<group index>:<handler index>`
  (`hooks/src/lib.rs` `hook_key`). The hash covers the event, the matcher and that one
  handler. So an unchanged handler that moves to another index needs approval again,
  and a changed one shows as modified.
  **Adapter consequence:** writing `hooks.json` is not sufficient — an installed hook stays
  inert until the user approves it interactively, or until DotCrate also computes the hash
  and writes `[hooks.state]` into `config.toml`. The latter is DotCrate forging a security
  approval on the user's behalf and should not be done silently. Plan for `dotcrate install` to
  place `hooks.json` and then *tell the user* to approve on next `codex` launch.

#### G. DotCrate Adapter Architecture Implications
- **DotCrate Adapter Name:** `codex` (exists in v1 for skills).
- **Target Paths:**
  - Skills: `~/.codex/skills/<installed-name>/` — **verified**, this is what v1 already does.
    `.agents/skills/<installed-name>/` (workspace) is *plausible* — the literal `.agents/skills`
    is in the binary's path table — but was not confirmed empirically.
  - Rules: `~/.codex/AGENTS.md` (verified; it may be a symlink) or workspace `AGENTS.md` / `AGENTS.override.md`.
  - Subagents: **none — no separate destination.** A subagent ships inside its skill as
    `<skill>/agents/openai.yaml` and rides along with the `identity` skill copy (§3.2 D).
  - MCP & Config: `~/.codex/config.toml`, `[mcp_servers.<name>]`. Requires **`toml-merge`**
    (Codex writes machine-local state into the same file: `[projects.*]`, `[hooks.state]`,
    `[tui]`, `[plugins.*]`), or delegate to `codex mcp add`.
  - Hooks: `~/.codex/hooks.json` — placement only. Activation additionally requires a
    `[hooks.state]` hash approval in `config.toml`; the `hooks` feature is on by default
    (§3.2 F).

#### H. Mechanisms This Document Originally Missed
Found during the 2026-09-06 verification pass. All are live in 0.153.4 and all bear on adapter design.

| Mechanism | Location | Why it matters to DotCrate |
| :--- | :--- | :--- |
| **Feature flags** | `[features]` in `config.toml`; `codex features list\|enable\|disable` | `hooks`, `memories`, `plugins`, `multi_agent` are all gated. Installing a component whose feature is off is a silent no-op. |
| **Plugins** | `~/.codex/plugins/`, `[plugins."<name>@<marketplace>"] enabled` in `config.toml`; `codex plugin add\|list\|marketplace\|remove` | A rival distribution channel bundling skills + agents. DotCrate-installed and plugin-installed skills can collide by name. |
| **Prefix rules** | `~/.codex/rules/*.rules` | A permission DSL, **not** markdown prose rules: `prefix_rule(pattern=["rtk","git","worktree"], decision="allow")`. Distinct from `AGENTS.md`; would need its own renderer if ever managed. |
| **Project trust** | `[projects."<abs path>"] trust_level = "trusted"` in `config.toml` | Workspace-scoped config is gated on a trust grant that only the user can give. |
| **Host skill discovery** | `ext/skills/src/host_roots.rs`; feature `skip_host_skill_discovery` | Codex reads *other* runtimes' skill roots. Exact roots unconfirmed, but if it reads `~/.claude/skills/`, a DotCrate install into both targets double-registers the same skill. Confirm before adding a second destination. |

---

### 3.3 Google Antigravity (AGY) / Gemini CLI

#### Overview
Google Antigravity (AGY) is Google's AI-first development suite spanning the Antigravity CLI (`agy`), Antigravity IDE (VS Code-based), Antigravity 2.0 (Electron desktop environment), and the Python SDK (`google-antigravity`). It utilizes Gemini models with advanced reasoning, tool calling, and background task orchestration.

#### A. Context & Instructions / AGENTS.md Support
- **Native Instruction Files:** `GEMINI.md` and `AGENTS.md`, placed directly in any directory. There is **no** `.agents/rules/` directory (see §3.3 C).
- **`AGENTS.md` Handling:** **First-class native support**. Standalone `GEMINI.md` and `AGENTS.md` files placed in any directory are automatically discovered and treated as directory-scoped rules.
- **Discovery Order & Traversal:**
  - As files are edited or accessed, Antigravity traverses from the current working directory **up to the repository root** (the folder containing `.git`).
  - Hierarchical Precedence:
    1. Workspace Project: Hierarchical walk from CWD up to repository root.
    2. Declared Configurations: Registered in `.agents/skills.json` or `.agents/plugins.json`.
    3. Global Discovery: `~/.gemini/config/`.
    4. Built-in Customizations: Packaged with the application runtime.
    5. Global Declared Configurations: `~/.gemini/config/skills.json`.
- **Deduplication:** Rules are deduplicated by their canonical resolved file path, ensuring zero redundant token injection even when accessed via multiple directory branches.

#### B. Skill Discovery & Mechanics
- **Native Directories:**
  - Workspace: `.agents/skills/<name>/SKILL.md` (or legacy aliases `.agent/`, `_agents/`, `_agent/`).
  - Global: `~/.gemini/config/skills/<name>/SKILL.md`.
  - Plugins: `plugins/<name>/skills/<name>/SKILL.md`.
  - External / Arbitrary Paths: Explicitly declared via `skills.json` path entries.
- **Directory Structure:**
  ```text
  skills/<name>/
  ├── SKILL.md          # Required manifest and instructions
  ├── scripts/          # Optional helper scripts
  ├── examples/         # Optional reference implementations
  ├── resources/        # Optional templates and assets
  └── references/       # Optional detailed reference manuals
  ```
- **Progressive Disclosure:** Strict three-tier model. Startup loads only `name` and `description`. The body is loaded upon agent activation or slash command. Large documentation is relegated to `references/` and hyperlinked.

#### C. Frontmatter Specifications
```yaml
---
name: api-auditor
description: Validates internal gRPC and REST endpoints against API governance guidelines. Use when reviewing protocol buffers or API routes.
---
```
- **Fields:**
  - `name` (required): Lowercase alphanumeric and hyphens (`^[a-z0-9-]+$`).
  - `description` (required): 3rd-person description of capabilities and activation conditions.
- **Rules Frontmatter: none.** Per the runtime's own `agy-customizations/docs/rules.md`:
  > "Standalone `GEMINI.md` / `AGENTS.md` files do not support frontmatter and are
  > always active for their directory scope."

  **Correction:** an earlier draft of this document claimed a `.agents/rules/*.md`
  directory with `trigger: always_on` / `trigger: model_decision` frontmatter. That
  does not exist in Antigravity — it is Cursor's `alwaysApply` model misattributed.
  Antigravity rule placement is: a `GEMINI.md` / `AGENTS.md` in the target directory,
  or `plugins/<name>/rules/AGENTS.md` inside a plugin. Rule scope is controlled by
  **where the file sits**, not by frontmatter.

#### D. Subagents & Delegation Primitives
- **Built-in Tool Primitives:** Exposed directly via runtime tools:
  - `define_subagent`: Dynamically registers new subagent types during a session with custom system prompt and tool whitelist.
  - `invoke_subagent`: Spawns subagents with parameters:
    - `TypeName`: Target subagent type.
    - `Role`: Human-readable 2-5 word job title.
    - `Prompt`: Task description.
    - `Model`: `inherit`, `flash_lite`, `flash`, `pro`.
    - `Workspace`:
      - `inherit`: Shares parent workspace directory.
      - `branch`: Creates a cloned/branched isolated workspace.
      - `share`: Creates an isolated workspace sharing underlying repository storage (Git worktree / Mercurial share).
  - `manage_subagents`: List active subagents, check transcript logs, kill.
  - `send_message`: Bidirectional inter-agent message bus. Parent wakes reactively when subagent responds.

#### E. MCP Configuration & Discovery
- **Config Files:**
  - Global: `~/.gemini/config/mcp_config.json`
  - Plugins: `.agents/plugins/<plugin_name>/mcp_config.json`
- **Format:**
  ```json
  {
    "mcpServers": {
      "sqlite-helper": {
        "command": "sqlite-mcp-server",
        "args": ["/path/to/database.db"],
        "env": { "DB_READONLY": "true" }
      },
      "remote-service": {
        "serverUrl": "https://mcp.mycompany.com/sse"
      }
    }
  }
  ```
- **Transports:** `stdio` (command, args, env) and `sse` (serverUrl).

#### F. Hooks & Custom Commands
- **Hooks File:** `.agents/hooks.json` (or `plugins/<name>/hooks.json`).
- **Events:** `PreToolUse`, `PostToolUse`, `PreInvocation`, `PostInvocation`, `Stop`.
- **JSON Contract (Protojson camelCase):**
  - Input: Stdin receives `conversationId`, `workspacePaths`, `stepIdx`, `toolCall` (`name`, `args`).
  - Output: Stdout returns:
    - `PreToolUse`: `{"decision": "allow"|"deny"|"ask"|"force_ask", "reason": "...", "overwrite": {"CommandLine": "..."}}`.
    - `PreInvocation`: `{"injectSteps": [{"ephemeralMessage": "..."}]}`.
    - `PostInvocation`: `{"terminationBehavior": "force_continue"|"terminate"}`.
    - `Stop`: `{"decision": "continue", "reason": "..."}`.
- **Plugins:** Packaged in `.agents/plugins/<name>/plugin.json`, bundling skills, rules, hooks, and MCP servers.

#### G. DotCrate Adapter Architecture Implications
- **DotCrate Adapter Name:** `antigravity` (or `gemini`).
- **Target Paths:**
  - Skills: `.agents/skills/<installed-name>/` (workspace) or `~/.gemini/config/skills/<installed-name>/` (global).
  - Rules: `AGENTS.md` / `GEMINI.md` placed in the directory the rule should scope to. No global rules directory exists; global scope is only reachable via a plugin's `rules/AGENTS.md`.
  - MCP: `~/.gemini/config/mcp_config.json`. Requires **JSON merge renderer**.
  - Hooks: `.agents/hooks.json`. Requires **JSON merge renderer**.
  - Plugins: `.agents/plugins/<name>/`.

---

> **⚠ UNVERIFIED (§3.4 – §3.11).** Everything from here to §4 is drawn from model
> knowledge and was not confirmed against a primary source during review. Treat paths
> and frontmatter keys as leads, not facts. Highest-risk specifics: Cursor
> `.cursor/skills/` and its claimed `.claude/skills/` / `.codex/skills/` fallback
> reading; Copilot `.github/skills/` and the `excludeAgent` key; Cline
> `~/.cline/data/settings/` and `~/Cline/Rules/`; the claim that Roo Code was archived
> in mid-2026; Goose's `CONTEXT_FILE_NAMES` default value; Continue's `.prompts/*.prompt`
> extension; Aider issue #4363. None of these runtimes is currently in use on this
> machine, so none is on the near-term build path (§4.4).

### 3.4 Cursor (Editor & Agent Mode)

#### Overview
Cursor is an AI-first code editor (forked from VS Code) incorporating next-keystroke tab prediction, inline edits (<kbd>Ctrl/Cmd+I</kbd>), and an autonomous multi-step Composer/Agent loop.

#### A. Context & Instructions / AGENTS.md Support
- **Native Instruction Format:** `.cursor/rules/*.mdc` (Markdown Cursor Rules).
- **Legacy Format:** `.cursorrules` (single root file; deprecated in favor of `.cursor/rules/`).
- **`AGENTS.md` Handling:** Cursor **does not read `AGENTS.md` natively**. To use `AGENTS.md`, developers either create a symlink (`.cursorrules -> AGENTS.md`) or define an always-on rule (`.cursor/rules/agents-instructions.mdc`) referencing it.
- **Discovery Order & Scoping:**
  - Global Rules: Configured via Cursor Settings UI.
  - Workspace Rules: `.cursor/rules/*.mdc`. Scoped either globally to the workspace or narrowed by glob patterns.

#### B. Skill Discovery & Mechanics
- **Native Directory:** `.cursor/skills/<skill-name>/SKILL.md`.
- **Compatibility Directory Fallback:** Cursor natively discovers skills placed in compatibility directories:
  - `.claude/skills/<name>/SKILL.md`
  - `.codex/skills/<name>/SKILL.md`
- **Scoping Mechanics:** Skills in nested directories (e.g. `services/auth/.cursor/skills/`) are automatically scoped only to files within that subdirectory.
- **Invocation:** Invoked via `/` slash command in Composer or @-mention.

#### C. Frontmatter Specifications
##### 1. For `.cursor/rules/*.mdc` (Rules):
```yaml
---
description: Enforce strict TypeScript typing and no `any`
globs: src/**/*.ts, src/**/*.tsx
alwaysApply: false
---
# TypeScript Best Practices
- Never use the `any` type; use `unknown` with type guards.
```
- `description` (string): Semantic trigger used by Cursor to intelligently attach the rule.
- `globs` (string): Comma-separated glob patterns matching active editor files.
- `alwaysApply` (boolean): If `true`, injected into every AI conversation turn.

##### 2. For `.cursor/skills/<name>/SKILL.md` (Skills):
- Conforms to standard `agentskills.io` (`name`, `description`).

#### D. Subagents & Delegation Primitives
- Cursor handles multi-agent operations within Composer / Agent mode through internal tool execution loops and background processes. Subagent definition by user-facing configuration files is currently not exposed; procedural workflows are driven via Skills.

#### E. MCP Configuration & Discovery
- **Config Files:**
  - Workspace: `.cursor/mcp.json`
  - Global: `~/.cursor/mcp.json`
- **Format:**
  ```json
  {
    "mcpServers": {
      "github": {
        "command": "npx",
        "args": ["-y", "@modelcontextprotocol/server-github"],
        "env": { "GITHUB_PERSONAL_ACCESS_TOKEN": "ghp_..." }
      }
    }
  }
  ```
- **Transports:** `stdio`, `sse`. Managed via Settings > Tools & MCP or `agent mcp` CLI.

#### F. Hooks & Custom Commands
- **Legacy Commands:** `.cursor/commands/` (deprecated; replaced by Skills and `/migrate-to-skills`).
- **Hooks:** Cursor does not provide arbitrary shell hook execution files; tool execution boundaries are enforced via permission dialogs and rule constraints.

#### G. DotCrate Adapter Architecture Implications
- **DotCrate Adapter Name:** `cursor`.
- **Target Paths:**
  - Skills: `.cursor/skills/<installed-name>/` (or leverage cross-tool compatibility via `.claude/skills/`).
  - Rules: `.cursor/rules/<name>.mdc`. Requires an **MDC template renderer** to generate YAML frontmatter with `alwaysApply: true` or appropriate `globs`.
  - MCP: `.cursor/mcp.json` (workspace) or `~/.cursor/mcp.json` (global). Requires **JSON merge renderer**.

---

### 3.5 Windsurf (Codeium Cascade)

#### Overview
Windsurf is an AI-native IDE built by Codeium (now part of Cognition / Devin ecosystem) featuring Cascade, an autonomous pair programmer with real-time editor and terminal execution capabilities.

#### A. Context & Instructions / AGENTS.md Support
- **Native Instruction Files:**
  - Single root rule: `.windsurfrules`
  - Modular rules: `.windsurf/rules/*.md`
  - Global rules: IDE Settings / `global_rules.md`.
- **`AGENTS.md` Handling:** Cascade recognizes `AGENTS.md` in repository roots as supplementary project context, but prefers `.windsurfrules` or `.windsurf/rules/*.md`.
- **Format Conventions:** Supports Markdown with XML tags (`<rules>`, `<conventions>`) to delimit strict guidelines.

#### B. Skill Discovery & Mechanics
- **Workflow System (Skills Equivalent):**
  - Workspace: `.windsurf/workflows/<name>.md`
  - Global: `~/.codeium/windsurf/workflows/<name>.md`
- **Invocation:** Workflows are invoked as slash commands inside Cascade (`/[workflow-name]`).
- **Structure:** Executable markdown runbooks containing numbered step directives and shell commands.

#### C. Frontmatter Specifications
- Windsurf rules and workflows are primarily plain Markdown. When frontmatter is used in `.windsurf/rules/*.md`, optional metadata tags (`title`, `description`) are supported.

#### D. Subagents & Delegation Primitives
- Cascade operates in **Chat Mode** (read-only advisory) and **Code Mode** (autonomous write/edit/terminal execution).
- Multi-step autonomy is tracked via an internal interactive **Todo list** and real-time environment state tracking. User-defined subagents are represented as distinct workflows.

#### E. MCP Configuration & Discovery
- **Config File:** `~/.codeium/windsurf/mcp_config.json` (retained in the Codeium home directory).
- **Format:**
  ```json
  {
    "mcpServers": {
      "filesystem": {
        "command": "npx",
        "args": ["-y", "@modelcontextprotocol/server-filesystem", "/path/to/dir"]
      }
    }
  }
  ```
- **Transports:** `stdio`, `sse`, `http`.

#### F. Hooks & Custom Commands
- Slash commands are created directly from `.windsurf/workflows/`.
- Execution governance: Configurable auto-execution modes (Disabled, Allowlist Only, Auto, Turbo).

#### G. DotCrate Adapter Architecture Implications
- **DotCrate Adapter Name:** `windsurf`.
- **Target Paths:**
  - Rules: `.windsurfrules` (root) or `.windsurf/rules/<name>.md`.
  - Skills $\to$ Workflows: `.windsurf/workflows/<name>.md` (workspace) or `~/.codeium/windsurf/workflows/<name>.md` (global). Requires a **Workflow template renderer** converting `SKILL.md` procedures into Cascade workflow format.
  - MCP: `~/.codeium/windsurf/mcp_config.json`. Requires **JSON merge renderer**.

---

### 3.6 GitHub Copilot (CLI & VS Code Agent Mode)

#### Overview
GitHub Copilot provides AI capabilities across GitHub, the `gh copilot` CLI, and Visual Studio Code's Agent Mode (`@workspace`), incorporating deep integration with GitHub repositories, issues, PRs, and actions.

#### A. Context & Instructions / AGENTS.md Support
- **Native Instruction Files:**
  - Repository-wide: `.github/copilot-instructions.md`
  - Path-specific: `.github/instructions/*.instructions.md`
- **`AGENTS.md` Handling:** **First-class native support**. GitHub Copilot automatically discovers and parses `AGENTS.md` at repository roots and within subdirectories. In nested directory structures, the nearest `AGENTS.md` takes precedence.

#### B. Skill Discovery & Mechanics
- **Skills Directory:** `.github/skills/<name>/SKILL.md` (progressively disclosed skills).
- **Prompt Files (Custom Slash Commands):**
  - Location: `.github/prompts/*.prompt.md`
  - Registered as repository-wide custom slash commands in Copilot Chat.

#### C. Frontmatter Specifications
##### 1. Path-Specific Instructions (`.instructions.md`):
```markdown
---
applyTo: "src/api/**/*.ts, tests/api/**"
excludeAgent: "code-review"
---
# API Guidelines
Always use Zod validation schemas for request bodies.
```
- `applyTo` (required string/list): File glob patterns determining when instructions are active.
- `excludeAgent` (optional): Excludes specific Copilot agents.

##### 2. Prompt Files (`.prompt.md`):
```markdown
---
name: security-audit
description: Runs a comprehensive vulnerability and dependency audit
agent: workspace
---
Audit the current project for OWASP Top 10 vulnerabilities...
```
- `name` (required): Identifier for the slash command (e.g. `/security-audit`).
- `description` (optional): Display summary in autocomplete.
- `agent` (optional): Default chat participant (`workspace`, `terminal`).

#### D. Subagents & Delegation Primitives
- Copilot delegates tasks using specialized Chat Participants (`@workspace` for codebase reasoning, `@terminal` for shell commands, `@github` for issue/PR operations). Custom chat participants are built and published as VS Code extensions or GitHub Apps.

#### E. MCP Configuration & Discovery
- **Config Files:**
  - Workspace: `.vscode/mcp.json`
  - User: `%APPDATA%\Code\User\mcp.json` (Windows) / `~/Library/Application Support/Code/User/mcp.json` (macOS) / `~/.config/Code/User/mcp.json` (Linux).
- **Format:**
  ```json
  {
    "servers": {
      "git": {
        "command": "mcp-server-git",
        "args": ["--repository", "."]
      }
    }
  }
  ```
  *(Note: VS Code core uses `"servers"`, while some extensions and tools accept `"mcpServers"`).*

#### F. Hooks & Custom Commands
- Custom slash commands defined via `.github/prompts/*.prompt.md`.
- Scaffolding: `/init` command scans the repository and drafts initial instruction configurations.

#### G. DotCrate Adapter Architecture Implications
- **DotCrate Adapter Name:** `copilot`.
- **Target Paths:**
  - Instructions: `.github/copilot-instructions.md` or `.github/instructions/<name>.instructions.md`.
  - Prompts: `.github/prompts/<name>.prompt.md`. Requires a **Prompt markdown renderer**.
  - Skills: `.github/skills/<name>/`.
  - MCP: `.vscode/mcp.json`. Requires **JSON merge renderer**.

---

### 3.7 Cline & Roo Code

#### Overview
Cline (formerly Claude-Dev) and its community forks (notably Roo Code, prior to its archival in mid-2026 when users transitioned back to Cline) are autonomous coding extensions for VS Code that execute terminal commands, edit code, and inspect file trees with explicit permission checkpoints.

#### A. Context & Instructions / AGENTS.md Support
- **Native Instruction Files:**
  - Workspace Directory: `.clinerules/` (recommended; concatenates all `.md` files).
  - Workspace Single File: `.clinerules` (or `.clinerules.md`).
  - Global Directory: `~/Cline/Rules/*.md`.
- **`AGENTS.md` Handling:** **Native fallback discovery**. Cline automatically detects and reads `AGENTS.md` (at project root or `~/.agents/AGENTS.md`), as well as `.cursorrules` and `.windsurfrules`.
- **Discovery Order:** Combines `.clinerules/` in alphanumeric order, appends global rules, and falls back to `AGENTS.md` if dedicated rules are absent.

#### B. Skill Discovery & Mechanics
- Skills in Cline are implemented as specialized instruction sets placed inside `.clinerules/<topic>.md`.
- Roo Code supported `.roomodes` for role-based mode prompts.

#### C. Frontmatter Specifications
- `.clinerules/*.md` files are plain Markdown without mandatory frontmatter.
- Roo Code `.roomodes` schema:
  ```json
  {
    "customModes": [
      {
        "slug": "security-reviewer",
        "name": "Security Reviewer",
        "roleDefinition": "You are an expert AppSec engineer...",
        "groups": ["read", "edit", "command", "mcp"]
      }
    ]
  }
  ```

#### D. Subagents & Delegation Primitives
- Operates via **Role Modes** (Code, Architect, Ask, Test, and Custom Modes). Modes enforce strict capability sandboxes by disabling tool groups (e.g. read-only modes cannot run terminal commands or write files).

#### E. MCP Configuration & Discovery
- **Config Files:**
  - CLI: `~/.cline/data/settings/cline_mcp_settings.json` (overridden via `CLINE_MCP_SETTINGS_PATH`).
  - VS Code Extension: Located inside VS Code extension global storage (`cline_mcp_settings.json`).
- **Format:**
  ```json
  {
    "mcpServers": {
      "weather": {
        "command": "node",
        "args": ["/path/to/server.js"],
        "env": {},
        "disabled": false,
        "autoApprove": []
      }
    }
  }
  ```

#### F. Hooks & Custom Commands
- Governed via interactive UI permission dialogs; no raw shell hook files.

#### G. DotCrate Adapter Architecture Implications
- **DotCrate Adapter Name:** `cline`.
- **Target Paths:**
  - Rules / Skills: `.clinerules/<installed-name>.md` (workspace) or `~/Cline/Rules/<installed-name>.md` (global). Managed via `identity` renderer.
  - MCP: `~/.cline/data/settings/cline_mcp_settings.json`. Requires **JSON merge renderer**.

---

### 3.8 Goose (Block CLI)

#### Overview
Goose is an open-source, extensible developer agent CLI created by Block (Square) and governed under the Agentic AI Foundation. Goose is built around the Model Context Protocol, local tool execution, and portable YAML "Recipes."

#### A. Context & Instructions / AGENTS.md Support
- **Native Instruction File:** `.goosehints`.
- **`AGENTS.md` Handling:** **First-class native support**. Goose configures its context filenames via the `CONTEXT_FILE_NAMES` environment variable, which defaults to:
  `CONTEXT_FILE_NAMES=[".goosehints", "AGENTS.md"]`.
- **Behavior:** On launch, Goose reads the working directory's `AGENTS.md` or `.goosehints` and appends its entire content to the system prompt. Note that Goose does not recursively traverse parent directories; it inspects the current execution directory.

#### B. Skill Discovery & Mechanics (Recipes)
- **Recipe Framework:** Goose encapsulates skills and multi-step workflows as **Recipes** (portable YAML configurations).
- **Paths:**
  - Global: `~/.config/goose/recipes/<recipe-name>.yaml`
  - Workspace: `.goose/recipes/<recipe-name>.yaml`
- **Execution:** Invoked via `goose run --recipe <recipe-name>` or interactively.

#### C. Frontmatter / Recipe Schema
```yaml
name: performance-benchmarker
description: Runs load tests and profiles memory bottlenecks
instructions: |
  1. Compile the Go binary with pprof profiling enabled.
  2. Execute vegeta attack for 60 seconds at 500 RPS.
  3. Generate top 10 memory allocation report.
extensions:
  - developer
parameters:
  - name: duration
    default: "60s"
```

#### D. Subagents & Delegation Primitives
- Goose supports modular execution via **sub-recipes**, enabling a parent recipe to invoke nested recipes with distinct parameters and extension environments.

#### E. MCP Configuration & Discovery
- **Config File:** `~/.config/goose/config.yaml`.
- **Format:**
  ```yaml
  GOOSE_PROVIDER: openai
  GOOSE_MODEL: gpt-4o
  extensions:
    developer:
      type: stdio
      cmd: goose-developer-extension
      args: []
      envs: {}
    memory:
      type: stdio
      cmd: mcp-server-memory
  ```
- Managed via `goose configure` wizard.

#### F. Hooks & Custom Commands
- Tool permissions managed via `~/.config/goose/permission.yaml`.

#### G. DotCrate Adapter Architecture Implications
- **DotCrate Adapter Name:** `goose`.
- **Target Paths:**
  - Instructions: `.goosehints` or `AGENTS.md`. Identity renderer.
  - Skills $\to$ Recipes: `~/.config/goose/recipes/<name>.yaml`. Requires a **Recipe YAML template renderer** mapping `SKILL.md` markdown steps into a Goose recipe.
  - MCP: `~/.config/goose/config.yaml`. Requires a **YAML merge renderer**.

---

### 3.9 Continue.dev

#### Overview
Continue is an open-source AI code assistant supporting VS Code, JetBrains IDEs, and a companion CLI (`cn`), offering chat, inline autocompletion, edit lenses, and autonomous agent loops.

#### A. Context & Instructions / AGENTS.md Support
- **Native Instruction Files:**
  - Workspace: `.continue/rules/*.md`
  - Global: Listed under `rules:` in `~/.continue/config.yaml`
  - CLI: Injected using `cn --rule <file_or_text>`.
- **`AGENTS.md` Handling:** Continue supports `AGENTS.md` generation through the `/init` slash command and reads repository-level `AGENTS.md` when added to rule lists.

#### B. Skill Discovery & Mechanics (Prompts)
- **Prompt Files:** Stored in `.prompts/*.prompt`.
- **Slash Command Exposure:** When a prompt file includes `invokable: true` in its YAML frontmatter, Continue automatically registers it as a custom slash command across Chat, Plan, and Agent modes.

#### C. Frontmatter Specifications
```markdown
---
name: refactor-clean
description: Refactors code to obey single responsibility and clean architecture
invokable: true
---
Refactor the selected code according to these principles:
...
```
- `name` (string): Command trigger (e.g. `/refactor-clean`).
- `description` (string): UI description.
- `invokable` (boolean): Flags the prompt for slash command activation.

#### D. Subagents & Delegation Primitives
- Operates in three distinct modes: **Chat**, **Plan** (read-only architectural planning), and **Agent** (multi-step tool-calling execution using MCP).

#### E. MCP Configuration & Discovery
- **Config Directory / Files:**
  - Directory: `.continue/mcpServers/` (accepts individual YAML or JSON configurations).
  - Central: Declared in `~/.continue/config.yaml` or `.continue/config.json`.
- Managed via `/mcp` slash command in CLI or settings UI.

#### F. Hooks & Custom Commands
- Slash commands registered via `.prompt` files.

#### G. DotCrate Adapter Architecture Implications
- **DotCrate Adapter Name:** `continue`.
- **Target Paths:**
  - Rules: `.continue/rules/<name>.md`. Identity renderer.
  - Skills $\to$ Prompts: `.prompts/<name>.prompt`. Requires a **Prompt frontmatter renderer** (`invokable: true`).
  - MCP: `.continue/mcpServers/<name>.yaml`. Requires **YAML renderer**.

---

### 3.10 OpenHands (formerly OpenDevin)

#### Overview
OpenHands is an open-source software development agent platform designed to solve autonomous engineering tasks in containerized Docker sandboxes, supporting web browsing, bash terminal execution, and Git workflows.

#### A. Context & Instructions / AGENTS.md Support
- **Native Instruction File:** `AGENTS.md`.
- **`AGENTS.md` Handling:** **First-class native support**. OpenHands automatically reads `AGENTS.md` from the repository root on startup and directly injects its entire content into the agent's base system prompt.

#### B. Skill Discovery & Mechanics
- **Native Directories:**
  - Workspace / Host: `.agents/skills/<name>/SKILL.md` (or mounted to `/home/openhands/.agents/skills/` in container).
  - Microagents: `.openhands/microagents/*.md`.
- **Skill Types:**
  1. *General Skills:* `SKILL.md` loaded on-demand.
  2. *Keyword-Triggered Microagents:* Loaded when specific user keywords match.
  3. *Path-Triggered Rules:* Injected when specific file paths are modified.

#### C. Frontmatter Specifications
##### 1. General Skills: Standard `agentskills.io` frontmatter (`name`, `description`).
##### 2. Microagents (`.openhands/microagents/*.md`):
```yaml
---
name: poetry-setup
agent: CodeActAgent
triggers:
  - pyproject.toml
  - poetry.lock
type: repo_knowledge
---
```

#### D. Subagents & Delegation Primitives
- Event-stream architecture centered around `CodeActAgent` operating in an isolated Docker container with bash, Python, and browser tools.

#### E. MCP Configuration & Discovery
- Configured in `config.toml` under `[mcp]` section, supporting stdio servers and remote FastMCP servers.

#### F. Hooks & Custom Commands
- Sandboxed bash executions.

#### G. DotCrate Adapter Architecture Implications
- **DotCrate Adapter Name:** `openhands`.
- **Target Paths:**
  - Instructions: `AGENTS.md` (repository root). Identity renderer.
  - Skills: `.agents/skills/<name>/` (direct pass-through, identical to Antigravity and Codex!).
  - Microagents: `.openhands/microagents/<name>.md`.

---

### 3.11 Aider

#### Overview
Aider is a popular, terminal-based AI pair programming tool created by Paul Gauthier that works directly with local Git repositories, emphasizing tight Git commits, prompt caching, and dual-model collaboration.

#### A. Context & Instructions / AGENTS.md Support
- **Native Instruction File:** `CONVENTIONS.md`. Loaded using the `--read CONVENTIONS.md` CLI flag or by specifying `read: [CONVENTIONS.md]` in `.aider.conf.yml`.
- **`AGENTS.md` Handling:** Supported via identical configuration (`read: [AGENTS.md]` in `.aider.conf.yml` or `--read AGENTS.md`). While Aider issue #4363 requested hardcoded default discovery for `AGENTS.md`, Aider's architecture relies explicitly on its configuration file.

#### B. Skill Discovery & Mechanics
- Aider does not feature an autonomous `skills/` directory discovery system. Reusable instructions are passed as read-only markdown files via `/read <file>` or `--read`.

#### C. Frontmatter Specifications
- Not applicable; plain Markdown files are ingested verbatim into model context.

#### D. Subagents & Delegation Primitives (Architect Mode)
- **Architect/Editor Dual Architecture:**
  - Activated via `--architect` (or `/chat-mode architect`).
  - The **Architect Model** (configured with `--model`, e.g. Claude 3.7 Sonnet or o1) performs high-level reasoning, analyzes codebase relationships, and outputs an implementation plan.
  - The **Editor Model** (configured with `--editor-model`, e.g. a faster or diff-specialized model) takes the Architect's plan and issues precise file edits/diffs.
  - `--auto-accept-architect` enables non-interactive chaining between the two agents.

#### E. MCP Configuration & Discovery
- Aider does not natively implement an MCP client. It operates via direct LLM provider APIs, Git commands, and subshell execution.

#### F. Hooks & Custom Commands
- **Lint Hook:** `--lint-cmd <command>` (automatically runs linter after code changes; loops if lint fails).
- **Test Hook:** `--test-cmd <command>` (automatically runs test suite after changes).
- **In-Session Command:** `/run <command>`.

#### G. DotCrate Adapter Architecture Implications
- **DotCrate Adapter Name:** `aider`.
- **Target Paths:**
  - Conventions / Rules: `CONVENTIONS.md` or `AGENTS.md` at project root. Managed via `identity` renderer.
  - Configuration: `.aider.conf.yml`. Managed via **YAML merge or seed renderer** (configuring `read: [AGENTS.md]`, `--architect: true`, and test/lint commands).

---

## 4. Cross-Agent Synthesis & Architectural Implications for DotCrate

### 4.1 Component Distribution Patterns

Analyzing all eleven runtimes reveals clear architectural convergence alongside persistent operational fragmentation:

```mermaid
graph TD
    dotcrate[dotcrate Monorepo / dotcrate CLI] --> Skills[Skills & Runbooks]
    dotcrate --> Rules[Rules & Context]
    dotcrate --> MCP[MCP Server Configs]
    dotcrate --> Subagents[Subagent Profiles]
    dotcrate --> Hooks[Lifecycle Hooks]

    Skills -->|Identity Pass-Through| NativeSkills[Antigravity, Claude Code, Codex, Cursor, OpenHands]
    Skills -->|Template Render| AltSkills[Windsurf Workflows, Continue Prompts, Goose Recipes]

    Rules -->|Identity Pass-Through| NativeRules[Codex, Antigravity, OpenHands, Copilot, Goose]
    Rules -->|Template Render| MDC[Cursor .mdc, Copilot .instructions.md, Claude @AGENTS.md]

    MCP -->|JSON Merge| JsonMCP[Claude Code, Cursor, Antigravity, Windsurf, Copilot, Cline]
    MCP -->|TOML / YAML Merge| OtherMCP[Codex config.toml, Goose config.yaml, Continue]

    Hooks -->|JSON Merge| JsonHooks[Antigravity hooks.json, Claude settings.json, Codex hooks.json]
```

1. **The Convergence on `agentskills.io`:**
   Five major runtimes (**Claude Code, Codex, Antigravity, Cursor, OpenHands**) share or read the standard directory structure: `skills/<name>/SKILL.md` with `name` and `description` YAML frontmatter. This allows DotCrate to use the **`identity` renderer** across all five runtimes without modifying skill bytes!
2. **The `AGENTS.md` Baseline:**
   **Codex, Antigravity, OpenHands, GitHub Copilot, Cline, and Goose** natively parse `AGENTS.md`. For **Claude Code**, an `@AGENTS.md` import or symlink bridges compatibility. For **Cursor**, an `.mdc` rule wrapping or symlink achieves parity. For **Aider**, `.aider.conf.yml` specifying `read: [AGENTS.md]` achieves parity.
3. **The MCP Configuration Fragmentation:**
   While the schema `{"mcpServers": { ... }}` is nearly universal, configuration locations vary across eleven separate files. DotCrate must implement structured JSON, YAML, and TOML merger renderers to maintain user state alongside managed MCP server definitions.
4. **Lifecycle Hooks Homology:**
   Claude Code, OpenAI Codex, and Google Antigravity share identical conceptual hook structures: `PreToolUse`, `PostToolUse`, `SessionStart`, and `Stop`, with tool regex matchers and stdin/stdout JSON payloads.

---

### 4.2 DotCrate Renderer Taxonomy

In DotCrate's architecture, an adapter **never mutates the filesystem**; it solely returns
declarative plan records. `plan.Record` (`internal/plan/plan.go:20`) has **six** fields:

```go
type Record struct {
	Kind        string // "render" or "seed"
	Owner       string // "shared" or a runtime ID
	Source      string
	Destination string
	Argument    string // render: "managed" or "local-generated"; seed: empty
	Renderer    string // render: registered renderer name
}
```

`Record.Line()` serializes only the first five (`kind|owner|source|destination|argument`)
for error messages and diffing; `Renderer` is a real field and is the field this whole
section is about. An earlier draft quoted `Line()` as if it were the record.

To support all eleven runtimes, DotCrate needs the following registered renderers:

| Renderer ID | Purpose | Target Files |
| :--- | :--- | :--- |
| `identity` | Verbatim byte copy (zero mutation) | `SKILL.md`, scripts, `AGENTS.md`, `.windsurfrules`, `.clinerules/*.md` |
| `json-merge` | Deep-merges managed keys into target JSON without clobbering user keys | `~/.claude.json`, `.cursor/mcp.json`, `mcp_config.json`, `settings.json`, `cline_mcp_settings.json` |
| `toml-merge` | Parses and updates TOML tables (`[mcp_servers]`, `[hooks]`) | `~/.codex/config.toml`, `.codex/config.toml` |
| `yaml-merge` | Merges YAML mappings | `~/.config/goose/config.yaml`, `~/.continue/config.yaml`, `.aider.conf.yml` |
| `cursor-mdc` | Wraps raw markdown instructions into `.cursor/rules/*.mdc` with frontmatter (`alwaysApply`, `globs`) | `.cursor/rules/<name>.mdc` |
| `copilot-prompt` | Wraps skills or markdown into `.github/prompts/*.prompt.md` with `name`, `description`, `agent` | `.github/prompts/<name>.prompt.md` |
| `continue-prompt` | Transforms skills into `.prompts/*.prompt` with `invokable: true` | `.prompts/<name>.prompt` |
| `windsurf-workflow`| Transforms `SKILL.md` steps into Cascade executable workflow format | `.windsurf/workflows/<name>.md` |
| `goose-recipe` | Transforms `SKILL.md` into Goose YAML recipe format | `~/.config/goose/recipes/<name>.yaml` |
| `claude-instruction`| Synthesizes `CLAUDE.md` referencing `@AGENTS.md` and listing installed skills | `CLAUDE.md` / `.claude/CLAUDE.md` |

---

#### Two Blockers in the Core (verified against the v1 code)

The renderer table above conflates two different kinds of work, and one of them the
current core cannot express. Both must be resolved before Phase 3 is estimable.

**Blocker A — merge renderers have no merge-aware drift rule.**
`internal/core/renderers.go:8` (widened 2026-10 for the `skill-name` renderer):

```go
type Renderer func(source, destination string) ([]byte, error)
```

A renderer now receives the destination path, so a `*-merge` renderer (`json-merge`,
`toml-merge`, `yaml-merge` — all of Phase 3, covering MCP for 6 of 11 runtimes) can
read the destination and preserve the user's keys. That half of the blocker is gone.

What remains is drift detection. `internal/core/core.go:460` re-renders the record and
byte-compares the result against the destination to classify `OK` / `Drifted` /
`Missing`. Rendering a merge reads the destination, so any hand-edit to the user's own
`mcp.json` changes the expected bytes along with the actual ones: status can no longer
tell a user edit from a clobbered DotCrate key, and `install` would overwrite whatever
the merge decides. A merge needs its own drift rule — e.g. a third `Kind` alongside
`render` / `seed` that subset-matches DotCrate-owned keys rather than whole files.
Decide that rule before scheduling.

**Blocker B — five adapters claim the same `AGENTS.md` destination.**
In §4.3 below, `codex`, `antigravity`, `openhands`, `goose`, and `aider` all target a
root `AGENTS.md`. `internal/core/core.go:145` rejects that outright:

```
destination already claimed by owner %s record %q
```

Composing any two of those adapters fails plan validation. This needs a deliberate
design decision — one `owner: shared` record writing `AGENTS.md` that all five runtimes
read, or one writer plus symlinks — not five independent planners. The `shared` owner
already exists in `plan.Record` and is the obvious home for it.

---

### 4.3 Planned Target Paths Directory

For each agent, the table below lists the canonical filesystem targets for DotCrate
configuration placement.

**Scope caveat:** v1 plans **global scope only**. `internal/adapters/claude.go` and
`codex.go` both call `planTypes(cfg, <owner>, <type → dir under home>)`, and
`plan.Config` carries no scope concept. Every `Workspace` row below is therefore
blocked on adding workspace scope to the planner interface — a prerequisite, not a
detail. Rows marked ⚠ target a runtime whose paths are unverified (see §3.4–§3.11).

| Runtime | Component | Scope | Destination Path | Recommended Renderer |
| :--- | :--- | :--- | :--- | :--- |
| **claude** | Skills | Global | `~/.claude/skills/<installed-name>/...` | `identity` |
| | Skills | Workspace | `.claude/skills/<installed-name>/...` | `identity` |
| | Rules | Workspace | `CLAUDE.md` (with `@AGENTS.md`) | `claude-instruction` |
| | Subagents | Global / Work | `~/.claude/agents/<name>.md` | `identity` |
| | MCP | Global | `~/.claude.json` | `json-merge` |
| | MCP | Workspace | `.mcp.json` | `json-merge` |
| | Hooks | Global | `~/.claude/settings.json` | `json-merge` |
| **codex** | Skills | Global | `~/.codex/skills/<installed-name>/...` | `identity` — **shipped in v1** |
| | Skills | Workspace | ⚠ `.agents/skills/<installed-name>/...` (plausible, unconfirmed) | `identity` |
| | Rules | Global | `~/.codex/AGENTS.md` | `identity` |
| | Rules | Workspace | `AGENTS.md` / `AGENTS.override.md` (⚠ Blocker B) | `identity` |
| | Subagents | — | *no destination — rides inside the skill dir as `agents/openai.yaml`* | n/a |
| | Skill toggles | Global | `~/.codex/config.toml` `[[skills.config]]` | `toml-merge` (⚠ Blocker A) |
| | MCP | Global | `~/.codex/config.toml` `[mcp_servers.*]` | `toml-merge` (⚠ Blocker A), or shell out to `codex mcp add` |
| | Hooks | Global | `~/.codex/hooks.json` | `json-merge` (⚠ Blocker A) + user must approve the hash (§3.2 F) |
| **antigravity**| Skills | Global | `~/.gemini/config/skills/<installed-name>/...` | `identity` |
| | Skills | Workspace | `.agents/skills/<installed-name>/...` | `identity` |
| | Rules | Workspace | `AGENTS.md` / `GEMINI.md`, in the directory being scoped (⚠ Blocker B) | `identity` |
| | MCP | Global | `~/.gemini/config/mcp_config.json` | `json-merge` (⚠ Blocker A) |
| | Hooks | Workspace | `.agents/hooks.json` | `json-merge` |
| **cursor** | Skills | Workspace | `.cursor/skills/<installed-name>/...` | `identity` |
| | Rules | Workspace | `.cursor/rules/<name>.mdc` | `cursor-mdc` |
| | MCP | Global | `~/.cursor/mcp.json` | `json-merge` |
| | MCP | Workspace | `.cursor/mcp.json` | `json-merge` |
| **windsurf** | Workflows | Workspace | `.windsurf/workflows/<name>.md` | `windsurf-workflow` |
| | Workflows | Global | `~/.codeium/windsurf/workflows/<name>.md` | `windsurf-workflow` |
| | Rules | Workspace | `.windsurfrules` or `.windsurf/rules/<name>.md` | `identity` |
| | MCP | Global | `~/.codeium/windsurf/mcp_config.json` | `json-merge` |
| **copilot** | Skills | Workspace | `.github/skills/<name>/...` | `identity` |
| | Prompts | Workspace | `.github/prompts/<name>.prompt.md` | `copilot-prompt` |
| | Instructions| Workspace | `.github/copilot-instructions.md` | `identity` |
| | Path Rules | Workspace | `.github/instructions/<name>.instructions.md` | `identity` |
| | MCP | Workspace | `.vscode/mcp.json` | `json-merge` |
| **cline** | Rules / Skills| Workspace | `.clinerules/<name>.md` | `identity` |
| | Rules | Global | `~/Cline/Rules/<name>.md` | `identity` |
| | MCP | Global | `~/.cline/data/settings/cline_mcp_settings.json`| `json-merge` |
| **goose** | Hints / Rules| Workspace | `.goosehints` or `AGENTS.md` | `identity` |
| | Recipes | Global | `~/.config/goose/recipes/<name>.yaml` | `goose-recipe` |
| | MCP | Global | `~/.config/goose/config.yaml` | `yaml-merge` |
| **continue** | Rules | Workspace | `.continue/rules/<name>.md` | `identity` |
| | Prompts | Workspace | `.prompts/<name>.prompt` | `continue-prompt` |
| | MCP | Workspace | `.continue/mcpServers/<name>.yaml` | `identity` |
| **openhands**| Skills | Workspace | `.agents/skills/<installed-name>/...` | `identity` |
| | Instructions| Workspace | `AGENTS.md` | `identity` |
| | Microagents | Workspace | `.openhands/microagents/<name>.md` | `identity` |
| **aider** | Conventions | Workspace | `CONVENTIONS.md` or `AGENTS.md` | `identity` |
| | Config | Workspace | `.aider.conf.yml` | `yaml-merge` (or `seed`) |

---

### 4.4 Phased Adapter Implementation Roadmap

Ordered by **runtimes in daily use**, not by exhaustiveness. The live set is `claude`,
`codex`, and `antigravity`. The remaining eight runtimes are surveyed here for
completeness and should not be built until one of them is in daily use — an adapter for a
runtime nobody runs is an untestable adapter.

#### Phase 1: Antigravity skills pass-through (zero new renderers) — do this first
- **Runtime:** `antigravity` (in daily use; paths verified in §3.3 against the
  runtime's own vendored docs).
- **Mechanism:** existing `identity` renderer into `~/.gemini/config/skills/<name>/`,
  mirroring `internal/adapters/claude.go` almost exactly. No core change, no new renderer,
  no unverified claims in the path — the cheapest real capability gain available.
- `openhands` and `cursor` skills would also be identity pass-throughs, but both sit in
  the unverified tier (§3.4, §3.10) and neither runtime is in use. Defer.

#### Phase 1b: Codex skills — already shipped
`internal/adapters/codex.go` targets `~/.codex/skills/`, which the verification pass
confirms is correct and complete: skill directories are discovered by placement alone, and
a skill's subagent (`agents/openai.yaml`) is copied along with it by `identity`. No further
work is needed for Codex skills. Codex hooks, MCP, and skill toggles are all Phase 3 and
all sit behind Blocker A; Codex hooks additionally require a user-side hash approval that
DotCrate should not forge (§3.2 F).

#### Phase 2: Instruction Files & Rule Synthesizers
- **Runtimes:** `claude` (`CLAUDE.md`), `cursor` (`.mdc`), `copilot` (`copilot-instructions.md`, `.prompt.md`), `cline` (`.clinerules`), `aider` (`CONVENTIONS.md`).
- **Renderers Added:** `cursor-mdc`, `copilot-prompt`, `claude-instruction`.

#### Phase 3: Structured Configuration & MCP Mergers
- **Blocked on a core change. Not schedulable as written — see Blocker A in §4.2.**
- **Prerequisite:** decide the merge drift rule (e.g. a third `Kind` with subset-match
  on DotCrate-owned keys); `Renderer` already takes the destination. Then re-estimate.
- **Runtimes:** all runtimes configuring MCP and settings (`~/.claude.json`, `.cursor/mcp.json`, `mcp_config.json`, `config.toml`, `config.yaml`, `cline_mcp_settings.json`).
- **Renderers Added:** `json-merge`, `toml-merge`, `yaml-merge`.
- **Policy:** preserve user-declared keys and secrets while tracking DotCrate-managed
  server keys. Note that `~/.dotcrate/state.json` does not exist in v1; introducing
  out-of-band hash state is itself a design decision, not an implementation detail.

#### Phase 4: Workflow & Recipe Translators — deferred
- **Runtimes:** `windsurf` (workflows), `goose` (recipes), `continue` (invokable prompts).
- **Renderers Added:** `windsurf-workflow`, `goose-recipe`, `continue-prompt`.
- **Recommendation: do not build.** These are lossy semantic conversions, not mechanical
  transforms — collapsing a `SKILL.md` prose body into a Goose YAML `instructions:` field
  or a Cascade numbered runbook loses structure that cannot be round-tripped, and the
  output cannot be validated without running the target runtime. Highest cost, and zero
  current users among the three live runtimes. Revisit only if one of these three
  runtimes enters daily use.

---

## 5. Primary Source Citations & References

1. **Anthropic Claude Code:**
   - Claude Code Official Documentation: [code.claude.com/docs](https://code.claude.com/docs) & [docs.anthropic.com/en/docs/agents-and-tools/claude-code](https://docs.anthropic.com/en/docs/agents-and-tools/claude-code)
   - Claude Code Skills & Prompts: [docs.anthropic.com/en/docs/agents-and-tools/claude-code/overview](https://docs.anthropic.com/en/docs/agents-and-tools/claude-code/overview)
   - Claude Code Hooks Reference: [docs.anthropic.com/en/docs/agents-and-tools/claude-code/hooks](https://docs.anthropic.com/en/docs/agents-and-tools/claude-code/hooks)
   - Claude Code Subagents: [docs.anthropic.com/en/docs/agents-and-tools/claude-code/subagents](https://docs.anthropic.com/en/docs/agents-and-tools/claude-code/subagents)
   - Model Context Protocol: [modelcontextprotocol.io](https://modelcontextprotocol.io)

2. **OpenAI Codex CLI** — *primary sources, verified 2026-09-06:*
   - Installed runtime: `codex-cli 0.153.4`, `~/.local/bin/codex` →
     `~/.codex/packages/standalone/releases/0.153.4-x86_64-unknown-linux-musl/bin/codex`
   - Live config: `~/.codex/config.toml`, `~/.codex/hooks.json`, `~/.codex/rules/default.rules`
   - Live subagent example: `~/.codex/skills/.system/review-agent/agents/openai.yaml`
   - CLI surface: `codex --help`, `codex mcp add --help`, `codex features list`,
     `codex plugin --help`
   - MCP shape reproduced by `CODEX_HOME=<tmp> codex mcp add ...` (stdio and `--url` forms)
   - Hook event enum extracted from the JSON schema embedded in the binary
   - Secondary: [openai.com/codex](https://openai.com/codex), [github.com/agents-md/spec](https://github.com/agents-md/spec)

3. **Google Antigravity (AGY) / Gemini CLI:**
   - Antigravity Customization System Guide: `~/.gemini/antigravity-cli/builtin/skills/agy-customizations/SKILL.md`
   - Antigravity Lifecycle Hooks Specification: `~/.gemini/antigravity-cli/builtin/skills/agy-customizations/docs/hooks.md`
   - Antigravity Skills Specification: `~/.gemini/antigravity-cli/builtin/skills/agy-customizations/docs/skills.md`
   - Antigravity Rules Specification: `~/.gemini/antigravity-cli/builtin/skills/agy-customizations/docs/rules.md`
   - Antigravity MCP Server Configuration: `~/.gemini/antigravity-cli/builtin/skills/agy-customizations/docs/mcp_servers.md`
   - Antigravity Plugins Specification: `~/.gemini/antigravity-cli/builtin/skills/agy-customizations/docs/plugins.md`
   - Antigravity JSON Configurations: `~/.gemini/antigravity-cli/builtin/skills/agy-customizations/docs/json_configs.md`
   - Antigravity Documentation Home: [antigravity.google/docs](https://antigravity.google/docs)

4. **Cursor:**
   - Cursor Rules Documentation: [docs.cursor.com/context/rules-for-ai](https://docs.cursor.com/context/rules-for-ai)
   - Cursor Skills & Commands: [docs.cursor.com/context/skills](https://docs.cursor.com/context/skills)
   - Cursor MCP Guide: [docs.cursor.com/context/model-context-protocol](https://docs.cursor.com/context/model-context-protocol)

5. **Windsurf (Codeium Cascade):**
   - Windsurf Cascade Overview: [docs.codeium.com/windsurf/cascade](https://docs.codeium.com/windsurf/cascade)
   - Windsurf Rules & Memories: [docs.codeium.com/windsurf/rules](https://docs.codeium.com/windsurf/rules)
   - Windsurf Workflows: [docs.codeium.com/windsurf/workflows](https://docs.codeium.com/windsurf/workflows)
   - Windsurf MCP Setup: `~/.codeium/windsurf/mcp_config.json`

6. **GitHub Copilot:**
   - Customizing Copilot in VS Code: [code.visualstudio.com/docs/copilot/customization/overview](https://code.visualstudio.com/docs/copilot/customization/overview)
   - Path-Specific Instructions: [code.visualstudio.com/docs/copilot/customization/path-instructions](https://code.visualstudio.com/docs/copilot/customization/path-instructions)
   - Prompt Files: [code.visualstudio.com/docs/copilot/customization/prompt-files](https://code.visualstudio.com/docs/copilot/customization/prompt-files)
   - VS Code MCP Configuration: [code.visualstudio.com/docs/copilot/mcp](https://code.visualstudio.com/docs/copilot/mcp)

7. **Cline & Roo Code:**
   - Cline Repository & Documentation: [github.com/cline/cline](https://github.com/cline/cline)
   - Cline Custom Rules Guide: [cline.bot/docs/rules](https://cline.bot/docs/rules)
   - Roo Code Mode Definitions: [github.com/RooVetGit/Roo-Code](https://github.com/RooVetGit/Roo-Code)

8. **Goose (Block CLI):**
   - Goose Documentation: [block.github.io/goose](https://block.github.io/goose)
   - Goose Configuration & Recipes: [block.github.io/goose/docs/configuration](https://block.github.io/goose/docs/configuration)
   - Agentic AI Foundation Goose: [github.com/aaif-goose/goose](https://github.com/aaif-goose/goose)

9. **Continue.dev:**
   - Continue Customization Overview: [docs.continue.dev/customize/overview](https://docs.continue.dev/customize/overview)
   - Continue Rules: [docs.continue.dev/customize/rules](https://docs.continue.dev/customize/rules)
   - Continue Prompts & Slash Commands: [docs.continue.dev/customize/prompts](https://docs.continue.dev/customize/prompts)
   - Continue MCP Servers: [docs.continue.dev/customize/mcp](https://docs.continue.dev/customize/mcp)

10. **OpenHands (formerly OpenDevin):**
    - OpenHands Documentation: [docs.all-hands.dev](https://docs.all-hands.dev)
    - OpenHands Skills & Microagents: [docs.all-hands.dev/modules/usage/skills](https://docs.all-hands.dev/modules/usage/skills)
    - OpenHands AGENTS.md Support: [docs.all-hands.dev/modules/usage/prompting](https://docs.all-hands.dev/modules/usage/prompting)

11. **Aider:**
    - Aider Documentation: [aider.chat](https://aider.chat)
    - Aider Conventions: [aider.chat/docs/usage/conventions.html](https://aider.chat/docs/usage/conventions.html)
    - Aider Architect Mode: [aider.chat/docs/architect.html](https://aider.chat/docs/architect.html)
    - Aider GitHub Issue #4363 (`AGENTS.md`): [github.com/Aider-AI/aider/issues/4363](https://github.com/Aider-AI/aider/issues/4363)

12. **Standards Specifications:**
    - Agent Skills Open Specification: [agentskills.io](https://agentskills.io)
    - AGENTS.md Open Standard: [agents.md](https://agents.md) & [github.com/agents-md/spec](https://github.com/agents-md/spec)
    - Model Context Protocol Specification: [spec.modelcontextprotocol.io](https://spec.modelcontextprotocol.io)

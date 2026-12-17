# Configuration setups of popular agentic coding tools: research report for Downhaul adapter development

Snapshot date: 2026-11-15. Tools covered: Claude Code, OpenAI Codex CLI, Cline, OpenCode, Pi, Google Antigravity, Hermes Agent, and DeepSeek Harness. I read "DSH" as DeepSeek Harness (`dsh`).

## How to read the citations

- Claims cite numbered references, e.g. **[R3]**. The list is at the end.
- **Primary** references (vendor docs, upstream repos) are unmarked.
- **[S]** marks a secondary (third-party) source. I use one only where I found no primary source, and every such claim is listed in section 6.

## Sub-questions

- **SQ1.** Which config primitives are shared across the runtimes, and are they portable?
- **SQ2.** What does each tool need (files, locations, formats, precedence)?
- **SQ3.** How do their capabilities compare?
- **SQ4.** What does this mean for Downhaul adapters?

---

## SQ1. Shared primitives

### Agent Skills (`SKILL.md`)

This is the one near-universal format. Each tool reads a skill folder containing `SKILL.md` with YAML `name` + `description`. Where each tool looks:

- **Claude Code:** `.claude/skills/<name>/SKILL.md` [R1].
- **Codex:** scans `.agents/skills` in every directory from cwd up to the repo root, plus `$HOME/.agents/skills` and `/etc/codex/skills` [R6].
- **Cline:** reads `.agents/skills` and `~/.agents/skills` in addition to its own dirs [R9].
- **OpenCode:** loads `.opencode/skills`, `.claude/skills` and `.agents/skills` while walking up to the worktree, plus `~/` equivalents [R13].
- **Pi:** user and project `skills/` dirs plus a `skills` settings array [R16, R17].
- **Antigravity:** `.agents/skills/<name>/SKILL.md` and `~/.gemini/config/skills/` [R19].
- **Hermes:** `~/.hermes/skills/`; external dirs such as a shared `~/.agents/skills` can be added [R24].
- **dsh:** discovery sources include `project-agents` and `user-agents` alongside its own `.dsh` roots [R28, R29].

### `AGENTS.md`

Read by:

- Codex [R5]
- Cline [R10]
- OpenCode [R12]
- Pi [R16]
- Antigravity [R19]
- Hermes [R23]
- Claude Code reads it alongside `CLAUDE.md` [R1]

The filename is shared, but the **merge semantics are not**:

- **Codex:** concatenates root→cwd, at most one file per directory; `AGENTS.override.md` wins; stops at `project_doc_max_bytes`, 32 KiB by default [R5].
- **Hermes:** loads only the first match among `.hermes.md` → `AGENTS.override.md` → `AGENTS.md` → `CLAUDE.md` → `.cursorrules` [R23].
- **Pi:** `AGENTS.override.md` replaces `AGENTS.md`/`CLAUDE.md` only in the same directory [R16].

### MCP

Every tool supports MCP, but the containers differ (SQ2). The tool naming `mcp__<server>__<tool>` is shared by Claude Code, Codex, OpenCode and Hermes [R26]. Claude hook matchers rely on it [R2].

### Hooks

There is no common standard:

- Claude Code and Codex have near-identical event and JSON models (`PreToolUse`; exit code 2 blocks) [R2, R7].
- Antigravity uses `hooks.json` [R19].
- The others use code plugins or their own formats (SQ2).

---

## SQ2. Configuration requirements per tool

### 2.1 Claude Code

**Project files [R1]**

- `CLAUDE.md` (or `.claude/CLAUDE.md`) and `CLAUDE.local.md`
- `.mcp.json` at the root
- `.claude/` containing:
  - `settings.json`, `settings.local.json`
  - `rules/*.md` (with `paths:`)
  - `skills/<name>/SKILL.md`
  - `commands/*.md` (legacy)
  - `agents/*.md`
  - `output-styles/`
  - `workflows/*.js`

**User files [R1]**

- `~/.claude/` with the same subfolders plus `keybindings.json` and `themes/`
- `~/.claude.json` holds personal MCP servers, trust and UI state
- `CLAUDE_CONFIG_DIR` relocates `~/.claude`

**Precedence [R1]**

- Array settings such as `permissions.allow` combine across scopes; scalars such as `model` use the most specific value.
- Managed settings take precedence over everything, apart from narrow exceptions.
- CLI flags override `settings.json` for the session.

**Hooks [R2]**

- **Where they can live:** user, project or local `settings.json`, managed policy, plugin `hooks/hooks.json`, and skill or subagent frontmatter.
- **Handler types:** `command`, `http`, `mcp_tool`, `prompt`, `agent`.
- **Input and blocking:** JSON on stdin; exit 2 blocks.
- **Placeholders:** `${CLAUDE_PROJECT_DIR}`, `${CLAUDE_PLUGIN_ROOT}`.
- Hook entries merge across settings levels.

**Skills [R1]**

- Frontmatter: `disable-model-invocation`, `user-invocable`, `argument-hint`.
- Body supports `$ARGUMENTS` and `` !`cmd` `` injection.

**Permissions:** `permissions.allow|deny` rules such as `Bash(npm test *)` [R1].

**Plugins:** bundle skills, agents, hooks and MCP servers via `plugin.json` + `marketplace.json` [R3].

### 2.2 Codex CLI

**Config files**

- `~/.codex/config.toml`; project `.codex/config.toml` loads only for trusted projects.
- Project config ignores `model_provider(s)`, `notify`, `profile(s)`, `otel` and other machine-local keys [R4].
- Profiles are files `$CODEX_HOME/<name>.config.toml`, with top-level keys only [R8].
- Root markers come from `project_root_markers` (default `.git`) [R8].

**Instructions [R5]**

- Global `AGENTS.override.md` or `AGENTS.md` (first non-empty).
- Then project root → cwd: `AGENTS.override.md`, `AGENTS.md`, then `project_doc_fallback_filenames`.
- Concatenated up to `project_doc_max_bytes` (32 KiB).

**Skills [R6]**

- Repo/user/admin/system locations as in SQ1; symlinks are followed.
- Optional `agents/openai.yaml`, e.g. `allow_implicit_invocation`.

**Hooks**

- `hooks.json` or inline `[hooks]`; both load if present in one layer [R8].
- Command and `mcp_tool` handlers run; prompt and agent handlers are parsed but skipped; non-managed hooks must be trusted [R7].

**MCP [R4]**

- `[mcp_servers.<id>]` with `command`/`args`/`env`/`cwd` or `url`.
- Other keys: `bearer_token_env_var`, `env_http_headers`, `enabled_tools`/`disabled_tools`, `startup_timeout_sec`, `tool_timeout_sec`.

**Subagents**

- The `[agents]` table with `agents.<name>.config_file` and `.description` [R4].
- Standalone `.codex/agents/*.toml` is documented only by a third party [S1].

**Permissions [R4]:** `approval_policy` (`on-request | never | granular`); `sandbox_mode` or `default_permissions` profiles.

**Plugins [R4]:** `marketplaces.<name>.source` pointing at `.agents/plugins/marketplace.json`.

### 2.3 Cline

**Locations [R9]**

- Global `~/.cline/`: `rules/`, `workflows/`, `hooks/`, `skills/`, `agents/`, `plugins/` (`.js`/`.ts`), `cron/`.
- Settings: `~/.cline/data/settings/{providers,global-settings,cline_mcp_settings}.json`.
- Project `.cline/` has the same subdirs.
- Also read:
  - legacy `.clinerules/` (and its `workflows/`, `skills/`, `hooks/`)
  - `AGENTS.md`
  - `.agents/skills`
  - `~/.agents/AGENTS.md`
  - `~/Documents/Cline/{Rules,Hooks,Plugins,Workflows}`
- Environment overrides: `CLINE_DIR`, `CLINE_DATA_DIR`, `CLINE_HOOKS_DIR`.

**Rules [R10]**

- Markdown; `.cursorrules` and `.windsurfrules` are auto-detected.
- Optional `paths:` globs.
- Invalid YAML fails open.
- Workspace rules win over global rules.

**MCP:** the `mcpServers` JSON shape with `disabled` and `autoApprove`; remote servers need `"type": "streamableHttp"`; the hook output contract is `{cancel, contextModification, errorMessage}`. These details come only from a third-party summary [S2].

### 2.4 OpenCode

**Config files**

- `opencode.json(c)`, deep-merged from remote `.well-known/opencode`, global `~/.config/opencode/`, `OPENCODE_CONFIG`, project, `.opencode` dirs, and managed `/etc/opencode` / macOS MDM (highest) [R12].
- Within a tree, `.opencode` configs override direct `opencode.json` files [R12].
- Org-wide restrictions go in a `policies` list [R12].

**Agents [R11]**

- Defined under `agents` in JSON or as markdown files.
- Fields: `mode` (primary/subagent), `system`, `model`, `steps`.
- `permissions` is an ordered `{action, resource, effect}` list where the last match wins.
- Legacy fields `permission`, `tools`, `prompt`, `maxSteps` must not be used in V2.

**Commands [R14]:** `.opencode/commands/*.md` or `commands` in JSON; `$ARGUMENTS`, `agent`, `model`, `subagent: true`.

**Skills [R13]**

- IDs are path-derived.
- Extra sources via the `skills` array: paths or HTTP catalogs with `index.json`.
- Gated by the `skill` permission.

**MCP (current docs) [R15]**

- `mcp.servers.<name>` with `{"type": "local", "command": [...]}` or `{"type": "remote", "url": ...}`.
- Use `disabled`, not `enabled`.
- A project-level server with the same name replaces the whole object.
- Older docs use `mcp.<name>` with `enabled` (see section 5).

### 2.5 Pi (earendil-works/pi, formerly badlogic/pi-mono)

**Locations [R16]**

- User agent dir `~/.pi/agent` (`PI_CODING_AGENT_DIR`).
- Project `.pi/`, loaded only after trust (except `sessionDir`).
- User side: `settings.json`, `AGENTS.md`, `SYSTEM.md`, `APPEND_SYSTEM.md`, `extensions/`, `skills/`, `prompts/`, `themes/`.
- Project side: the same plus a project MCP file.
- Context files load from the agent dir, cwd and parents.

**Settings [R17]**

- Resource arrays `packages`, `extensions`, `skills`, `prompts`, `themes`, with `!glob`, `+path`, `-path`.
- `enableSkillCommands` registers skills as `/skill:name`.
- `defaultTools` uses `+name`/`-name`.
- Built-in extensions `builtin:mcp`, `builtin:codemode`, `builtin:tool-search`.
- `defaultProjectTrust` can only be set in agent-dir settings.

**Design stance [R18]**

- Sub-agents and plan mode are not built in; they come from extensions or Pi packages.
- MCP is built in.
- Pi "will customize itself on the fly": it can be asked to modify its own commands, tools and workflows.

**Extension API:** `pi.on("tool_call")`, `pi.registerTool`, `pi.registerCommand` [R20].

### 2.6 Google Antigravity (App, IDE, CLI `agy`, SDK)

**Locations and layout [R19]**

- Workspace: `.agents/` (also `.agent/`, `_agents/`, `_agent/`) plus `AGENTS.md`/`GEMINI.md`, read at each level up to the repo root and not below.
- Personal: `~/.gemini/config/` plus `~/.gemini/AGENTS.md|GEMINI.md`.
- Inside either:
  - `rules/*.md` (`trigger` frontmatter)
  - `skills/<name>/SKILL.md`
  - `agents/<name>.md` or `agents/<name>/agent.md`
  - `plugins/<dir>/`
  - `hooks.json`
  - `mcp_config.json`

**Scanning [R19]**

- One level deep.
- Discovery manifests `skills.json`, `rules.json`, `agents.json`, `plugins.json` (`entries`, `inherits`, `exclude`, `include_only`; no wildcards).
- The CLI also reads `~/.gemini/antigravity-cli/skills/` and `~/.gemini/skills/`, and these take top priority.

**MCP [R21]**

- `mcpServers` with `command`/`args`/`env`/`cwd`, or `serverUrl` (Streamable HTTP only; `httpUrl` and SSE unsupported).
- Other keys: `headers`, `authProviderType`, `oauth`, `disabled`, `enabledTools`, `disabledTools`, `tools.<t>.eager`, `timeoutSeconds`.

**Permissions [R22]**

- `action(target)` rules (`command(...)`, `read_file`, `write_file`, `read_url`, `execute_url`, `mcp(server/*)`) in deny/ask/allow lists; Deny > Ask > Allow.
- The CLI stores them in `~/.gemini/antigravity-cli/settings.json` under `permissions`.
- Presets: Request Review / Default / Auto / Turbo.

**Workflows [R27]**

- Officially "deprecated"; current workflows "keep working for now".
- Legacy paths: `.agents/workflows/<name>.md`, `~/.gemini/config/global_workflows/`.
- Skills win on name clashes; `/migrate-workflows` (App ≥ 2.12) converts them.
- A blog states a hard cutoff date (see section 5).

### 2.7 Hermes Agent (Nous Research)

**Home directory**

- `~/.hermes` (`HERMES_HOME`), with profiles under `profiles/<name>/` [R25].
- Files: `config.yaml`, `.env` (UPPER_SNAKE keys go there through `hermes config set`) [R25], global `SOUL.md` [R23], `skills/`, `skill-bundles/*.yaml` [R24].

**Project context [R23]**

- First match only (see SQ1).
- Subdirectory files are injected progressively.
- Prompt-injection scan.

**Skills**

- agentskills.io-compatible; `skills.external_dirs` [R24].
- Skills declare `required_environment_variables` and `skills.config` [R30].
- The agent can create, update and delete its own skills via `skill_manage` [R24].

**MCP:** `mcp_servers:` in config.yaml [R31]; OAuth tokens in `~/.hermes/mcp-tokens/` [R26].

**Import:** `hermes import-agent claude-code|codex|cursor` migrates settings and skills [R32].

**Not verified from primary sources:** Hermes' permission/approval model and subagent delegation config.

### 2.8 DeepSeek Harness (dsh)

**Architecture**

- Everything is a Cordis plugin. A running dsh is a plugin tree composed in this order: the profile's ordered bundles → its `cordis.patch.yml` → the home patch → `--patch` overlays [R33].
- Patches target rows by `id` [R33].
- A profile directory holds `package.json` (bundles list) and `cordis.patch.yml` [R34].
- `--dump-config` shows the composed tree without booting [R34].
- Credentials resolve from env, `$DSH_HOME/.credentials.yaml`, `.env` [R35].
- Permission mode is driven by `DSH_PERMISSION_MODE` (default `workspace-write`) in the base bundle [R36].

**Skills**

- `<root>/<name>/SKILL.md` or `<root>/<name>.md`, one level deep, watched live [R28].
- Project root is the nearest `.git` ancestor [R28].
- Sources: `project-dsh`, `project-agents`, `custom`, `user-dsh`, `user-agents`, `bundled` [R29].
- Catalog descriptions are capped at 500 chars by default [R29].
- The numeric ranks (100…600; smaller wins) and the paths `.dsh/skills`, `.agents/skills`, `~/.dsh/skills` come from a third-party tutorial consistent with R29 [S3].

**Subagents:** plugins `@deepseek-ai/dsh-subagent-codex|claude-code` delegate to the external CLIs [R35].

**Unverified (secondary only)**

- MCP as a `@deepseek-ai/dsh-mcp-client` plugin row with `serverName` [S4].
- Reading AGENTS.md/CLAUDE.md, and hook bridges [S5].

**Stability:** developer preview with "compatibility-breaking changes" [R37].

---

## SQ3. Capability comparison

Each cell carries its reference. "n/v" means I could not verify it from any source; treat it as unknown, not absent.

| Component | Claude Code | Codex | Cline | OpenCode | Pi | Antigravity | Hermes | dsh |
|---|---|---|---|---|---|---|---|---|
| Always-on instructions | CLAUDE.md + AGENTS.md [R1] | AGENTS(.override).md [R5] | rules dirs, AGENTS.md [R9,R10] | AGENTS.md [R12] | AGENTS.md/CLAUDE.md, SYSTEM.md [R16] | AGENTS.md, GEMINI.md, rules/ [R19] | first-match file + SOUL.md [R23] | AGENTS.md/CLAUDE.md [S5] |
| Path-scoped rules | `paths:` [R1] | nested AGENTS.md [R5] | `paths:` [R10] | n/v | n/v | `trigger` [R19] | progressive subdir [R23] | n/v |
| Skills | yes [R1] | yes [R6] | yes [R9] | yes + HTTP catalogs [R13] | yes [R17] | yes [R19] | yes, self-editing [R24] | yes, ranked [R28,R29] |
| User slash commands | skills/commands [R1] | `$skill` [R6] | workflows [R9] | commands [R14] | prompt templates [R16] | skills [R27] | skills, bundles [R24] | `/name` [R29] |
| Subagents | `agents/*.md` [R1] | `[agents]` [R4] | `agents/` [R9] | md/JSON agents [R11] | extension only [R18] | `agents/<name>.md` [R19] | n/v | subagent plugins [R35] |
| Declarative hooks | 5 handler types [R2] | command, mcp_tool [R7] | `hooks/` dirs [R9] | n/v (plugins) | extensions, not declarative [R20] | `hooks.json` [R19] | n/v | n/v (bridges [S5]) |
| MCP location/format | `.mcp.json`, `~/.claude.json` [R1] | TOML `[mcp_servers]` [R4] | `cline_mcp_settings.json` [R9] | `mcp.servers` [R15] | `builtin:mcp` + project file [R16,R17] | `mcp_config.json` [R21] | `mcp_servers` YAML [R31] | plugin row [S4] |
| Permission model | allow/deny rules [R1] | approval + sandbox [R4] | n/v | ordered rules + policies [R11,R12] | none built-in [R18] | `action(target)` lists [R22] | n/v | `DSH_PERMISSION_MODE` [R36] |
| Bundle unit | plugin + marketplace [R3] | plugin marketplaces [R4] | `plugins/` .js/.ts [R9] | plugins [R12] | Pi packages [R17] | plugins/ [R19] | n/v | profile bundles [R34] |
| Project-trust gate | yes [R2] | yes [R4] | n/v | n/v | yes [R16] | n/v | injection scan [R23] | n/v |

---

## SQ4. Implications for Downhaul adapters

Each point follows from the cited SQ2 facts.

1. **Make skills the canonical component.**
   - Emit to `.agents/skills/` (read natively by Codex, Cline, OpenCode, Antigravity, dsh) and `.claude/skills/`.
   - Register for Pi (settings `skills`) and Hermes (`external_dirs`).
   - Enforce the strictest common shape:
     - one level deep (Antigravity [R19], dsh [R28])
     - kebab-case name equal to the folder (dsh [R29]; OpenCode path-derived IDs [R13])
     - description ≤ 500 chars (dsh [R29])
2. **Instructions.**
   - Generate a canonical `AGENTS.md`, plus `CLAUDE.md`/`GEMINI.md` where needed.
   - Warn above 32 KiB (Codex [R5]).
   - Never rely on stacking in Hermes, which uses first-match [R23].
3. **MCP needs a serializer per target:**

   | Target | Format |
   |---|---|
   | Claude | JSON [R1] |
   | Cline | JSON with `type` [S2] |
   | Antigravity | JSON with `serverUrl` [R21] |
   | Codex | TOML [R4] |
   | OpenCode | `mcp.servers` with command arrays [R15] |
   | Hermes | YAML [R31] |
   | dsh | Cordis row [S4] |

4. **Hooks.**
   - Translate between Claude and Codex [R2, R7].
   - Antigravity `hooks.json` [R19] and Cline hook dirs [R9] need dedicated adapters.
   - For OpenCode, Pi and Hermes, either generate a plugin/extension shim or report "unsupported".
5. **Subagents.**
   - Markdown frontmatter for Claude, OpenCode, Antigravity; TOML for Codex.
   - Pi has no native target [R18].
   - Tool-name vocabularies differ, so a mapping table is needed.
6. **Reference instead of copying where supported:**
   - Antigravity manifests [R19]
   - OpenCode `skills` array [R13]
   - Pi resource arrays [R17]
   - dsh custom roots [R28]
   - Hermes `external_dirs` [R24]
   - Codex symlinks [R6]
7. **Verify after install, because trust gates exist** (Claude [R2], Codex [R4], Pi [R16]):
   - Codex: instruction listing via `codex ... "List the instruction sources you loaded."` [R5]
   - Antigravity: `/skills` [R19]
   - dsh: `--dump-config` [R34]
8. **Detect drift.**
   - Hermes edits its own skills [R24]; Pi customizes itself [R18].
   - Store hashes and refuse silent overwrites.
9. **Ownership boundaries.**
   - Prefer owned files or directories.
   - Edit shared monoliths (`~/.claude.json`, Codex `config.toml`, Hermes `config.yaml`) only via vendor CLIs or marked sections.
   - Note that OpenCode replaces whole same-name MCP server objects across layers [R15].

---

## 5. Source conflicts and how I resolved them

1. **Antigravity workflow retirement.**
   - A blog says workflows "stop working on October 19, 2026" [S6].
   - Google's migration page says workflows are deprecated but "keep working for now" [R27].
   - I trust the official page, but adapters should still target skills.
2. **Pi MCP support.**
   - An older README fork says "No MCP" [S7].
   - Current official settings docs and pi.dev say MCP is built in [R17, R18].
   - I follow the official docs.
3. **OpenCode schema generations.**
   - Current docs: `agents`/`permissions` lists and `mcp.servers.<name>` + `disabled` [R11, R15].
   - Older docs: `agent`/`tools` and `mcp.<name>` + `enabled` [S8].
   - I target the current schema and flag legacy support as unverified.
4. **Antigravity file locations.**
   - A setup guide lists `~/.gemini/antigravity/mcp_config.json` and `.agent/` [S9].
   - Official docs say `~/.gemini/config/mcp_config.json` and `.agents/` [R19, R21].
   - I follow the official docs; `.agent/` remains recognized [R19].
5. **Hermes context order.**
   - A community mirror omits `AGENTS.override.md` [S10].
   - The official page includes it [R23].
   - I follow the official page.

## 6. Confidence and gaps

**High confidence (primary docs read in full):**

- Claude Code layout and hooks [R1, R2]
- Codex config, AGENTS.md, skills, hooks [R4–R8]
- Cline locations and rules [R9, R10]
- Antigravity discovery, MCP, permissions, workflows [R19, R21, R22, R27]
- Pi settings [R17]
- dsh architecture and skills [R28, R29, R33, R34]

**Medium confidence:**

- OpenCode, because doc generations conflict (conflict 3).
- Hermes: official pages seen through search excerpts, not read in full [R23–R26, R31].
- Pi's project MCP filename is not named in the excerpt I saw [R16].

**Low, resting on secondary sources only:**

- Codex standalone agent TOML dir [S1]
- Cline MCP `type` field and hook output format [S2]
- dsh numeric skill ranks [S3], MCP row schema [S4], AGENTS.md reading and hook bridges [S5]

**Unknown (n/v in the table):**

- Hermes permissions and subagents
- Cline permission model
- OpenCode hooks and path rules
- Antigravity `hooks.json` schema
- dsh path rules

**Conflicts that affect confidence:** the five in section 5. The Antigravity workflow date and the OpenCode MCP schema are the ones most likely to break an adapter.

**Not covered:** Cursor, Gemini CLI (now part of Antigravity), Aider, Goose, Copilot CLI, Kimi.

**Volatility:** paths changed during 2026 for Codex profiles, Antigravity workflows, Cline `.cline/`, OpenCode V2, and dsh's plugin format. Pin tool versions in adapter tests.

---

## References

**Primary**

- R1 Claude Code — Explore the .claude directory: https://code.claude.com/docs/en/claude-directory.md
- R2 Claude Code — Hooks reference: https://code.claude.com/docs/en/hooks
- R3 Claude Code — docs index (plugins, marketplaces): https://code.claude.com/docs/llms.txt
- R4 Codex — Configuration Reference: https://learn.chatgpt.com/docs/config-file/config-reference
- R5 Codex — Custom instructions with AGENTS.md: https://learn.chatgpt.com/docs/agent-configuration/agents-md
- R6 Codex — Build skills: https://learn.chatgpt.com/docs/build-skills.md
- R7 Codex — Hooks: https://learn.chatgpt.com/docs/hooks
- R8 Codex — Advanced Configuration: https://developers.openai.com/codex/config-advanced
- R9 Cline — Config: https://docs.cline.bot/getting-started/config.md
- R10 Cline — Rules: https://docs.cline.bot/customization/cline-rules
- R11 OpenCode — Agents: https://opencode.ai/docs/agents/
- R12 OpenCode — Config: https://opencode.ai/docs/config/
- R13 OpenCode — Skills: https://opencode.ai/docs/skills/ (paths also in https://open-code.ai/en/docs/skills)
- R14 OpenCode — Commands: https://opencode.ai/docs/commands/
- R15 OpenCode — MCP servers: https://opencode.ai/docs/mcp-servers/
- R16 Pi — configuration.md: https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/configuration.md and https://pi.dev/docs/latest/configuration
- R17 Pi — settings.md: https://github.com/badlogic/pi-mono/blob/main/packages/coding-agent/docs/settings.md?plain=1
- R18 Pi — pi.dev homepage: https://pi.dev/
- R19 Antigravity — Customization discovery: https://antigravity.google/docs/customization-discovery/
- R20 Pi — example extensions: https://github.com/badlogic/pi-mono/tree/main/packages/coding-agent/examples/extensions/
- R21 Antigravity — MCP: https://antigravity.google/docs/mcp/
- R22 Antigravity — Permissions: https://antigravity.google/docs/permissions/
- R23 Hermes — Context Files: https://hermes-agent.nousresearch.com/docs/user-guide/features/context-files
- R24 Hermes — Skills System: https://hermes-agent.nousresearch.com/docs/user-guide/features/skills
- R25 Hermes — configuration.md (repo): https://github.com/NousResearch/hermes-agent/blob/main/website/docs/user-guide/configuration.md
- R26 Hermes — MCP Config Reference: https://hermes-agent.nousresearch.com/docs/reference/mcp-config-reference
- R27 Antigravity — Workflows to skills migration: https://antigravity.google/docs/migration/workflows-to-skills/
- R28 dsh — skill-filesystem README: https://github.com/deepseek-ai/deepseek-harness/blob/master/packages/skill/skill-filesystem/README.md
- R29 dsh — Skills subsystem: https://github.com/deepseek-ai/deepseek-harness/blob/master/docs/subsystems/skills.md
- R30 Hermes — Creating Skills: https://hermes-agent.nousresearch.com/docs/developer-guide/creating-skills
- R31 Hermes — MCP: https://hermes-agent.nousresearch.com/docs/user-guide/features/mcp
- R32 Hermes — GitHub README: https://github.com/nousresearch/hermes-agent
- R33 dsh — architecture.md: https://github.com/deepseek-ai/deepseek-harness/blob/master/docs/architecture.md
- R34 dsh — CLI README: https://github.com/deepseek-ai/deepseek-harness/blob/master/apps/cli/README.md
- R35 dsh — CLI reference: https://github.com/deepseek-ai/deepseek-harness/blob/master/apps/cli/reference/README.md
- R36 dsh — base bundle cordis.patch.yml: https://github.com/deepseek-ai/deepseek-harness/blob/master/packages/bundle/base/cordis.patch.yml
- R37 dsh — README: https://github.com/deepseek-ai/deepseek-harness

**Secondary (used only where no primary source was found)**

- S1 Agentic Coding Weekly, Codex cheat sheet: https://www.agenticcodingweekly.com/p/codex-cli-cheat-sheet
- S2 clients.dev, Cline: https://clients.dev/clients/cline?tab=rules
- S3 dsh-plugin.org, skill directory ranks: https://dsh-plugin.org/tutorials/configure-skills-directories
- S4 Decodo, dsh web scraping (MCP row): https://decodo.com/blog/deepseek-harness-web-scraping
- S5 deepseekagent.io guide: https://deepseekagent.io/guides/deepseek-harness
- S6 iceberglakehouse, Antigravity rules/skills/workflows: https://iceberglakehouse.com/posts/2026-03-context-google-antigravity/
- S7 Pi README fork: https://github.com/fivewillow/badlogic-pi-mono/blob/main/packages/coding-agent/README.md
- S8 open-code.ai mirror (legacy OpenCode docs): https://open-code.ai/en/docs/mcp-servers
- S9 built-not-hired Antigravity guide: https://built-not-hired.com/guides/antigravity-setup-guide/
- S10 hermesagent.org.cn mirror: https://hermesagent.org.cn/en/docs/user-guide/features/context-files

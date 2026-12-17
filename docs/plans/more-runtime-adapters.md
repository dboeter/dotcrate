# More runtime adapters

> **Status:** proposed, 2026-11-19. The adapters for OpenCode and Pi,
> agy's instructions, hooks and agent definitions, and Codex's and
> OpenCode's agent definitions are built (`docs/architecture/planning.md`). This holds what is not. Sources: the
> clients.dev client pages and a 2026-11-15 survey of vendor docs.
> Vocabulary per `GLOSSARY.md`.

## Later

| Runtime | What blocks it |
| --- | --- |
| Cline | Skills (`~/.cline/skills`) and rules (`~/.cline/rules/`) are clear. The hook format is not: clients.dev describes one executable per event, Cline's docs index points hooks to SDK plugins. No agent definition files. |
| Hermes | Skills only (`~/.hermes/skills`). Hermes edits its own skills, so every install would report drift. |
| Cursor | `~/.cursor/hooks.json` is a JSON registration that fits ADR 0011; not in daily use. Also reads `~/.claude/skills`. |
| Droid | `~/.factory/hooks.json` fits ADR 0011, `~/.factory/AGENTS.md` and `~/.factory/skills` are stated; not in daily use. |

## Skip

| Runtime | Reason |
| --- | --- |
| Gemini CLI | Deprecated; agy replaces it. Its skills dir is shared with agy. |
| Amp | Already reads `~/.claude/skills` and `~/.agents/skills`; hooks are TypeScript plugins. |
| dsh | Developer preview with breaking changes. |
| generic `~/.agents/skills` | Covers many skills-only runtimes at once, but other tools place their own skills there, and on some machines another installer links the whole directory, which core refuses (ADR 0010). |
| clients.dev long tail | Skill paths only, weakly sourced, past the site's 90-day check. |

## Open points

- `CodexPlan` writes `~/.codex/skills`. Codex 0.170.0 loads both that
  and `~/.agents/skills` (checked with `codex debug prompt-input`,
  2026-12-06), but its docs name only `~/.agents/skills`, so
  `~/.codex/skills` may be dropped later. Moving needs a handover of
  every placed skill and a check that `~/.agents/skills` is no
  symlink, which core refuses.
- agy, Codex and OpenCode agent definitions are translations (ADR 0011
  rejected one for hooks). If it proves lossy, replace it with per-runtime frontmatter
  blocks in the agent definition, as hooks have.

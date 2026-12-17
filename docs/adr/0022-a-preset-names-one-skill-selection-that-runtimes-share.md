---
status: accepted
---

# A preset names one skill selection that runtimes share

Two runtimes in a real config often carry the same `skills:` value, and a
change must then be made twice. [ADR 0002](0002-skill-router.md) decided
that `install.yml` gets named presets. This ADR fixes what they mean.

The design follows the first migrated configuration. It repeats one value:
"all skills, minus four" on two runtimes, word for word. A third runtime
has its own long literal list, which equals neither. No runtime has
"the shared selection, plus or minus one skill". Agent definitions and
hooks repeat nothing that a preset would shorten.

## Decision

A **preset** is a skill include list with a name. A runtime uses it with
the scalar `preset:<name>` in place of its own list.

```yaml
presets:
  everyday:
    all: true
    exclude: [draft-notes]
  lean: [tdd, code-review]
runtimes:
  claude:
    skills: preset:everyday
  codex:
    skills: preset:everyday
  pi:
    skills: preset:lean
```

Loading `install.yml` replaces the reference with the preset's list and
remembers the name. Everything after that (plan, checks, approvals,
status, prune) sees an ordinary include list, so a preset and the same
list written out give the same result. The name serves explanations and
manifest writes only. It is not part of a plan record.

### Decision table

"Fails" means that `install.yml` does not load, so every verb that reads
it stops before it changes anything.

| Case | Example | Result |
| --- | --- | --- |
| Explicit list | `skills: [a, b]` | Unchanged. No preset is involved |
| `all`, with or without `exclude` | `skills: {all: true, exclude: [a]}` | Unchanged |
| Preset with a list | `lean: [a, b]` | Same as the list, in the same order |
| Preset with `all` | `everyday: {all: true, exclude: [a]}` | Same as that value. A new skill joins every runtime that uses the preset, as with `all` |
| Empty preset | `none: []` | Selects nothing, as `skills: []` does |
| Preset without a value | `none:` | Fails. Write `[]` to select nothing |
| No or empty `presets:` key | `presets:` | No presets. Not an error by itself |
| Missing preset | `skills: preset:typo` | Fails, names the runtime and lists the defined presets |
| Preset defined twice | two `lean:` keys | Fails, as any repeated YAML key does |
| Two presets with the same content | | Allowed. They are separate, and an edit changes one |
| Skill named twice in a preset | `lean: [a, a]` | Fails the plan, as the same explicit list does |
| Unknown skill in a preset | `lean: [ghost]` | Fails the plan of each runtime that uses it, as the same explicit list does. The message names the preset |
| Preset no runtime uses | | Its form is checked, and its names are not. It selects nothing. **Runtimes** in `dotcrate-ui` shows a name it gets wrong |
| Preset in a preset | `a: preset:b`, `a: [preset:b]` | Fails. Presets do not compose |
| Preset inside a list | `skills: [preset:lean, c]` | Fails the plan as an unknown skill. The message says that a preset stands alone |
| Exclusion on top of a preset | `skills: {preset: lean, exclude: [a]}` | Fails. Put `exclude` in the preset, or give the runtime its own list |
| Preset for another type | `agents: preset:lean` | Fails. A preset holds skills |
| Override | `overrides: {src/tdd: src-tdd}` | A preset holds installed names, after overrides, as every list does |
| Rename for one runtime | | Does not exist. An override applies to every runtime, so a preset means the same in each. A rename in an interface updates the preset once |
| Two skills with one installed name | | The collision gate refuses it, as without presets |
| Preset named like a skill | `tdd: [tdd]` | Allowed. `preset:` keeps the names apart |
| Preset name | `my preset` | Fails. A name has letters, digits, `.`, `_` and `-`, and starts with a letter, digit or `_` |

### Edits

A runtime's selection is either its own list or a reference. The facade
never turns one into the other by itself:

- An edit of one runtime's list is refused while the runtime uses a
  preset. The operator first chooses: change the preset, which names every
  runtime it affects, or give this runtime its own list.
- Giving a runtime its own list copies the preset's value into it. The plan
  does not change until the next edit.
- Every other edit keeps references and the `presets:` block as written.

### Boundary with machine overrides

[ADR 0018](0018-machine-specific-overrides-stay-out-until-a-configuration-needs-one.md)
still holds. A preset is shared between runtimes, not between machines. It
lives in `install.yml` and means the same on every machine. No preset is
read from outside the config, and no host name or environment variable
chooses one. A machine that needs another selection still uses its own
config directory.

## Considered options

- **Composition (`[preset:core, frontend-tool]`, or a preset of presets).**
  It needs rules for order, duplicates, and `exclude` against `all`. The
  real config has no case for it. The two forms above fail today, so they
  can get a meaning later without changing any config that works.
- **`exclude` beside a reference.** The same objection: it makes a second
  place where a selection is decided. A runtime that differs has its own
  list or its own preset.
- **YAML anchors.** They already work and keep working. But a saved edit
  writes each alias out, so an anchor does not survive an interface, and
  nothing can say which runtimes share it.
- **Presets for agent definitions and hooks.** Nothing repeats there yet,
  and one name for three types would need a type in each preset.
- **The preset name in the plan record.** It would make two plans differ
  that do the same.

## Consequences

- An older binary, `rig` included, ignores the `presets:` key and refuses
  `skills: preset:<name>` as an unknown value before it changes anything.
  A config without a reference stays readable for it
  ([upgrade](../plans/dotcrate-upgrade.md#presets-and-an-old-rig)).
- Changing a preset can remove skills from several runtimes at once. The
  dry run and the install preview show every removal before install.
- The small resident set that the skill router needed
  ([design](../plans/skill-router-design.md#presets), dropped later) is a
  preset with a literal list.

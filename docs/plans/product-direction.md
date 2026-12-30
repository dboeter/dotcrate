# DotCrate product direction

[ADR 0019](../adr/0019-dotcrate-and-dotagents.md) records the names.

Planned 2026-12-12. The time ranges below are estimates.
The migration and browser work can proceed independently. Release
publication depends on both. Later experiments can start as soon as
their inputs are available.

DotCrate should help people maintain a growing collection of coding
runtime configuration. Someone who returns after a month should be able
to see what they have, where it came from, what changed, and what an
install would do. They should be able to reproduce the setup on another
machine from plain files they control.

Start with the maintainer's daily setup. Use the migration from Dotagents
to find the hard parts, then make the same workflow easy for a newcomer.
Keep three decisions separate as the product grows. The user approves
specific component contents, chooses when to advance a source, and
chooses when to install. Installing never advances a pin.

General machine provisioning, one feature language for all runtimes,
automatic sync from a runtime back to the config, and a fleet service are
outside this direction.

## Next 2–4 weeks — Prove the daily workflow

### Complete the Dotagents migration

Done. DotCrate installs the maintainer's skills, agent definitions, hooks,
instructions and settings, and the Dotagents installer is retired. A small
script there links what has no component type, such as the status line and themes. `dboeter/dotagents` is the personal DotCrate
configuration repository. The manual steps and ownership conflicts of the
migration are [import scenarios](../../internal/app/testdata/import/README.md)
for the import of an existing setup.

### Finish component review and installation in dotcrate-ui

Use the [component-first design and acceptance cases](component-first-ui.md)
to finish the work underway. A user should see what they have, where it
is installed, what changed, what needs attention, and what installation
will change on disk.

Test the case where two components from one source serve several runtimes.
Each changed component needs one review. The source moves only after
the required reviews. Discarding a proposed update leaves the current
config usable. The install preview shows all affected destinations, even
when the user filtered the component list to one runtime.

### Publish a first release

Use `dboeter/dotcrate` for the tool and DotCrate for both the terminal
and browser interfaces. Keep the onboarding example separate from Dotagents.

Ship versioned binaries for supported platforms, a short installation
path, and upgrade and recovery instructions. Maintain a small example
config in a separate repository. Walk through borrowing a real skill,
reviewing it, previewing the install, and removing it again.

Ask a newcomer with two supported runtimes to try the walkthrough.
Aim for a first borrowed skill installed in both within five minutes.
Check that they can explain what will change before they apply it.

## Months 1–3 — Maintain a growing collection

### Import an existing setup

Start with a read-only inventory of runtime files. Group identical
components, flag same-name components with different contents, and
identify symlinks or paths another installer owns. Let users choose
what to bring into the config and preview the ownership transfer.
Rehearse the conflicts recorded during the Dotagents migration. A user should be able to
import one component and leave everything else in place.

Built as `dotcrate import`. The guide says
[how to use it](../guide.md#importing-a-component), and
[ADR 0021](../adr/0021-import-copies-into-the-config-and-needs-its-preview.md)
why the preview comes first. It covers skills, agent definitions and hook
components. It also reads the list of `npx skills`, and prints the commands that
get those skills [from their own repositories](../guide.md#coming-from-npx-skills).
Instruction files and settings still move by hand.

### Make the component library searchable

Search descriptions and file contents. Show origin, pinned revision,
destinations and naming conflicts alongside results.

Built. A [trial on the migrated library](../research/library-tags-trial.md)
kept local tags, because they find everything about a subject where the search
misses components ([ADR 0023](../adr/0023-tags-are-finding-aids-in-their-own-file.md)).
No person took part in it, and it names the test that could still overturn the
result. Dependency and maintenance indicators are not built: components do not
declare the data, and guesses from their text are not reliable.

### Make updates easy to revisit

Build on the component review so users can check all sources, see affected runtimes,
postpone a change, and later understand which revision they accepted
and why. Let them return to a previously approved revision and preview
its effects. Distinguish changing a source revision from restoring a
local [backup generation](../../GLOSSARY.md), which leaves drift.

Built: the guide describes [the history](../guide.md#source-history) and
[the way back](../guide.md#returning-to-an-earlier-revision), and
[ADR 0020](../adr/0020-source-history-is-a-machine-local-journal-that-authorizes-nothing.md) says why the history stays on one machine and approves nothing.

### Reuse selections across runtimes

Look for repeated lists in real configs. If several runtimes share a
core set of skills and only some need frontend tools, let users define
each collection once. Show the resulting selection and why each component
is included. Settle how exclusions and naming conflicts work before
choosing manifest syntax. Keep machine-specific overrides deferred under
[ADR 0018](../adr/0018-machine-specific-overrides-stay-out-until-a-configuration-needs-one.md).

Built as named presets:
[ADR 0022](../adr/0022-a-preset-names-one-skill-selection-that-runtimes-share.md).

## Months 3–12 — Explore portability and runtime behavior

Choose among these proposals based on the problems seen during migration,
onboarding and daily use.

### Diagnose runtime compatibility

Start with cases where installed files match the plan but the runtime
ignores them, such as a Codex instruction file shadowed by an override.
Report the cause and a concrete next step. Use runtime smoke tests to
verify behavior and distinguish an unavailable runtime from a failed
check. Explore compatibility reports before runtime upgrades.

Built, without the pre-upgrade report:
[what was observed and why](../research/runtime-compatibility.md#decision-no-pre-upgrade-report).

### Manage how many skills a runtime sees

Measure the context cost of the migrated skill collection. Compare
installing all skills with the [resident presets and generated
catalogs](skill-router-design.md) on representative tasks. Check both
context use and whether the runtime finds the right skill. Consider
project-specific selection or dynamic discovery only if the results
justify the added complexity.

Measured: installing all skills found the right skill more often, so the
[router was dropped](../research/skill-router-comparison.md). Presets stay.

### Share curated configurations

Try publishing a collection in a Git repository. A second user should
be able to select a subset, inspect its contents, pin it, and review
updates independently. Use that experiment to identify what the existing
vendoring workflow lacks before considering a registry.

## Where to focus effort

Keep the CLI suitable for automation, use the browser interface for
exploration and maintenance, and keep common terminal tasks quick in the
TUI. Each interface can serve its audience without duplicating every
interaction.

Prioritize the five existing runtimes before adding [more adapters](more-runtime-adapters.md).
Defer a native desktop app, hosted marketplace, cloud sync, fleet
management and AI recommendations. Keep updates explicit and preserve
runtime-specific behavior. Revisit these choices when a recurring user
problem gives a concrete reason to do so.

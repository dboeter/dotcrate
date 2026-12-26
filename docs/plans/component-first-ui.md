# Component-first review, update and install in dotcrate-ui

Proposed design, 2026-12-12. This covers the browser interface and the
facade changes needed to review an update before applying it. The CLI
and TUI keep their existing workflows.

Built, and changed since. [gui.md](../architecture/gui.md#frontend) describes
the page as it is. It differs from this design in three ways: destinations are
chosen in one table with a column per runtime, reviews are a queue of their
own with the files open, and one bar names the next step on every screen. The
facade design and the acceptance cases below still hold.

## Product decision

Open on **Components**. A person reviews a component once, updates the
config, then installs into the runtimes they choose. Show the unit of
work wherever the user has to make a decision.

| Decision | Scope | Where it appears |
| --- | --- | --- |
| Do I trust these files? | One vendored component at one digest | Component review |
| Which changes enter my config together? | One source at one commit | Update confirmation |
| Where should this component go? | Component selection per runtime | Component details |
| What will change on disk? | Complete install plan | Install preview grouped by runtime |

In the prototype, four runtimes select `go-profiling`. Only Claude Code
also selects `format-on-write`. Show **2 components need review**. Opening
the first review shows four destinations and one diff. Approving it
leaves one review. No runtime card carries a review count.

## Components home

Keep one searchable list for skills, agent definitions and hooks. Group
neither by runtime nor by source by default. Each row shows the component
name, type, origin, review or update state, and selected destinations.
Use the facade's component identity throughout. A runtime rename changes
the displayed destination name only.

Put work that blocks install first. The toolbar's review count opens
the same list filtered to **Needs review**. Preserve search, filters and
scroll position when returning from details. Offer filters for type,
origin, destination, pending updates and installation differences.
A destination filter narrows the list without changing the global count
or limiting the install plan.

Keep three facts independent. A component can be approved in the config,
have an update available and be missing from one runtime at the same time.

| Fact | Display and action |
| --- | --- |
| Current config | Show **Needs review** for a selected vendored digest without approval. **Review** opens its files. A refusal shows the reason and disables approval. Own components skip approval. |
| Available update | Show **Update available** with **Review update**. After review, show **Reviewed** until the source update is applied or discarded. |
| Destinations | Show selected runtimes and flag missing or changed files beside the affected destination. Show **Not selected** when none are selected. |

Count each selected, unapproved current component once, including refused
reviews. Keep candidate updates out of this count. An unselected component
can have findings, but cannot block install. Selecting it brings any
missing approval into the count after saving. Use the existing facade
priority for unsaved edits, invalid plans, check errors and review blockers.
Always provide a direct route from a blocker to the affected item.

## Review an update before applying it

1. **Check for updates** resolves the configured source ref and fetches
   the proposed revision into temporary storage. Report the last successful
   check, failures and unchanged sources separately. Checking leaves the
   active config, approval ledger and runtimes untouched.
2. **Review update** opens the component with its source, current and
   proposed commits, affected destinations, findings, files and digest.
   Compare against the last approved snapshot. Show every file if no
   approved base exists. Label the base explicitly. If the current config
   differs from that base, also offer the current-to-proposed diff.
3. **Mark reviewed** records consent for this exact candidate in the
   session. It writes nothing to the ledger. Offer **Review next** when
   other selected components in this source need review. Closing the
   detail view retains progress. **Discard update** drops the candidate
   and its decisions for the source.
4. **Update source** shows the old and new pins and every affected
   component, including unselected changes. Explain why they move
   together. Enable it when all selected candidate digests have approval
   or explicit review and the candidate passes required checks. Applying
   updates the config and records the reviewed approvals. It never
   installs. Return to Components with **Preview install** available when
   the plan is ready.
5. **Preview install** lets the user check the resulting changes before
   **Install** writes to runtimes.

The lock pins one commit per source. If two selected components change
together, reviewing one cannot update it independently. Let the user
defer the whole source and continue with other sources. A previously
approved digest needs no repeat approval. Show pin-only changes on
Sources. Never silently drop a missing component or change selection
to make an update succeed. Explain any unresolved selection and link
to its configuration.

For content already in the config through add, CLI update or a manual
change, **Review** uses the existing Vet and Approve path. Approval takes
effect immediately for that digest. Skip the update step. Both review
paths retain the [review safeguards](../architecture/gui.md), including
escaped text, refusal handling, file details and the action after the diff.

## Choose destinations and install

Component details list compatible runtimes with selection controls and
any installed name overrides. Explain unsupported types and distinguish
a missing runtime directory from an unsupported component. Reuse existing
selection rules, including exclusions, dependency checks and draft edits.
Save or discard edits before starting an update or install.

Selection persists in the manifest. The preview shows the **complete**
plan, including unrelated pending changes, removals, hook registrations,
instructions and settings. Group operations by runtime and allow file
inspection. Link back to selection when the destinations are wrong.
Changing the selection invalidates the preview. Require a fresh preview
if the plan changes before execution. Use the existing install checks
and recovery reporting. Refresh actual destination status after the run.
When nothing differs, show **Up to date**.

## Supporting views

- **Sources** owns adding and browsing repositories, refs, pins, checking
  for updates and discarding candidates. Link changed components back to
  their reviews. A bulk check never applies changes.
- **Runtimes** shows paths, selected components, installed state and
  drift. Keep runtime-specific instructions and settings here. Link
  affected files to the existing diff, backup, restore and adopt tools
  where supported. Pending approval alone cannot make files appear out
  of sync.
- Keep Files and run reports accessible. Route the existing Review link
  to the filtered component list. Avoid a second review queue.

## Facade and failure handling

The [current facade](../architecture/facade.md) updates a source before
Vet can inspect it. Add a candidate workflow behind the facade. Reuse
vendir, content checks, snapshots and the existing approval rules.
Adapters still plan and only core applies runtime changes.

- Bind an opaque candidate ID to the session, source, saved config
  revision, starting pin, proposed commit and component digests. Serve
  diffs from the staged files. Accept only server-issued review IDs.
  Clean up temporary files on discard, replacement and session end.
- Under the config lock, revalidate the saved inputs and reviewed bytes.
  Apply the exact reviewed commit even if the remote ref moved. Never
  resolve the ref again during apply. Reject stale inputs and prompt for
  a fresh check. Preserve all unrelated source pins and trees.
- Preserve the previous snapshot before sync. Verify the resulting
  digests before recording approvals. On a partial failure, reload the
  actual pin, files and ledger, report what changed and keep unapproved
  content blocked. Never mark the entire source approved or start install
  as recovery.
- A failed check or cancelled preview leaves the current config usable.
  A refused candidate blocks that source update only. Keep the existing
  job, revision, request protection and cancellation rules.

## Delivery and acceptance

First move review into Components using current config data. Keep the
existing fetch-first action explicitly labelled **Update then review**
during this phase. Introduce **Review update** only with staged candidates.
Do not simulate staging by updating the active config.

Verify these cases with facade and HTTP tests for state changes and
browser tests for navigation, counts and actions. The staged workflow is
built, so the page no longer has a fetch-first action.
[gui.md](../architecture/gui.md#frontend) maps each case to its tests.

1. The prototype example counts two reviews, then one, then zero.
   Filtering to Codex shows one row initially. Runtime cards show no
   approval badges and their drift state stays unchanged by approval.
2. Two components with the same display name from different sources
   remain distinct. A runtime rename creates no additional review.
3. Checking, reviewing and discarding leave the lock, active tree,
   ledger and runtime files unchanged. A pending candidate does not
   prevent installing the approved current config.
4. Two changed selected components share a source. The first review
   alone cannot advance the pin. After both reviews, one update moves
   only that source. No runtime changes until install.
5. A changed candidate file or stale config invalidates consent. A
   moving remote ref cannot substitute unseen bytes. A failed ledger
   write leaves any outstanding approvals visible.
6. Selecting a previously unselected, unapproved component blocks
   install after save. Deselecting its last destination clears that
   blocker and the preview shows any resulting removal.
7. A CLI update appears in the current review queue. Approving it
   requires no second fetch. An own component goes straight from
   selection to preview when all checks pass.

# TUI

## Summary

`internal/tui` is `dotcrate`'s terminal interface, built on Bubble Tea v2 and
lipgloss v2. `dotcrate tui` opens it, and so does bare `dotcrate` when both stdin
and stdout are terminals; otherwise bare `dotcrate` prints the list of commands and exits 2.
It runs against the config directory every verb resolves (ADR 0005).
The design it implements is [the TUI spec](../designs/tui-spec.md).

The TUI imports `internal/app`, plus `internal/textfmt`, the text
helpers it shares with the CLI, and nothing else below it. It declares the
part of `*app.Session` it calls as its own `tui.Facade` interface, so
tests drive it with an in-memory fake. Every read and every mutation
goes through the facade: the TUI never touches a manifest, a component
file, or a runtime directory itself. `cmd/dotcrate` does not wrap `tui` in a
repo lock as it does every other verb, because the facade takes the lock
per call. An idle TUI therefore holds no lock, and `dotcrate status` in
another terminal runs.

```mermaid
flowchart LR
  keys["key press"] --> update["Model.Update"]
  update -->|"edit, save, adopt, diff, file"| facade["app.Session"]
  update -->|"tea.Cmd"| run["Session.RunProgress(ctx, verb, progress)"]
  run -->|"progressMsg, via Send"| update
  run -->|"runDone"| update
  facade --> reload["Model.reload<br/>re-read every view"]
  reload --> view["Model.View"]
```

Five tabs, switched with `1` to `5`. The TUI opens on the Overview. `Tab` moves focus between panes,
and `j`/`k` move the cursor or scroll in the focused pane. From 120
columns up, master and detail sit side by side and `Enter` focuses the
detail; narrower, the master takes the full width and `Enter` opens the
detail full-width. `Esc` leaves it and returns focus to the list.

| Tab | Master | Detail | Facade calls |
| --- | --- | --- | --- |
| 1 Overview | the answer in one sentence; What goes where (per runtime and type, selected of available, files in sync or differing); Needs you, where `Enter` opens the place each item is done; last run; sources; checks per gate | none | the views every tab reads |
| 2 Components | component-by-runtime matrix for one type (`t` cycles skills, agent definitions and hooks), a "selected" row with each runtime's count (`m` selects the whole column; `p` picks a preset for the runtime's skills, or its own list), a "preset" row when a runtime uses one | what selects the component on each runtime, and the preview file | `Components`, `Runtimes`, `Presets`, `Toggle`, `SetExclude`, `SetList`, `TogglePreset`, `ToggleOwn`, `UsePreset`, `SetOverride`, `File` |
| 3 Status | verdicts grouped by owner, discrepancies first, OK folded | diff of installed against plan, or of a backup generation (`[` `]`) against installed | `Status`, `Diff`, `Backups`, `BackupDiff`, `Adopt`, `Restore` |
| 4 Plan & check | gate bar and findings, plan records with owner, kind, and text filters | a record's line, attribution, and diff, or a finding's file | `Findings`, `PlanError`, `Records`, `Diff`, `File` |
| 5 Sources | sources with refs and pins, overrides | the change report of the last update, or of an install that fetched, or a snapshot diff | `Sources`, `Overrides`, `SetRef`, `SetOverride`, `UpstreamDiff`, `UpdateSource`, `Browse`, `Add` |

The Overview needs no facade call of its own: Needs you is `app.NeedsOf` over the views every
tab reads, so the first one is what the CLI names as the next step. `Enter` on a Needs you item opens where it is
done: the save overlay for unsaved edits, the review overlay for components
waiting for approval, or the tab of the problem. From 140 columns its
panes sit side by side; narrower, they stack with Needs you first, and
`pgdn`/`pgup` scroll what does not fit.

Global keys: `w` save, `i` install (which fetches when `upstream/` is
out of sync), `X` uninstall, `U` update (every source's pin), `D` discard staged edits, `c` recheck, `V` review, `/` filter,
`?` keys, `q` quit. `?` lists every key for the current tab.

`space` on a runtime whose skills come from a preset
([planning.md](planning.md#presets)) opens an overlay that names the
runtimes of each choice (`presets.go`): `p` changes the preset, `o` gives
the runtime its own list and changes that, `esc` stages nothing. The
overlay wraps and never cuts a name; on a terminal too small to show all of
it, it says so and takes only `esc`. `m` is
refused there. `p` in the matrix asks for a preset's name, or an empty one
for an own list, and the footer says how many skills come and go. The edits
are staged, so Status lists each deselected file as `STALE` before the save,
and its detail says whether install removes it or leaves it.

`u` on a source in the Sources tab moves only that source's pin
(`UpdateSource`). With a staged ref it opens the save overlay first
("Save and update <source>?"), and the run after the save still moves
only that source's pin.

`A` on the Sources tab adds a source: it asks for a repository URL
(optionally followed by a ref), runs `Browse` in a `tea.Cmd` (`Cloning
and scanning…`, `ctrl+c` cancels), and opens the add overlay: the
candidates with a checkbox each, the highlighted one's preview beside
them, `space` to pick, `n` to rename the source (`dotcrate add --name`
sets the starting name), `y` to add. A flagged
candidate shows why and cannot be picked. `Add` then runs like a verb
and its change report, plus check's findings over the result, opens in
the run log and the Sources review pane.
`v` on a source browses it again at its pin: components already in
`upstream/` show `[v] … vendored in <source>` and cannot be picked, and
below the list `y adds:` says per pick whether it extends a source or
creates one. `dotcrate add <url>` or `dotcrate add <source>` on a terminal opens
the TUI straight into browsing.

A verb runs in a `tea.Cmd` through `RunProgress`. Each phase it reports
reaches the program as a message: a buffered queue hands it to the
program's `Send` from one goroutine, so the facade never waits with the
repo lock held (a line that finds the queue full is dropped), and the
run log lists the phases so far, with `▸` on the one that runs. Until
it returns, the footer reads `Installing…` (or the verb's word) and every key but
`ctrl+c` is ignored, because a session is not safe for concurrent use.
`ctrl+c` cancels the run instead of quitting: quitting would orphan
`vendir` with the repo lock released. The footer reads `Cancelling
fetch…` until the verb returns, then `Cancelled fetch`. The run log opens with the
report when the verb returns. Edits are synchronous: about 15 ms on this
repo (facade.md).

`V` opens the review overlay ([ADR 0012](../adr/0012-install-refuses-a-vendored-component-whose-digest-is-not-approved.md)):
`Vet("")` runs in a `tea.Cmd` (`Reading vendored components…`). `Vet`
takes no context, so `ctrl+c` cannot cancel it and the footer says so.
It lists what the saved `install.yml` selects; with staged edits the
review says so. The overlay is full width and shows one `VetView` at a
time, in `dotcrate review`'s order: source, base snapshot (or every file),
findings, every file's diff with its path, and the digest; a refused
view shows only the refusal. Every row is wrapped, never cut, and a
continuation row starts with `↪`. `n` and `p` move between views, `esc`
closes and says how many are approved and how many are left.

`y` approves the view shown, once and at any time, when the view can be
approved and dotcrate was started on a terminal (`tui.Options.Approval`;
`dotcrate tui` with a redirected stdin or stdout reviews but cannot
approve). How much of the view to read first is the operator's choice.
`y` never moves on by itself, so a held `y` approves at most one
component. When the files changed since the view was shown, `y` reads them
again and shows them instead. A view that `y` brings up like this waits
for another key before `y` counts, so a held `y` cannot approve files
nobody saw. `Enter` does nothing there. `Approve` runs synchronously; the
model reloads, so the `vetted` warning leaves the gate bar.

Overlays take focus and close with `Esc`; no destructive choice sits on
`Enter`. Save shows `Pending()` per file and names what follows (`Save
install.yml and install`). Quit with staged edits offers save, discard,
or cancel. Uninstall confirms only on `y`. Discard confirms on `y`.

The top bar names `dotcrate` and the config directory on the left, and on the
right `● unsaved: <file>` from `Dirty()`, `✗ plan does not compose`, and
the repo lock as last observed. A tab carries a count when something in
it needs doing: Status the verdicts that are not `OK`, Plan & check the
errors (or else the warnings, or `✗` when the plan does not compose).
Paths under the config directory show relative to it, paths under home
as `~/…`, truncated from the left. A Status group row names the
directory its destinations share, and each row shows the rest. Detail
pane titles keep the full path. A settings file has one Status row per
owned path (`settings.json#/outputStyle` under `~/.claude/`), or one
`INVALID` row (`!`) when it cannot be merged; on the Plan tab its
`merge` record shows the first verdict of its paths that is not `OK`.
A long config directory in the top bar is cut from the left first, so
the badges on the right stay readable. The footer keeps the global keys
at the right edge and leaves off whole local keys that do not fit.

## Failure behaviour

- **A facade call fails**: the footer shows the error in red and the
  model keeps its previous views. Nothing is staged by a refused edit
  (facade.md).
- **Repo lock held by another dotcrate**: the footer names the holder, says
  nothing changed, and asks to press the key again. The top bar reads
  `repo lock: held by another dotcrate` until a call gets the lock.
- **`i`, `U`, `X`, or `u` on a source with staged edits**: the save overlay
  opens first (`Run` would refuse with `ErrUnsaved`); confirming saves,
  then runs.
- **Save after a manifest changed on disk**: nothing is written; the
  footer says so and points at `D` to discard.
- **Adopt on a vendored, shared, OK, missing, or stale destination**:
  refused before the facade is asked, with the reason (`upstream/<source>
  is machine-managed`); the facade refuses the same cases again under
  its lock.
- **Adopt after the source changed since the last install**, or of a
  source that resolves into `upstream/`: the facade refuses (facade.md)
  and the footer shows its reason; the source is kept.
- **Restore with no backup picked**: `b` asks to pick one with `[` or
  `]` first; the facade is not asked. After a restore the comparison
  returns to installed vs plan, since the restore added a generation.
- **Backups change after a pick** (an install elsewhere): the pick is
  held by generation name, so the pane and `b` keep meaning it at its
  new number; a pick pruned since is refused with a prompt to pick again.
- **`A` with staged edits**: refused before the URL editor opens (`Add`
  would refuse with `ErrUnsaved`); save or discard first.
- **Browse fails** (no such repository, ref, or network, or a source
  whose pins disagree): the overlay closes and the footer shows why.
- **`Add` fails** (a taken name, a pick the fetch did not vendor): the
  facade undoes it, and the overlay comes back with its picks, so a
  retry does not clone again.
- **A verb fails**: the run log shows what it reported before failing,
  then the error.
- **Install or up refused for an unapproved vendored component**: the
  run log names each component; its title and the footer say `Install
  refused: vendored components not approved`, and the footer offers `V
  review` (`app.IsUnapproved`).
- **`Approve` after the component changed since it was shown**
  (`ErrDigestChanged`): the footer says so, `Vet(key)` reads it again,
  and the new view replaces the old one at its top. When that read fails,
  the old view loses its `y`; `V` starts a fresh review.
- **`Approve` of an ID the session does not know** (`ErrUnknownReview`,
  a bug): the review starts over with `Vet("")`.
- **Any other `Approve` error**: the footer shows it on one escaped line;
  the view stays not approved.

## Known limitations and deferred work

- **The Overview fits a short terminal by scrolling.** Stacked below 140
  columns, it first drops the bars under What goes where (an absent
  runtime keeps its "not installed" row), then lets `pgdn` and `pgup` scroll
  what still does not fit; `j` and `k` scroll the highlighted item of
  Needs you into view. Its summaries show
  five sources and five gates; the rest is in their tabs.
- **The Overview's routing cells cut their mode** (`35 of 39 all…`) when
  three component types share fewer than about 90 columns, and below
  about 70 the count too (`35 of …`); the Components tab has both.

- **No backup against the plan.** `[` and `]` compare a backup with the
  installed file only; the spec's `d` toggle needs a facade call that
  does not exist.
- **Keys wait for a running verb.** `ctrl+c` cancels it, but only
  `vendir` stops early; `check`, `install`, and `uninstall` are local
  and finish first. `q` waits too. A `git` process `vendir` started may
  outlive the cancel; the run returns within about 2 s regardless.
- **The run log shows phases, not output.** `RunProgress` names each
  phase as it starts; the report, with install lines and `vendir`'s
  output, arrives when the verb finishes.
- **The lock state is as last observed.** The session holds no lock
  between calls, so the top bar can only report what the last call
  found.
- **The change report lives for the session.** An update or install run from
  the CLI before the TUI opened leaves the review pane empty. `Enter` on
  a source still diffs its newest snapshot against `upstream/`.
- **The save overlay does not fold long runs** of added or removed
  lines; it scrolls.
- **Filters** exist on Components and Plan & check only.
- **The add overlay shows no candidate preview below 120 columns.**
- **The review overlay needs at least 9 rows and 6 columns.** Below that dotcrate
  draws more than the terminal shows, so `y` waits until the window
  grows.

## Further exploration

- `internal/tui/tui_test.go`: behaviour against the fake facade, one
  test per story.
- `internal/tui/e2e_test.go`: toggle, save, and install against a real
  session over a hermetic config.
- `internal/tui/fake_test.go`: the fake and the synchronous harness
  (`drive`, `press`).
- `cmd/dotcrate/tui_test.go`: routing, and bare `dotcrate` without a terminal
  exiting 2.

<details>
<summary>Implementation notes</summary>

- `Model.render` returns the screen as text; tests strip ANSI and assert
  on words, never on padding. Escaping tests also read the raw rows, as
  `ansi.Strip` would hide a raw escape from content.
- Any string from the facade can come from a file that somebody else
  wrote: the add overlay shows a repository that nobody approved. Drawn as
  it is, it could hide text, and Bubble Tea hands some control sequences to
  the terminal. So every string is escaped where it is drawn (`textfmt`).
  `box` and `modal` escape their title, the footer its message and its
  prompt, and `short` a path. The rows of a pane come escaped: a one-row
  field or an error through `EscapeLine`, the error of a run, which can
  take several rows, through `errLines`, the text of a file through
  `fileLines`, a diff through `diffRows`. `TestNoScreenDrawsARawString`
  walks through the screens with hostile strings.
- Diff rows come from `Hunks` and each line's `EOL`, so a CRLF ending shows
  as a dim `␍`. A tab becomes spaces, at the widths that the layout counts.
- Detail panes are cached per destination and comparison, and the cache
  is dropped on every `reload` and resize, so a diff is computed once
  per state and width.
- Every cursor is clamped after each key and each finished run, so a
  key acts on the row the screen highlights.
- The save overlay reads `Pending()` once, when it opens.
- Panes are a heading and a rule with no frame. The palette for a dark
  terminal has the hues of the one for a light terminal, lifted, and hue
  goes on data, not chrome. `Init` asks the terminal for its background
  (`tea.RequestBackgroundColor`) and `setTheme` picks the variant; until
  the answer arrives dotcrate assumes a dark background.
- Colours pair with a glyph, and focus pairs with the ━ underline under
  the focused pane's heading, so the screen reads without colour. Bubble
  Tea downsamples colours to the terminal and honours `NO_COLOR`.
- No `bubbles` dependency: the one-line editor and lists are a few
  dozen lines in `tui.go`.

</details>

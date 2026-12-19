# GUI

## Summary

`dotcrate-ui` is a second binary (`cmd/dotcrate-ui`). It opens one config in one
facade session ([facade.md](facade.md)) and serves a JSON API for it on
127.0.0.1. `internal/ui` holds the server. It imports `internal/app`
and `internal/textfmt` and nothing else below them, and declares the
part of `*app.Session` it calls as its own `ui.Facade` interface, so
tests drive it with an in-memory fake. `dotcrate` does not link any of it.

`GET /` serves the page: a Svelte frontend built from `web/` and
embedded in the binary (see [Frontend](#frontend)). `dotcrate-ui` lives in
this module because Go refuses an import of `internal/app` from another
module path; it needs no dependency that `dotcrate` does not already have.

`dotcrate-ui [--no-open]` finds the config directory as `dotcrate` does
(`internal/configdir`), loads it, binds a random port on 127.0.0.1,
prints a launch URL, and opens it in a browser unless `--no-open` is
given. Go holds every rule: the draft, the gates, the plan. The page
only shows the session.

```mermaid
flowchart LR
  req["request"] --> sec["security checks<br/>Host · cookie · key · Origin"]
  sec --> short["short call<br/>read · manifest edit · adopt · restore"]
  sec --> start["job start<br/>run · add · browse · vet · updates · apply"]
  sec --> table["job table routes<br/>current · events · cancel"]
  short -->|"admitted"| mutex["session mutex"]
  start -->|"reserved, then running"| mutex
  mutex --> facade["app.Session"]
  table -.->|"never waits for"| mutex
```

### Routes

All API paths are under `/api`. Every JSON answer carries the
session's `revision`.

| Method and path | Facade call | Answer |
| --- | --- | --- |
| `GET /state` | `Components`, `Runtimes`, `Records`, `Findings`, `PlanError`, `Status`, `Overrides`, `Presets`, `Sources`, `Dirty`, `Needs`, `ConfigDir`, `Home`, `PlanDigest`, `Updates`, `Postponements`, `Tags` | `{revision, state}` |
| `POST /edits/toggle`, `/edits/exclude`, `/edits/list`, `/edits/preset`, `/edits/preset-toggle`, `/edits/override`, `/edits/ref` | `Toggle` (`ToggleOwn` with `ownList`), `SetExclude`, `SetList`, `UsePreset`, `TogglePreset`, `SetOverride`, `SetRef`, then `Save` (reverting the draft in memory via `Revert` if `Save` fails) | the state |
| `POST /tags` | `SetTags`: all tags of one component; an empty list removes the entry, and a request without `tags` is a 400. No `Save`, because no manifest changes | the state |
| `GET /pending` | `Pending` | the diff of each manifest with staged edits (retained for direct API callers) |
| `POST /save`, `/discard`, `/refresh` | `Save`, `Discard`, `Refresh` | the state (`Save` and `Discard` retained for direct API callers) |
| `GET /search?q=` | `Search` | the matching components with file, line and excerpt, what was skipped, and whether a limit cut the result; `q` is the typed text, not a ref |
| `GET /file?path=`, `/diff?dest=`, `/backups?dest=`, `/backup-diff?dest=&gen=`, `/upstream-diff?source=&file=` | `File`, `Diff`, `Backups`, `BackupDiff`, `UpstreamDiff` | the file, the diff, or the generations |
| `POST /adopt`, `/restore` | `Adopt`, `Restore` | the state, plus `written` or `changed` |
| `POST /jobs/run`, `/jobs/browse`, `/jobs/add`, `/jobs/vet` | `RunProgress` (`UpdateSource` for an `update` with a `source` ref; `RunInstall` for an `install` with a `planDigest`; any other verb with either is a 400), `Browse` or `BrowseSource`, `Add`, `Vet` | `202 {revision, jobId}` |
| `POST /jobs/check-updates`, `/jobs/apply-update` | `CheckUpdates`, or `ResumeUpdate` for one source with `resume` (job kind `updates`), `ApplyUpdate` with the typed `note` (job kind `run`, verb `apply-update`) | `202 {revision, jobId}` |
| `POST /updates/{id}/review` | `ReviewUpdate` | `{revision, review}` |
| `POST /reviews/{id}/mark-reviewed`, `/updates/{id}/discard`, `/updates/{id}/postpone` | `MarkReviewed`, `DiscardUpdate`, `PostponeUpdate` (no terminal needed: it approves nothing) | the state |
| `POST /jobs/stage-revision` | `StageRevision` (job kind `updates`); takes a revision's ID and never a commit | `202 {revision, jobId}` |
| `GET /history?source=` | `History` | the source's recorded changes, newest first |
| `POST /browse/{id}/plan` | `PlanAdd` | the add lines |
| `POST /reviews/{id}/approve` | `Approve` | the state |
| `GET /jobs/current`, `GET /jobs/{id}/events`, `POST /jobs/{id}/cancel` | none: the job table | the current and last jobs, an event stream, an acknowledgement |

`/upstream-diff` with `file` answers that file's entry alone:
`UpstreamDiff` has no file parameter, so the server picks the entry.
A change-report line of a run or add is split for the page: the server
strips `upstream/`, the first path segment is the source and the rest
is the file. A `pin` or `no-snapshot` line carries only the source.

### API types

`internal/ui/types.go` holds every type that travels, and
`mapping.go` one function per facade view. The shapes differ from the
facade's views in three ways.

- **Every string is escaped** as `dotcrate review` escapes it: a one-line field
  (a name, a path, a key) through `textfmt.EscapeLine`, multi-line text
  (a diff line, a preview, a message) through `textfmt.Escape`. So no
  answer can carry a character that hides or reorders what a reviewer
  sees. `encoding/json` alone would not do this: it turns invalid UTF-8
  into U+FFFD and passes a bidi override through. Escaped, they show as
  `\xNN` and `\u202e`. A preview is plain text, never rendered Markdown.
- **A value the page sends back is a pair** `{label, ref}`. The escape
  cannot be undone and two values can share a label, so the page shows
  `label` and returns `ref`, the base64url of the raw bytes. The server
  decodes it and passes the raw value to the facade, which validates it
  as any caller's input. Text the user types travels as a plain string.
  A list that mixes both, `names` in `/edits/list` and
  `/edits/exclude`, holds items `{ref}` or `{text}`. A typed git ref
  travels as `gitRef`, so it is never read as a `ref`.
- **A list is never `null`**, and the closed sets have wire names: a
  diff op is `" "`, `"-"` or `"+"`, a line ending `"lf"`, `"crlf"` or
  `"none"`, an equal file diff `"unchanged"`.

The facade's views carry no `json` tags, so a renamed Go field cannot
change the API unseen. A golden test fixes the shapes. It writes each fixture as JSON
(`internal/ui/testdata/`) and as a TypeScript literal
(`web/src/api/golden/`) that is declared with its hand-written type
from `web/src/api/types.ts`. It fails when a committed file differs,
when a type of `types.go` has no fixture, when a field is empty in
every fixture, and when a value of a closed set is not shown. `go test
./internal/ui -update` rewrites both directories.

### One session, one job at a time

A `Session` is not safe for concurrent use, so every facade call runs
under one **session mutex**. The **job table** decides who may take it.
Its own lock is never held during a facade call.

- A **short call** (a read, a manifest edit, `Save`, `Discard`,
  `Refresh`, `Adopt`, `Restore`, `PlanAdd`, `Approve`) is counted in, takes the
  mutex, runs, and is counted out. Two short calls from two tabs wait
  for each other.
- A **job** is one long call: a run, an add, a browse, a vet (`Vet`
  hashes every selected component, which is slow on a large
  `upstream/`), a check for updates, or the apply of an update. Each job's context derives from the server's, so a stop
  cancels a job that starts while the server stops. A job
  start reserves the one job slot, waits until no short call is counted
  in, takes the mutex, and runs its checks: the revision, any unsaved
  edits, the browse ID, and `PlanAdd` for an add. A failed check frees
  the slot and answers at once. Otherwise the job gets an ID, the answer
  is `202`, and the job's goroutine owns the mutex until the facade call
  returns.
- While a job is reserved or runs, every short call and every job start
  is refused with `409 busy`, so nothing waits behind a job. The job
  table routes still answer.
- The goroutine gives the mutex back before it marks the job finished,
  so a page that reloads the state on `finished` is not refused.

A job's events are numbered and kept. `GET /jobs/{id}/events` is a
`text/event-stream`: it sends the events after `Last-Event-ID`, then
the live ones, and ends after `finished`. There are three events:
`started` (the job's kind, verb, and whether a cancel can stop it);
`progress` (`{line}`, escaped as one line: a phase of a run job as it starts, from
`RunProgress`); and `finished` (the result, an optional error
`{code, message}`, and the new revision). A failed run or add still
carries its report. The page shows the running phase in the job
banner and displays the finished report in the slide-over report drawer. A reader
that falls 64 events behind is disconnected and connects again with
the last ID it got, so a slow or closed tab never makes the job wait.
The table keeps the last finished job of each kind; an older job's ID
is unknown.

A cancel ends the job's context: it stops `update`, `install` during its
fetch or before it applies, a browse and an add. `check`, `uninstall`,
install's apply and a review run to their end, and a cancel leaves them alone: it is not
recorded, so a later failure keeps its own error code. A job that was
told to stop and then fails has the error code `canceled`, whatever its
error says: Ctrl-C can reach a `vendir` or `git` child before the
context does. For the same reason a child killed by the interrupt
signal (on Windows, exit code `0xC000013A`) counts as cancelled too.

**Revisions and immediate saves.** Manifest edit endpoints
(`/edits/toggle`, `/edits/exclude`, `/edits/list`, `/edits/preset`,
`/edits/preset-toggle`, `/edits/override`, `/edits/ref`) apply the change and call `Save` under the same session
mutex, so `install` is the single explicit apply step in the GUI. If an
edit would turn a valid config into one that fails to compose
(`Outcome.PlanErr` non-empty) or if `Save` fails (for instance on
`ErrLocked` or `ErrChangedOnDisk`), the handler calls `Revert` to
restore the pre-edit in-memory draft and derived views without acquiring
a lock or reading disk, so a valid manifest on disk is not broken and
the session is never left dirty. (An edit on a config that already had a
plan error is still saved so the operator can repair it.) The revision rises after every facade call that
can change the session, whether it succeeds or fails: edits, `Save`,
`Discard`, `Refresh`, `Adopt`, `Restore`, `Approve`, `MarkReviewed`,
`DiscardUpdate`, `PostponeUpdate`, and the end of a run, add, apply or updates job. An
updates job keeps an open browse result; an apply job drops it, as a
run does. `/updates/{id}/review` issues an ID and changes nothing the
state shows, so the revision stays, except when the review finds the
update stale: that drops its consent, so the revision rises. Every `POST` body but a cancel's names the revision its
page shows, and the server compares it under the session mutex before it
calls the facade. So a tab never replaces a list that it did not show.

**Browse results stay in the server.** `PlanAdd` and `Add` trust the
view they are given, and a JSON client could edit a view it sent back.
The approval gate would still stop a forged add before install, but the
API does not take the input at all. The server keeps the one browse result under an
ID, and the page sends only that ID, a source name and the picked
paths. The result expires when the next browse starts and whenever the
session re-reads sources or upstream state: after a run or add job, on a
source ref edit (`/edits/ref`), and on `Save`, `Discard` and `Refresh`.
Edits that touch only `install.yml` (`/edits/toggle`, `/edits/exclude`,
`/edits/list`, `/edits/preset`, `/edits/preset-toggle`,
`/edits/override`) keep an open browse result alive. The
job table then forgets the finished browse job too, so a page that loads
later does not replay a result the server no longer keeps. `PlanAdd` refuses a new source name that
`sources.yml` or `upstream/` already uses, so the add job's check stops
a taken name before the job starts and drops the result. An approval
sends only the review's ID, which `Vet` issued in this session. An ID
stays valid until it is used, across later `Vet` calls, so a review
open in a second tab still works.

### Local security

The API can write under `$HOME` and fetch any git URL, so it is locked
to the browser of the person who started it. Other accounts on the same
machine are outside this threat model.

- **Bind.** 127.0.0.1 on a random port; `ui.New` refuses a listener
  that is not on a loopback address.
- **Launch token.** `dotcrate-ui` prints
  `http://127.0.0.1:<port>/launch?t=<token>`. The token works once and
  for 60 seconds; Enter in the terminal prints a new one, which
  replaces the one before. The terminal prints a line each time a token
  is used.
- **Two secrets.** `GET /launch` (a `HEAD` or `POST` leaves the token
  unused) sets a cookie `dotcrate_ui_<port>`
  (`HttpOnly`, `SameSite=Strict`) that holds the first secret, and
  redirects to `/#k=<second secret>`. Every `/api` request needs the
  cookie and the header `X-DotCrate-Key` with the second secret. A browser
  sends a cookie to every port of a host, so the cookie alone proves
  nothing; the key travels only in this page's own requests. Every
  launch hands out the same two secrets, so a second tab does not break
  the first. Tokens and secrets are compared in constant time.
- **Every request.** `Host` must be `127.0.0.1:<port>` or
  `localhost:<port>`, which stops DNS rebinding.
- **Every `POST`.** `Origin` must be `http://` followed by the
  request's `Host`, and `Content-Type` must be `application/json`.
- **Headers.** Every answer carries `Content-Security-Policy:
  default-src 'self'; base-uri 'none'; form-action 'none';
  frame-ancestors 'none'`, `X-Content-Type-Options: nosniff`,
  `Referrer-Policy: no-referrer` and `Cache-Control: no-store`. No
  answer carries a CORS header.
- **Approval needs a terminal.** `cmd/dotcrate-ui` passes
  `ui.Options.Approval` only when stdin and stdout are terminals, as
  `dotcrate` decides for `dotcrate review`. Without it `POST /reviews/{id}/approve`
  answers `403 approval_off` and does not call the facade. With it,
  the approval comes only from a session a person started at a
  terminal, through the authenticated page, which shows the whole
  review before its approve button. The diffs start collapsed, and
  each one opens in place. `POST /reviews/{id}/mark-reviewed` follows
  the same rule (`403 approval_off`): it writes nothing, but the apply
  of the update turns that consent into ledger lines.
- **Staged updates stay in the server.** The page names an update and a
  review by the IDs the server issued; the staged files never travel
  back. `/jobs/apply-update` checks under the session mutex that the
  update is known, not stale and has no blockers before a job exists,
  and the facade checks all of it again under the repo lock.
- **A checked install.** The page sends the `planDigest` of the state
  its install preview showed. The job refuses with `plan_changed` when
  the plan changed in between.

### Stopping

Closing the browser stops nothing. `internal/ui` takes its stop signals
as a channel option, so tests inject them on every platform.

- Ctrl-C while a job runs cancels the job, and `dotcrate-ui` keeps running.
  For a job that cannot stop early it prints that the job runs to its
  end; for a job that was told already, that it has not ended yet.
- Ctrl-C while a job start runs its checks counts as Ctrl-C during that
  job: `dotcrate-ui` keeps running. The job is cancelled as it starts if it
  can stop early; otherwise `dotcrate-ui` prints that it runs to its end.
  When the checks fail, no job starts and the Ctrl-C is used up. A
  second Ctrl-C while the same job starts counts as Ctrl-C with no job,
  so a job start that waits long cannot keep `dotcrate-ui` from stopping.
- Ctrl-C with no job and unsaved edits (possible only through a direct
  session with staged edits) prints a warning; a second Ctrl-C within
  5 seconds stops. In normal GUI use every edit saves immediately, so
  Ctrl-C while idle stops at once.
- Ctrl-C with no job and nothing staged stops. So does `SIGTERM`.

The signal handler reads a "staged edits" flag that the server updates
from `Dirty()` after each call, so it never touches the session. To
stop, the server refuses new calls with `503 closing`, cancels the
running job, and waits until every short call and the job have
returned. It then gives answers on their way out up to two seconds to
leave, and closes the HTTP server. So no `Save`, `Adopt`, `Restore` or
install stops halfway.

### Frontend

The page is Svelte with TypeScript, without SvelteKit or a router. Vite
builds `web/` into `internal/ui/dist`, which is committed, so
`go install` builds `dotcrate-ui` without Node
([ADR 0013](../adr/0013-the-gui-s-built-frontend-is-committed-and-only-dotcrate-ui-needs-node-to-build-it.md)).
`internal/ui/assets.go` embeds it: `GET /` serves `index.html` and
`GET /assets/` the hashed script and style sheet. Neither needs a
secret, so a tab without the key loads the page and asks for a fresh
launch URL. The build inlines no asset and writes no inline script or
style, so the page works under the content security policy. File names
carry content hashes only, so two builds give the same bytes. The build also
writes `licenses.md`, the licences of the bundled npm packages, for
`THIRD_PARTY_NOTICES` ([releasing](../releasing.md#third-party-notices)).

| Path | Holds |
| --- | --- |
| `web/src/main.ts` | moves the key from `#k=` into `sessionStorage` and out of the address bar, then mounts the page |
| `web/src/api/client.ts` | the one way the page calls the API (below) |
| `web/src/api/types.ts`, `golden/` | the API shapes, checked against the Go types ([API types](#api-types)) |
| `web/src/App.svelte` | the shell: a top toolbar with the config directory, a four-section segmented control (`Components`, `Sources`, `Runtimes`, `Files`, mapped to the URL hash), Refresh, an overflow menu (last run report, run checks, uninstall), the primary action (`Preview install`, or `Review` / `Fix errors` when blocked), the job progress banner, the report drawer, and the floating notice. Manifest edits raise no notice, because the screen already shows them; failures and completed runs do |
| `web/src/screens/` | Components (library, selection matrix and review drawer), Sources (browse, add and check for updates), Runtimes (selection, presets and file status), Files (issues, installed files and plan records), plus SourceUpdates (what the checks found), UpdatePanel, HistoryPanel and InstallPreview |
| `web/src/lib/` | the diff, findings, report and path views, the side panel (`Drawer`), the icons, and the library search (`search.svelte.ts` runs it, `library.ts` holds pins, shared names and match marking, `tags.ts` the tag filter) |
| `web/src/fonts/` | IBM Plex Sans and Mono (SIL Open Font License), which the build emits under `assets/` |
| `web/tests/` | the client tests (Vitest, fake `fetch`) |
| `web/e2e/` | the Playwright flows against a real `dotcrate-ui` |

**The client** (`Client` in `client.ts`) keeps the *shown* revision: the
revision of the state on screen. Every `POST` but a cancel sends it.

- A state is applied only when its revision is not lower than the shown
  one, so a slow `GET /state` that arrives after a newer edit is
  dropped.
- Any other answer, an error included, whose revision is newer than the
  shown one makes the client load the state before the call settles.
  `busy` and `closing` never do: on `busy` the client follows the job
  instead (below), and on `closing` it marks the page.
- A read other than the state (a diff, a file, a backup list) is
  shown only while its revision is the shown one. A search result is the
  exception (Library search, below).
- A search takes an abort signal. An aborted request ends the search in
  the server and does not mark the server as offline.
- `POST` requests go one at a time. Each body is built when its turn
  comes, from the state shown then, so a quick second list edit neither
  gets `stale` for the first nor drops it.
- **Following a job.** The client reads a job's events with `fetch`
  (not `EventSource`, which cannot send the key header). When the stream
  breaks before `finished`, it connects again with `Last-Event-ID`. On
  `404 unknown_id` it asks `GET /jobs/current` again. Without a job ID
  it asks `GET /jobs/current`: a running job it follows, a reserved one
  it polls every 250 ms, and when there is none it loads the state.
  After `finished` it keeps the result as the last one of its kind and
  loads the state when the revision rose. When no answer comes, it tries
  again every second.
- At start the client loads the state, replays the last finished job of
  each kind (available from `Last run report` in the toolbar menu), and
  follows a running job.
- The client drops its copy of the browse result when the server drops
  its own: after a run or add job finishes, and after a source ref edit,
  `Save`, `Discard` or `Refresh` that reached the session. Edits to
  `install.yml` keep the browse result alive. It keeps the review
  IDs it used, because each works once: an approved one leaves the
  filtered component list, and one the server no longer knows asks for a new review.

The page opens on the component library. The Components badge counts
each selected component whose current approval is `needs-review` or
`refused` once. The toolbar review action and `#review` filter the same
list. Search, origin, type, destination and file filters leave the count
and installation scope alone. **Edit destinations** switches to the
selection matrix. When it shows a single type, **Select all** sets
`all: true` for that type. Unchecking the last selection saves an empty
list. A missing runtime directory and an unsupported type have separate
indicators.

**Presets** ([planning.md](planning.md#presets)). A runtime that uses a
preset has no list of its own, so a checkbox there changes nothing by
itself. It opens `PresetToggle`, which names the runtimes of each choice:
change the preset for all of them, or give this runtime its own list. The
second is one `/edits/toggle` with `ownList`, so a refused toggle leaves
the runtime on its preset. Closing it leaves
the config as it was. The matrix shows **Preset** and its name in place of
**Select all**, and the server refuses a list edit there in any case. A
component's details say per runtime what selects it: a preset and who else
uses it, all, or the runtime's own list.

**Runtimes** holds the choice of preset per runtime (`RuntimePreset`). It
shows the skills that come and go before it saves. Below stand the presets
with their runtimes and skills, and the error of one that no runtime uses,
which nothing else reports. The install preview counts the removals over
all runtimes and lists them under **No longer selected**, because a
`STALE` verdict names no owner. It counts and labels by the verdict's
`action`, so an edited file reads as one that stays, not as a removal. The
page does not create, rename or delete presets.

**Tags** ([facade.md](facade.md#tags)). A component's details hold its tags as
free text, with the tags in use as buttons (`TagEditor`). Once a component has
a tag, the toolbar shows a tag filter. Its options count the components of the
shown type, and **No tags** is always one of them: a component that nobody
tagged is missing from every tag, which
[the trial](../research/library-tags-trial.md#checks-added-after-the-results)
found to be the main way tags fail. `TagNotes` lists entries whose component is
gone and says when `tags.yml` cannot be read. When the stored tags change while
someone edits them, in another tab or in the file, the field takes the stored
tags and the typed ones stand below it, so a second click drops nothing. The tag filter combines with the
other filters and the search. It leaves the review count and the install scope
alone. A proposed addition has no tags yet.

**Library search.** One field searches names and files. Names and
origins match at once, from the state. `LibrarySearch` then asks
`GET /search` for the matches in names, descriptions and files
([facade.md](facade.md#search)), and the components it found join the
list. Every filter applies to both, and the page says how many matches
the filters hide, **Needs review** included. A search only reads: the review count and the install
plan do not change. The files of a staged update are not searched, so a
proposed addition matches by its name only.

- A search starts 250 ms after the last key. At most one request is open:
  a new text, an empty field or leaving the screen aborts it, and a late
  answer is dropped.
- When the revision rises, the page searches the same text again. The old
  result stays until the new one arrives, so an edit in a component's
  details does not close them.
- `busy` is not an error. The page waits for the job to end and then
  searches again. Any other failure, a server that is gone or
  stopping included, is shown with **Try again** and is not repeated by
  itself; the matches on names stay.
- The page says when a limit cut the search, how many files were
  skipped and why, and when a match is in a component that the state does
  not list yet.

While there is a search text, each row of the library also shows:

| Part | Rule |
| --- | --- |
| origin | **Own component**, or the source and the pin of the `sources.yml` entry that provides the component. Only a vendored component has a pin; the details show it whole |
| **Name conflict** | another component of the same type has the same installed name. Selection does not matter, because the collision gate refuses it either way ([checks](vendoring-and-checks.md)). When an override cannot be applied, the state holds shipped names only, so the page points to that error instead |
| **Same name as** | another component of the type ships under the same name but installs under a different one |
| matches | file, line and excerpt, three at first. The match is in a `<mark>`, bold and underlined. The excerpt is a text node, escaped by the server |

Choosing a match opens the component's details and over them the file,
scrolled to the line. The details are a panel over the list, so closing
them leaves the text, the filters and the scroll position as they were.
The selection matrix shows the same components without the matches.

A component's details name its approval state, the reason of a refusal,
and whether it blocks install, so a saved selection shows its result
where it was made. A destination whose files differ is a button in the
list. It opens the details, where each such file carries its status code
and opens its diff.

**Review** runs `Vet` for the component key. The drawer matches the key
and type, shows destinations, refusal, approved base, findings, files
and digest, then offers approval when permitted. File diffs start
collapsed with paths, change types and sizes visible. Approval removes
the component from the filtered list. Unselected findings stay in Files
and do not block installation.

Sources embeds repository browse and add, with a plan preview as picks
change. A single-source or bulk check populates the session's updates,
showing per-component links to their reviews and a direct **Discard
update** action. The library also lists proposed additions. UpdatePanel
shows the whole source, pins, and blockers (linking unresolved
selections and overrides to configuration). Its review uses the staged
diff, optionally compared with current files. **Mark reviewed** records
session consent. The page has no fetch-first action: **update then
review** is the CLI's and TUI's path, whose result lands in the review
queue. **Update source** applies it and returns to Components.
When the pin moved but an approval could not be recorded, it opens the
run report, and the components without one are back in the review count.

Sources groups what the checks found: **Updates available**, **Postponed**,
**Failed checks** and **Up to date**. A source nobody could reach therefore
never reads as up to date, and a failed check stands there also when an
update staged before, postponed or not, is kept. When the history could not
record an update (`unrecorded` in the report), the page says so and hands the
typed reason back. UpdatePanel takes an optional reason and offers
**Postpone** beside **Update source**. A postponed source offers **Resume
review**, which checks it again and opens what it finds. When the ref names
another revision by then, the page says so and keeps the postponed one
listed. **History** opens a source's recorded changes.
`e2e/postponed.spec.ts` holds these flows across a restart.

The history lists the source's earlier revisions. **Preview return** stages
one and opens UpdatePanel with the same reviews and blockers as an update;
**Return to this revision** applies it. Both the history and the backups in
Files say how a return differs from restoring a backup. `e2e/return.spec.ts`
holds these flows.

Runtimes links to Files filtered by owner. Files combines checks, stale
override removal, installed-file drift, diffs, backups, restore, adopt
and plan records. Every install entry opens InstallPreview with the
complete plan grouped by runtime, clickable diffs for additions, changes
and removals, and an **Up to date** state when nothing differs. A revision change closes the preview.
Confirmation sends the displayed plan digest for verification under
the config lock. Uninstall has its own confirmation.

Every string from the server is shown as a text node in an element with
`white-space: pre` (the class `t`, or a `pre`). A list may show a path
under the home directory from `~`, with the whole path in its tooltip;
the review drawer and every diff show each character the server sent.
A string wider than its box scrolls sideways inside it; `e2e/clip.spec.ts`
checks every screen at phone width for text the page cuts off. ESLint makes
`svelte/no-at-html-tags` an error. A diff marks a CRLF line with `␍`
and a last line without an ending with `\ No newline at end of file`,
as `FileDiff.Unified` does, and shows the size and SHA-256 of every
side that has one.

**Developing the page.** `npm ci` in `web/`, then `npm run build`,
rebuild `dotcrate-ui`, and start it again. There is no dev server, because
the server's checks do not change for development: a Vite dev server
sends its own `Origin` and injects inline styles, which the `Origin`
check and the content security policy refuse. For the same policy the
build inlines no asset, since an inlined asset is a `data:` URI. The checks are
`npm run typecheck` (`tsc --noEmit` and `svelte-check`), `npm run lint`,
`npm test` (Vitest) and `npm run e2e` (Playwright). The Playwright
flows build `dotcrate-ui` from the tree and start it with `--no-open` under
a pseudo-terminal (`script`), so Ctrl-C can be sent through the
terminal. They fail on any content security policy violation. The CI
frontend job runs all of these, and fails when `npm run build` changes
anything in `internal/ui/dist`.

**Tests.** On the Go side: handler tests against a fake facade
(`fake_test.go`, `harness_test.go`), the end-to-end test over a real
session (`e2e_test.go`), and the golden test of the API types. On the
page side: the client tests in `web/tests/` (Vitest, a fake `fetch`)
and the Playwright flows in `web/e2e/` (a real `dotcrate-ui`, a fake
`vendir` on `PATH`). `search.spec.ts` holds the search: one name from
several origins, a name conflict, empty and cut-off results, a cancelled
search, and the return from the details.

`tags.spec.ts` holds the tags: the first tag, the filter with **No tags**, an
entry whose component is gone, a file that cannot be read, and tags that change
in the file or in another tab during an edit.

`presets.spec.ts` holds the presets: a change for two runtimes with both
removals in the preview, an own list for one, a runtime that takes a
preset, and edits that must keep every reference.

**Acceptance cases.** The seven cases of the design
([component-first-ui.md](../plans/component-first-ui.md#delivery-and-acceptance))
and the tests that hold them. Facade tests are in `internal/app`, HTTP
tests in `internal/ui`, and browser tests, quoted, in `web/e2e`.

| Case | Facade and HTTP | Browser |
| --- | --- | --- |
| 1. Two reviews, then one, then zero; a filter keeps the count | `TestReviewCountFallsWithEachApproval` | `step5.spec.ts`: "two components, five destinations and one approval per component" |
| 2. Same name from two sources; a rename adds no review | `TestSameNameFromTwoSourcesStaysDistinct` | `components.spec.ts`: "each has its own review, and a rename adds none" |
| 3. Check, review and discard write nothing; a pending update does not prevent an install | `TestCheckReviewDiscardChangeNothingOnDisk`, `TestCancelledCheckKeepsReviews`, `TestSuccessfulRecheckClearsReviews` | `step5.spec.ts`: "review and discard have no effect on disk, apply precedes install"; `install.spec.ts`: "leaves the approved current config installable and stays pending" |
| 4. Both reviews before the source moves, and only that source; no runtime changes until install | `TestApplyNeedsEveryReviewAndMovesOnlyThatSource`, `TestApplyLeavesAnotherSourceAndItsUpdate`, `TestEndToEndStagedUpdate` | `step5.spec.ts`: "a proposed addition and a change require separate consent before one update" |
| 5. Changed files or config end consent; a moved ref brings in nothing unseen; a failed ledger write shows what is open | `TestTamperedCandidateExpiresTheUpdate`, `TestStaleInputsRefuseApply`, `TestApplyLandsTheCheckedCommitAfterTheRefMoved`, `TestApplyNeverApprovesSubstitutedBytes`, `TestPartialLedgerWriteBlocksOnlyTheRest`, `TestEndToEndApplyRefusesWhatWasNotReviewed` | `updates.spec.ts`: all flows |
| 6. Selecting an unapproved component blocks install; clearing its last destination unblocks it; the preview shows removals | `TestUnselectedChangeNeedsNoReview` | `components.spec.ts`: "only clearing the last destination removes the review a selection added"; `install.spec.ts`: "a filtered list still previews and installs every change, removals included" |
| 7. A CLI update is approved without a second fetch; an own component needs no review | `TestCLIUpdateShowsInTheReviewQueue`, `TestComponentsShowApproval` | `components.spec.ts`: "opens in the review queue and is approved without a second fetch", "an own component goes from selection to install without a review, and its drift opens its files" |

Install runs only the plan its preview showed: `TestRunInstallRefusesAChangedPlan`,
`TestEndToEndStagedUpdate`, and `install.spec.ts`: "a plan that changed
needs a fresh preview before anything is written".

## Failure behaviour

An error answer is `{"code", "message", "revision"}`, plus `jobId` on
`busy` while a job runs. The code is stable; the message is escaped.

| Error | HTTP status | `code` |
| --- | --- | --- |
| a job is reserved or runs | 409 | `busy` |
| the server is stopping | 503 | `closing` |
| the request's revision is not the current one | 409 | `stale` |
| an approval while `dotcrate-ui` was not started on a terminal | 403 | `approval_off` |
| `ErrLocked` | 409 | `locked` |
| `ErrUnsaved` | 409 | `unsaved` |
| `ErrChangedOnDisk` | 409 | `changed_on_disk` |
| `ErrTagsChanged` | 409 | `tags_changed` |
| `ErrDigestChanged` | 409 | `digest_changed` |
| `ErrUnknownReview`, an unknown browse or job ID | 404 | `unknown_id` |
| `ErrVendored` | 409 | `vendored` |
| `ErrNotAdoptable` | 409 | `not_adoptable` |
| `ErrNotRestorable` | 409 | `not_restorable` |
| `ErrUnknownUpdate`, `ErrUnknownRevision` | 404 | `unknown_id` |
| `ErrStaleUpdate` | 409 | `stale_update` |
| `ErrUpdateBlocked` | 409 | `update_blocked` |
| `ErrPlanChanged` | 409 | `plan_changed` |
| a job's context was cancelled | 409 | `canceled` |
| any other error the facade returns | 422 | `refused` |
| a bad body, a missing or malformed query parameter or `ref`, an unknown route | 400 or 404 | `bad_request` |
| an error or a panic in `internal/ui` | 500 | `internal` |

`internal/app` exports its sentinel errors as `app.Errors`, and a test
fails when one has no row. `approval_off` is the answer of the approve
route when `dotcrate-ui` was not started on a terminal.

- **The port cannot be bound, or no config is found**: `dotcrate-ui` exits
  with the error (for a missing config, `dotcrate`'s message); nothing is
  served.
- **Wrong, used or expired launch token; missing cookie or key; wrong
  `Host`, `Origin` or `Content-Type`**: a bare `403` with no body and
  no revision. Nothing in the session changes.
- **A short call or a job start while a job runs**: `409 busy`; nothing
  changes.
- **A request from a tab with an old revision**: `409 stale`; nothing
  changes.
- **A bad request**: `400 bad_request`, before the request asks for the
  session; nothing runs.
- **A panic**: in a handler, `500 internal`; in a job start's checks,
  `500 internal` and the job slot is free again; in a job, the job
  finishes with `internal`. The session mutex is released each time,
  and the revision rises when the call could have changed the session.
- **The browser closes during a job**: the job runs to its end, as the
  CLI verb would. A reloaded page finds it through `GET /jobs/current`
  and replays its events.
- **Ctrl-C**: see "Stopping".
- **Stopping**: once every call has returned, the server calls the
  session's `Close`, which removes the staged updates' temp files.
- **The config changed on disk while the GUI was idle**: what the
  facade does (`ErrChangedOnDisk` on `Save`, as `409 changed_on_disk`).
  `Refresh` re-reads.

The rows are in the [failure matrix](README.md#failure-behaviour).

## Known limitations and deferred work

- **Progress names phases only.** A running verb shows each phase as it
  starts; install lines and `vendir`'s output arrive with the report
  when the verb finishes.
- **One config per process**, and one session: there is no way to
  switch configs without a restart.
- **A cancel cannot stop a vet**: `Vet` takes no context.
- **Ctrl-C reaches `git` and `vendir` children directly.** The terminal
  sends the signal to the whole foreground group, which cannot be
  prevented without changing how `fetch` starts them. The job then
  fails with the child's error and is reported as cancelled.
- **Other accounts on the machine** can usually read a process's
  command line, which holds the launch URL when `dotcrate-ui` opens the
  browser. `--no-open` keeps it off any command line.
- **The page works under one host name.** The cookie belongs to the
  name the launch URL was opened under. A browser that reaches the
  server only as `localhost` (a Windows browser and a server in WSL2,
  say) needs the printed URL edited to that name.
- **Out of scope**: editing component files, `dotcrate init`, a desktop
  wrapper, remote access, and Markdown rendering of previews. `dotcrate`
  does not start `dotcrate-ui`; whether it should (`dotcrate ui`) is open.

## Further exploration

- `cmd/dotcrate-ui/main.go`: flags, signals, the browser opener.
- `internal/ui/server.go`: `New`, `Serve`, the route table, `call` (the
  short-call frame).
- `internal/ui/jobs.go`: the job table: admission, events, cancel,
  stopping.
- `internal/ui/jobroutes.go`: the four job starts and the event stream.
- `internal/ui/security.go`: the launch and the checks on every
  request.
- `internal/ui/fake_test.go`, `harness_test.go`: the fake facade with
  hooks and barriers, and the client the handler tests use.
- `internal/ui/e2e_test.go`: toggle, save and install through the API
  over a real session.
- `internal/ui/updates_test.go`, `e2e_updates_test.go`: the update and
  checked-install routes against the fake, and the whole staged update
  through the API over a real session with git and vendir.

<details>
<summary>Implementation notes</summary>

- A short call's frame defers three things in this order of running:
  the revision bump, the mutex release, the count-out. A panic in the
  facade therefore still raises the revision and frees the session, and
  the route's recover step then answers `500`.
- A job start defers dropping its reservation and releasing the mutex
  until the goroutine has both, so a panic in its checks cannot leave
  the server busy.
- `Server.answering` counts requests whose answer is not written. The
  stop waits for it, not for `http.Server.Shutdown`: `Shutdown` waits
  for open event streams, and for up to five seconds for a connection a
  browser opened ahead and never used. A request is counted out when
  its handler returns, and net/http finishes an answer only after
  that. So `writeJSON` sets `Content-Length` and flushes: the whole
  answer has left before the count-out. Without the length the answer
  would be chunked, and its last chunk would leave after the handler.
  Without the flush a stop loses an answer only on rare runs, so
  `TestAnswersAreFlushedWhenTheHandlerReturns` checks the flush on a
  response recorder.
- A test of the stop must not poll with a request that needs the
  session: a request sent before the server reads the signal is
  admitted and waits behind the held call. `harness.waitClosing` reads
  the job table.
- The tests wait for the first printed launch URL before they launch:
  `Serve` makes the first token, and a token made before it would be
  replaced.

</details>

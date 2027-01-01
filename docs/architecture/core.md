# Core

## Summary

`internal/core` is the only package that mutates anything. It takes a
composed plan from [planning](planning.md), validates all of it, and then
applies install, applies uninstall, or reports status, and restores
a backup generation on request. All three
interpret operation kinds through one implementation. It also copies an
[imported](#import) component into the config. Core holds no
runtime-specific paths: every destination reaches it inside a validated
record, and a test greps core for runtime names to keep it that way.

### Validation

`Validate` checks every record before the first mutation and fails
closed. Each error names the owner and the record. It rejects:

- an unknown kind, unregistered owner, unknown renderer, or unknown
  policy;
- `|`, newline, or NUL in any field; relative paths; unresolved `..`;
- a source outside the repo;
- a destination that is `$HOME` itself, escapes `$HOME`, or lies inside
  the repo. Nothing is written into the config directory.
- a secret-shaped destination (`internal/core/secret.go`): an entry
  directly under `$HOME` that stores secrets (`.ssh`, `.gnupg`, `.aws`,
  `.cache`, `.netrc`, ...), any directory named `auth`, `cache`,
  `caches`, `credentials`, `history`, `keyrings`, `secrets`, `session`
  or `sessions` (a destination with one of those names too), or a file
  named like a credential, session database or history file
  (`auth.json`, `.credentials.json`, `history.jsonl`, `*.sqlite`,
  `*_history`, ...). Names compare case-insensitively.
  Core cannot tell a component's directory from a runtime's, so a
  component installed under one of these names, or holding such a file,
  is refused too: an override renames the component, and excluding it
  for the runtime skips a file inside it. Only the writing verbs run
  this check (`ValidateInstall`: install, check's plan gate, the dry
  run; and `Restore`). Uninstall and status use `Validate`, so a plan an
  older dotcrate installed can still be removed and inspected.
- two records claiming one destination, except `merge` records whose
  owned paths are disjoint (see [Merge](#merge));
- a `merge` fragment that does not parse, is a JSON value other than an
  object, holds an empty object or table, or has a key with `|`,
  newline, or NUL; a `merge` record naming a renderer that is not
  registered.

Validation reads no destination. The destination half of the `merge`
checks (symlink, malformed JSON or TOML, and for install a non-object
where an owned path needs an object, unless it is an unedited value dotcrate
wrote there) runs at the start of install and uninstall, under the
machine lock and before the first mutation of any record, and again on
each merge's own read, since the runtime may write in between. Status reports
the same failure as an `INVALID` verdict instead of failing.

The same gate refuses a destination under a symlinked directory
([ADR 0010](../adr/0010-core-refuses-a-destination-under-a-symlinked-directory.md)).
It checks every existing directory strictly between `$HOME` and each
destination the run may touch: the planned ones, and the stated ones
that prune and uninstall remove. A link there fails the whole run,
naming the link and its target, because a write or a delete below it
lands in a tree another installer owns. A stated destination fails the
run too rather than being left, since leaving it would drop ownership
of a file dotcrate placed. `$HOME` itself may be a link. Restore runs the
same check. Status reports a planned destination under a link as
`INVALID` and goes on. A symlink at the destination itself is not this
case: `render` replaces it with a regular file after a backup, even
when the link's target holds the planned bytes, and status reports it
`DRIFTED` until then; `merge` refuses it.

### Install

```mermaid
flowchart TD
  compose[compose plan] --> validate[validate whole plan]
  validate --> lock[take machine lock]
  lock --> load[load state.json]
  load --> apply["apply each record in order<br/>equal → skip · absent → write ·<br/>differs → back up, then write"]
  apply --> prune["prune: stated but no longer planned<br/>→ uninstall semantics"]
  prune --> verify["verify: status over the same plan<br/>must be all OK"]
  verify --> save["save state.json<br/>(also on any earlier failure)"]
```

- **render** writes through a temp file and an atomic rename, so a
  failing renderer cannot truncate the previous file. The content hash
  is recorded in the install state. Install reports `OVERWROTE <dest>`
  when it replaced something that dotcrate did not write: a file it
  never placed, one edited since, or a link, which it names with its
  target. It says nothing about its own file that nobody edited. The CLI
  has its own words for this, from the [forecast](#forecast).
- **seed** copies only when the destination is absent. The entry is
  flagged as seeded, and nothing ever compares, overwrites, or removes it
  after that.
- **merge** applies every `merge` record of one destination in one
  read-modify-write; see [Merge](#merge).
- **Verify** re-derives every planned destination's bytes and compares
  them with disk. A write that returned without error does not count as
  success. Installed state that agrees with the plan does.

### Uninstall

Uninstall removes everything dotcrate placed on this machine, planned or
not. Ownership is proven from the install state, not from the repo,
and the state is per machine, so `dotcrate uninstall` from any config
removes what the installed config placed. It works in three steps:

1. every `merge` destination, planned or not: every owned path stated
   there goes, whichever owner wrote it, per [Merge](#merge);
2. the planned files, in reverse plan order;
3. the stated files the plan no longer names.

Settings go first, so no interruption leaves a registration (a hook's
settings entry) whose script or library is already gone. Each file
follows these rules:

| Destination | Action |
| --- | --- |
| hash matches the recorded hash | removed, with every parent directory it leaves empty, up to but not including `home` |
| drifted | backed up, left in place, reported |
| a symlink dotcrate did not place | left in place, reported; the entry goes |
| absent, or never stated | nothing |
| seeded | survives; only the state entry goes |

Prune during install applies the same rules to stated destinations the
new plan no longer names, also `merge` destinations before files. There
are two differences. Install's prune keeps a seeded file's entry,
uninstall drops it. And a planned record can be marked `Supersedes`: the
runtime loads every file in that directory, so a file an earlier install
placed there under another name goes even when it was edited, after a
backup and with a report. Otherwise the runtime would load both. The
Antigravity rule is the one such record; files dotcrate never placed
stay. A `merge` destination is never removed: its owned paths are, per
[Merge](#merge). After `dotcrate uninstall`, nothing dotcrate placed remains
except edited files, which are reported, and seeded files, which are
the user's.

Core cannot name a runtime's component directories, so removing the
last skill or agent definition also removes an emptied
`~/.<runtime>/skills/` or `~/.claude/agents/`; the next install
recreates it. A directory holding anything else, or one that is a
symlink, stops the climb.

### Restore

`Restore(repo, home, dest, generation)` writes one backup generation
back over a destination ([ADR 0006](../adr/0006-restore-writes-a-backup-generation-through-core-and-leaves-drift.md)).
The destination arrives in no record, so core checks it as `Validate`
would (absolute, under `$HOME`, outside the repo), then, under the
machine lock, requires an install-state entry that is not seeded. The
generation is a name from `Backups`, never a path. Core reads it before
backing up the current file, because that backup prunes to five and may
evict the generation being restored. Equal bytes write nothing. A
`merge` destination keeps its file mode, and a symlink there is
refused rather than replaced. Restore is whole-file even there: the
runtime's own keys go back to the generation's values too, and there
is no conflict re-read, so restore with no session open. The
install state is left alone, so the restored file reads `DRIFTED`:
install replaces it (backed up again), uninstall backs it up and leaves
it, and `Adopt` can make it source.

### Forecast

`Forecast` (`forecast.go`) says what `ApplyInstall` would do with every
destination of a plan and every one the install state holds: create,
replace, delete, release, nothing, or refuse, with the keys of a settings
file but never their values. `ApplyInstall` and `Forecast` decide through
the same functions (`renderAction`, `overwrites`, `removeAction`,
`previewMerge`, `linkedDir`, `placeFor`, `readable`). It writes nothing and goes on after a refusal,
so it names all of them. `Adopts` marks a file or a settings file of
which install starts to manage something as it is, and `LocalEdit` a file
whose replacement install reports as `OVERWROTE`. It cannot foresee a write that fails, such as on
a full disk or in a directory without write access: install then stops at
that record, and the earlier ones stay applied. `plan.Config.Added` holds a component that is
not in the config yet; its files are the only sources core accepts
outside the config.

### Import

`ApplyImport` (`import.go`) adds one component to a config. It is core's
only write there, and it is no plan record, since a plan's destinations
may never lie in the config. It validates the request by its text first:
the destination lies below a component directory, never `upstream/` or a
hidden one; every path is plain and relative; and no name is
secret-shaped. On disk, every directory down to the destination must be a
real one, and nothing may stand at the destination.

The files are streamed into `<config>/.dotcrate-import/`, with the size
and hash of each checked, and moved to the destination in one step. The
caller's `Unchanged` runs just before that step. A failure removes the
directory, so the config is as it was. A killed process can leave it
behind; nothing reads it, and the next import removes it, also one that
finds the component in the config already. `StageImport` runs the same
checks and the same copy into a directory outside the config, for a
preview. Files get mode
0644, or 0755 when the source is executable. The move never replaces a
file or a directory with content.

### Merge

A `merge` record (`merge|<owner>|<fragment>|<destination>|<format>`,
the format `json` or `toml`) owns
some keys of a JSON settings file that the runtime also writes to
([ADR 0003](../adr/0003-merge-operation-kind.md), [ADR 0004](../adr/0004-merge-detects-concurrent-runtime-writes.md)). Its
fragment is what you would paste into the file. It is the source file,
or, when the record names a renderer, what that renderer returns for the
config the plan was composed from
([ADR 0009](../adr/0009-a-merge-record-s-fragment-may-come-from-a-renderer.md));
the hook registration is built that way. Each **owned path** is
a JSON Pointer to a leaf of the fragment: objects recurse, and a scalar
or an array is owned whole, so an owned array is replaced, never
appended to. Several `merge` records may share a destination while no
owned path equals or prefixes another, segment by segment.

Install, per owned path, compares the current value with the desired
one semantically (canonical encoding, numbers as written):

| Current value | Action |
| --- | --- |
| absent | written |
| equal | nothing written; recorded (an equal value is adopted) |
| differs, hashes to what dotcrate last wrote | written (the source changed) |
| differs otherwise | file backed up, written, reported `OVERWROTE <dest>#<path>` |

A stated path no record wants any more (prune), and on uninstall every
stated path, whichever owner wrote it (an owner the plan no longer has
included), is deleted only while it still hashes to what dotcrate
wrote, after a backup of the file; an edited value stays and is
reported `DRIFTED <dest>#<path> left in place`, unless the fragment
now owns a parent of it whole: that write replaces it, and its
`OVERWROTE` report and backup cover the edit. A state entry left from a
whole-file install of the same path (a `render` placed it earlier) is
dropped on uninstall, the file untouched. A parent object dotcrate created
to hold an owned path (the state's `created` list) goes when a delete
leaves it empty, up the tree; a parent the file held before, or one the
runtime has put another key into, stays
([ADR 0015](../adr/0015-ownership-edge-cases-of-uninstall-arrays-and-seeds.md)).
The file is never deleted, and uninstall never restores the value dotcrate
overwrote at first install: the backup holds it. A destination the plan dropped that
fails the destination checks is left as it is, reported `INVALID <dest>
left in place`, and its state entry dropped, so it never blocks an
install or an uninstall. Uninstall also drops an edited path from the
state after reporting it, so the uninstall report is the one notice. Keys outside the owned set are never
read, compared, or removed.

**Formats** ([ADR 0016](../adr/0016-selected-key-merge-in-toml-edits-the-file-in-place-jsonc-is-not-merged.md)).
The fragment and the destination share the record's format, and all
records of one destination must share one. Both formats decode to the
same document model, so owned paths, the semantics above, the state
and the verdicts are one implementation; values compare by their
canonical JSON encoding, except that a value holding a type only TOML
has (a float, a date, a time) compares by its TOML text, so TOML `1`
differs from `1.0` and `nan` compares. The state records a
non-JSON format (`format`), so prune and uninstall read a destination
the plan dropped correctly. A TOML destination is edited in place
(`internal/core/toml.go`): a changed value replaces its `key = value`
span, keeping the key as written and a trailing comment; a new key goes
after the last key of the table that holds it, else under that table's
header, else in place of a deleted dotted line that defined one of its
parent tables (a fragment update that moves a key from `x.a` to `x.c`)
unless a remaining header lies inside the table that line rooted,
else before the first header (a root key) or under a new header at the
end, after one blank line unless the file already ends with one; a deleted key loses its line, and a header dotcrate created goes with
its table. A table dotcrate did not create that the file defined only
through the deleted line (`x.k = 0`) stays, written in its place as
`x = {}`, and a later add at any depth below it replaces that empty
inline table with dotted keys (`x.a.b = 1`). Values are written inline. The edited text must
decode to exactly the merged document, or the record fails and writes
nothing. A TOML file that does not parse, or that defines a parent of
an owned path as an inline table or an array of tables, is refused like
malformed JSON.

A JSON write re-encodes the file with sorted keys and two-space indent;
a TOML write edits only the owned lines. Either keeps the file's mode, and goes through a temp file. Once the bytes are
staged, core takes the backup (when one is due), then re-reads the
destination just before the rename; if the bytes changed (the runtime
wrote it) or it is no longer a regular file, the record fails with `merge conflict: <dest> changed during
install; re-run dotcrate install` and writes nothing. A backup taken for it
stays: it holds the bytes dotcrate read
([ADR 0004](../adr/0004-merge-detects-concurrent-runtime-writes.md)).
A runtime write landing between that re-read and the rename is still
lost: install with no session open.

`MergePreview` returns the bytes install would leave at a destination,
and `MergeChanges` compares them with the file per owned path, over
every merge destination the plan or the state names: `add`, `change`
(flagged when install reports `OVERWROTE` for it), `remove`, `leave`
(a dropped path whose value was edited), `remove-parent` (a parent
dotcrate created that the removal leaves empty), or `adopt` (the value is
equal, so nothing is written, but install records it as its own, and an
uninstall then removes it). Each change holds both values, the entries of a list
apart, and the name of every key inside them, by which an interface knows that a
value can be a secret. Neither writes nor
locks. `dotcrate install --dry-run` names them, and fails
when a planned destination cannot be merged, since install refuses it.

### Status

Status reports one verdict per record: `OK`, `MISSING`, `DRIFTED`, or
`STALE` (stated but no longer planned). Seeded files are never compared.
A `STALE` verdict also holds the `Action` that install takes on the file or
key, from the functions install itself uses: an unedited one is deleted, an
edited one stays and is no longer managed. A `DRIFTED` verdict on a file or
key that install wrote says what changed since: what is installed (`Edited`),
what the plan has for it (`Moved`), or both. A `MISSING` verdict on a key
that install wrote says that somebody took it out (`Removed`), as does the
`add` of `MergeChanges`. A verdict on a planned key says when a renderer builds
it (`Rendered`), as the one that registers hook components does. An `INVALID`
verdict on a destination below a linked directory names that link (`Link`).
A `merge` destination gets one verdict per owned path (`Key`), or a single
`INVALID` one when the destination is a symlink,
malformed, or holds a non-object where an owned path needs an object.
A verdict's line, as in the error when verify fails, is
`<code>|<owner>|<dest>[#<path>][|<reason>]`, without the action, the link
and what changed.
`dotcrate status` lists the non-`OK` verdicts per component and runtime,
after the check errors that block install and the vendored components
waiting for review (read from the facade, `cmd/dotcrate/status.go`). What a
component with an error or without an approval lacks is left out, since
that comes after it. For a clean, approved install it counts what is
installed. It exits zero whatever it reports; `dotcrate status --strict`
says the same and exits 1 when something needs attention. Whether a runtime
reads an installed file is not core's question: `dotcrate status
--runtimes` asks the adapters ([planning.md](planning.md#adapters)).

### Machine-local state

`core.StateDir` is `~/.dotcrate`.

| Path | Holds |
| --- | --- |
| `~/.dotcrate/state.json` | `home`, the home directory that every path in it starts with, and one entry per placed destination: content hash, the `seeded` flag, or, for a `merge` destination, `keys`: each owned path with its owner and the hash of the value dotcrate wrote, and `created`: the parent objects dotcrate created that still hold an owned path |
| `~/.dotcrate/backups/<mirrored path>/<UTC time>` | the five newest prior versions of each destination, mode 0600 (a settings file may hold secrets) |
| `~/.dotcrate/lock` | machine lock |
| `~/.dotcrate/skill-index.txt` | the shared plan's skill index, a managed destination like any other |
| `~/.dotcrate/repos/<hash of config path>.lock` | repo lock, one per config directory, symlinks resolved (`core.RepoLockPath`) |
| `~/.dotcrate/upstream-snapshots/<hash of config path>/<source>/<UTC time>_<pin>/` | each source's tree before the last five syncs that changed it, plus `<source>/.synced`, the fingerprint of its last successful sync (`core.SnapshotDir`; see [vendoring](vendoring-and-checks.md)) |
| `~/.dotcrate/source-history/<hash of config path>.jsonl` | what each source change on this machine did and why, mode 0600 (`core.HistoryPath`, `internal/history`, [ADR 0020](../adr/0020-source-history-is-a-machine-local-journal-that-authorizes-nothing.md)); no verb needs it |

The state is per machine, not per config: a machine has one installed
config at a time. `dotcrate install` from a second config prunes what the
first placed, as for any destination the new plan no longer names, and
the skill index lists the second config's skills only.

### Reading ownership

`ReadOwned` gives other packages a read-only view of the install state
(`ownership.go`): whether DotCrate placed a file and it is unchanged
(`File`), which recorded paths lie below a directory (`Placed`), and who
owns each key of a settings document (`Keys`, which returns JSON Pointers
and never values, and the recorded keys that are gone). It takes no lock and writes nothing. The facade's
[inventory](facade.md#inventory) is built on it.

### Locks

Locks use `flock(2)` on unix and `LockFileEx` on Windows. They are
non-blocking: a held lock fails fast, naming the holder's PID when an
exclusive holder has it. The
kernel releases a lock when its holder dies, so a crashed run never
blocks the next one. Lock files are never deleted.

| Command | Repo lock | Machine lock |
| --- | --- | --- |
| `init`, `update` | exclusive | — |
| `install --dry-run`, `check`, `status` | shared | — |
| `install` | exclusive, for the whole run (it may fetch) | exclusive, around the apply |
| `uninstall` | shared | exclusive, around the apply |
| facade `Restore` | shared | exclusive |
| facade `Save` | exclusive | — |
| `import`, `import <component>` | shared | — |
| `import --apply` | exclusive | exclusive, around the copy |

Locks are always taken repo first, then machine. Readers of `upstream/`
can run side by side, but never alongside a half-done fetch. Processes
other than `dotcrate`, such as a runtime saving its own files, are not
covered by these locks.

## Failure behaviour

- **Invalid record**: blocks before any mutation.
- **Unreadable `state.json`** (one that is not a regular file, such as a
  FIFO, or is over 64 MiB, too): install, uninstall, and status block
  before any mutation.
- **Copied or renamed home**: the paths in `state.json` are absolute, and
  `home` says which directory they start with. When that is not the current
  home, every verb reads them as paths below the current one, so a copy
  changes only its own files. v0.3.0 and older wrote no `home`, but they
  placed the skill index before anything else, and its path shows the home
  (`state.oldHome`). A state that names a file outside its home blocks like
  an unreadable one. Backups keep the path that the home had, so `Backups`
  and restore do not find those from before a copy or a rename.
- **Lock held**: blocks before any mutation and names the holder.
- **Record fails mid-apply**: blocks. Earlier records stay applied, and
  the state is saved, so it matches what is on disk.
- **Verify disagrees** ("Installed, but 1 file is not as planned"): blocks and
  names the files. Placed files stay. Another program can have written there
  meanwhile, so run `dotcrate install` again.
- **Drift on uninstall or prune**: the file is backed up and left in
  place, or removed when a planned file supersedes it. The command
  reports it and still succeeds.

The full table is the [failure matrix](README.md#failure-behaviour).

### Recovery

Normal commands never repair anything. Recovery is a separate, explicit
step. The words in quotes are those of the command line. The terminal and
browser interfaces show the words of core, which follow when they differ.

- **"~/.dotcrate/state.json cannot be used"** (it is damaged, or it names a
  file outside its home; core: "state …/state.json: …"): move it aside and
  reinstall:
  `mv ~/.dotcrate/state.json ~/.dotcrate/state.json.$(date +%Y%m%dT%H%M%S).bak && dotcrate install`.
  Planned destinations are re-adopted: identical bytes are kept, and
  differing ones are backed up and replaced. Destinations that only the
  lost state named become foreign and stay put. The `.bak` file lists
  them.
- **"a link to …, replace it with a regular file"** (a settings file is a
  link; core: `INVALID`, "is a symlink"): replace the link with a regular copy
  (`cp "$(readlink -f F)" F.tmp && mv F.tmp F`), stop whatever
  managed the link from managing it, then install. `install.yml` is
  shared through git but the link is per machine, so do this on each
  machine before the commit adding `settings:` reaches it. Owned values equal
  to the file are adopted without a write.
- **"not valid JSON", "not valid TOML", "not one valid JSON object" or "does not
  hold a JSON object"** (a settings file): fix the file, or move it aside.
- **"env must be an object to hold env.A, which your config sets"**, and the same
  for a table in a TOML file (core: "holds a non-object at", "as an inline
  table", "as an array of tables"): change that key in the file, or take the
  other one out of the settings file of your config.
- **"stays as it is, no longer managed"** (the config dropped a settings file
  that DotCrate could not read; core: `INVALID ... left in place`): its hook
  entries stay while their scripts are removed. Fix the file, then remove
  those entries by hand.
- **"a file, DotCrate needs a directory there"** (core: "is a file, and …
  needs a directory there"): move the file away, then install.
- **"a link to …, DotCrate needs a real directory"** (a directory on the way
  to a destination is a link; core: "is a symlink to"): another installer
  manages that directory.
  `dotcrate import` lists each such link, and the command that removes the
  ones of `npx skills`. Hand any other over as below, then install.
- **Handover from an installer that makes links.** On a machine that such
  an installer set up, `~/.claude/settings.json`, `CLAUDE.md`, `agents`
  and `hooks` can be links into its own tree. Never let two installers
  manage one path. Per destination, in this order: agent definitions,
  instructions, the settings file, hooks.
  1. Make the other installer stop managing the destination first.
     Otherwise it can link it again.
  2. Replace the link. A linked file that a `render` record places
     (`CLAUDE.md`) needs nothing: install replaces the link with a
     regular file and takes a backup. A linked settings file is copied
     in place, from its directory: `F=settings.json; cp
     "$(readlink -f $F)" $F.tmp && mv $F.tmp $F` (as for a settings file
     above). A linked directory is replaced by hand, from
     its parent: `D=agents; cp -R "$(readlink -f $D)" $D.tmp && rm $D &&
     mv $D.tmp $D`. The copied files stay; dotcrate places its own beside
     them and replaces one with a planned name after a backup.
  3. Run `dotcrate install`.

  To keep a link instead, drop every component under it from
  `install.yml`. Files dotcrate placed there earlier are still stated, and
  the guard refuses them too: replace the link with a real directory,
  run `dotcrate install` to prune them, then put the link back. There is no
  opt-out (ADR 0010). `TestHandoverRunbook` runs these commands.

  After the settings file is handed over, the hook registrations the
  other installer wrote stay in it as keys dotcrate does not own, until hook
  components take them over. Skills need no step: both installers fill
  `~/.claude/skills`, each touching only its own entries. A skill moves
  by adding it to the config and dropping it from the other one; a name
  both installers hold is a linked directory, which the guard refuses.
  Replace it as step 2 does for a linked directory.
  `TestImportScenarios` pins what install does with these and other
  starting points.
- **`merge conflict: <dest> changed during install`**: the runtime
  wrote the file mid-install. Rerun `dotcrate install`, ideally with no
  session open.
- **"lock held by PID N"**: if N is running, wait for it. If N is gone,
  nothing needs doing, because the next run proceeds. Never delete the
  lock file.
- **Need an earlier version of an installed file**: in the TUI, pick
  the backup on the Status tab with `[` or `]` and press `b`; the file
  it replaces is backed up first. Without the TUI, copy the file back
  from its mirrored directory under `~/.dotcrate/backups/` (newest last
  in sort order). Either way the restored file counts as drift, and the
  next install replaces it, so adopt it (own components) or carry the
  change into the repo if it should last.
- **`dotcrate update` or install's fetch failed or interrupted**: `upstream/` and
  `dotcrate.lock` may be half-written.
  - With git: `git stash push --include-untracked -- upstream dotcrate.lock`
    returns both to the last commit and keeps the partial state in the
    stash for inspection.
  - Without git: delete the half-written `upstream/<source>/` and rerun
    `dotcrate install`, which fetches a source whose directory is missing and
    rewrites it to what `dotcrate.lock` pins. If the lock itself is unreadable, `dotcrate update`
    re-resolves every ref; review its report as for any update. There is
    no record of the previous pins to return to (ADR 0005).

  Either way, `dotcrate check` must then pass.

## Known limitations and deferred work

- `merge` owns arrays whole. Entries the runtime adds to an owned
  array read as `DRIFTED`, and the next install overwrites them after a
  backup. Owning some entries of an array needs an identity rule and is
  deferred until a concrete array needs it (ADR 0015).
- `merge` takes strict JSON and TOML; JSONC is not merged (ADR 0016).
  New TOML lines follow dotcrate's layout, not the user's alignment, and an
  owned path under a non-empty inline table or an array of tables is refused
  rather than rewritten. A table header stays when its keys go unless
  dotcrate created the table itself: a header the user wrote, or one dotcrate
  added for a table that existed only through a sub-table, is left
  empty, as an emptied JSON parent is. A state written before ADR 0015 records no
  created parents, so those parents stay as `{}` when emptied. A JSON
  write re-encodes with sorted keys, so the file's own key order is
  lost; an order-preserving encoder only matters if someone diffs the
  file.
- `dotcrate status` exits zero whatever it reports; `dotcrate status --strict`
  exits 1 when something needs attention, for scripts and CI.
- A failed install is not rolled back. Earlier records stay applied and
  recorded, and rerunning install converges.
- Managed destinations must live under `$HOME`, outside secret-shaped
  paths.

## Further exploration

- `internal/core/core.go`: `Validate`, `ApplyInstall`, `ApplyUninstall`,
  `Status`; `internal/core/restore.go`: `Restore`.
- `internal/core/core_test.go`: backup, replace, and restore round
  trips per kind; fail-closed validation; the runtime-name grep.
- `internal/flock/`, `cmd/dotcrate/repolock_test.go`: lock semantics,
  including takeover after a killed holder.
- `cmd/dotcrate/hermetic_test.go`, `cmd/dotcrate/verify_test.go`: end-to-end runs
  and verify-after-install.

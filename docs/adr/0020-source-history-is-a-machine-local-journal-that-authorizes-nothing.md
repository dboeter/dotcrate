---
status: accepted
---

# Source history is a machine-local journal that authorizes nothing

Accepted 2026-12-17.

People want to know which revision of a source they moved from, when, what
it changed and why. Two records exist, and neither answers that.
`dotcrate.lock` holds the current pin only. The approval ledger
`dotcrate.vetted` holds digests a person approved (ADR 0012), and its format
must stay readable for an old `rig`.

## Decision

Every run that changes a source, or tries to and fails, adds one record per
source to a **source history**.

- **Place.** `~/.dotcrate/source-history/<hash of config path>.jsonl`, in the
  state directory, beside the upstream snapshots and under the same key.
- **Format.** One JSON object per line, with a version in `v`. A reader
  skips a line it cannot parse, or one of another version, and counts it. A
  writer keeps those lines.
- **Content.** The time, what ran, how it ended, the pins before and after,
  each changed component, the approvals that run wrote, the reason if one was
  given, and the error if it failed. The pins and components come from the
  files on disk before and after the run, so a run that failed halfway is
  recorded by its effects.
- **A changed ref counts.** `dotcrate update --ref` can name the commit that
  is already pinned. The record then shows the old and the new ref.
- **No text of other programs.** A source's URL can hold a password or a
  token, and vendir and git print URLs. So a record holds no URL and nothing
  that vendir, git or the system printed. For a failure it holds DotCrate's own
  words only: the step, the exit status, and one cause of a fixed list such as
  "the server refused access (HTTP 403)" or "ref or commit not found". An
  unknown cause reads "see the output of the run". Names, refs and full or
  shortened commit ids come from the config; anything else in the place of a
  commit is left out. A reason is kept as typed. The person who runs the
  command still sees the whole output, which lives in memory only. The same
  rule applies to run reports and job results if one is ever stored.
- **Postponements too.** Putting off a proposed revision is a decision about a
  source, so it is a record of its own: the pins proposed, and the reason. It
  ends when a record shows the source at those pins. Retention that drops this
  proof drops the postponement too. It
  is the one thing DotCrate reads back, to say "postponed" instead of "update
  available". Losing it only brings the update up again.
- **No authority.** A record holds no digest, and no gate, plan or approval
  reads it. Only the ledger approves. Only the lock file pins.
- **Retention.** Per source: the newest 50 records and, counted apart, the
  newest 10 runs that failed and changed nothing, and the newest 10
  postponements. A remote that stays down therefore cannot push out real
  changes.
- **A bad file is no history.** Every command reads the file under the repo
  lock. DotCrate refuses one that is not a regular file or is over 4 MiB or 10,000
  lines, and skips a line over 256 KiB. The history then reads as missing, and nothing else
  is refused. A writer drops the oldest lines to stay below the limits, which
  leave room for the full retention of more than a hundred sources.
- **Failure to write.** A record that cannot be written is a warning. The
  change it describes has happened, so failing the run would misreport it. A
  postponement is nothing but its record, so there the failure is an error.

## Why not in the config directory

The history says what happened **on this machine**, failed runs included.
Another machine that pulls the config did not do those runs.

- The config directory holds only what the operator decided and wants to
  share. `dotcrate` writes no state there (ADR 0005). A failed check of a
  remote is state.
- A shared file would conflict in Git whenever two machines update.
- A reason is a private note. Writing it to a file that is committed and
  pushed would publish it without asking.
- A config in Git already shares the history of its pins, and a commit
  message is the place for a reason that others should read.

## Consequences

- A second machine starts with an empty history. So does a config that moves
  to another path, because the key is a hash of the path, as it is for
  snapshots.
- A pin can move without a record: a `git pull`, an old `rig`, a hand edit,
  or a crash between the sync and the record. DotCrate compares the newest
  record with the lock file and says so. It does not invent a record.
- Deleting the history is safe. Pins, approvals and installed files stay.
- An old `rig` ignores the directory. The history alone does not make a state
  directory "in use"
  ([dotcrate-upgrade.md](../plans/dotcrate-upgrade.md#state-directory)), so it
  can never cause the conflict between two state directories.

## Considered options

- **More fields in `dotcrate.vetted`.** An old `rig` refuses a ledger line it
  cannot parse. It would also tie an explanation to an authorization.
  Rejected.
- **One file per record.** It needs no rewrite for retention, but a listing
  then opens hundreds of files, and the repo lock already serializes writers.
  Rejected.
- **A record written before the run as well**, to show a crash. The
  comparison with the lock file already shows that the pin moved without a
  record. Rejected until that proves too little.
- **Store the error after removing credentials from it.** This was built
  first. A filter has to know every form of a secret: raw, decoded, encoded,
  with invalid UTF-8, with a slash in it, in another entry of `sources.yml`. It
  missed some of them, and it garbled the text when a secret was a common word.
  A fixed list cannot leak what it does not contain. Rejected.

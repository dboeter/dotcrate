---
status: accepted
---

# Install refuses a vendored component whose digest is not approved

Human review of what changed in `upstream/` is the only security gate
([trust boundary](../architecture/vendoring-and-checks.md#trust-boundary)),
and nothing records that the review happened or makes install wait
for it. Today unreviewed upstream content reaches the runtimes on
three paths: `dotcrate lock` after a ref bump, or a `git pull` that moves
the lock, followed by `dotcrate install` or `dotcrate up`; `dotcrate add` followed by
`dotcrate install`; and `dotcrate up` on a config without `dotcrate.lock`, which
runs lock, check and install in one command. Check is no review: its
gates are structural, and install does not run them at all. A config
that is not in git (ADR 0005) has no record of a review. And
`dotcrate.lock` pins one commit per source, while install reads the
files under `upstream/`, so a hand edit there still matches the pin.
The content hash that
[vendoring-and-checks.md](../architecture/vendoring-and-checks.md#known-limitations-and-deferred-work)
defers "until such an edit slips through" is built now, because the
paths above let unreviewed content through without any hand edit.

So DotCrate keeps an approval ledger, `dotcrate.vetted`, in the config
directory beside the lock. Each entry approves one digest: a hash over
the files of one vendored component as they are in `upstream/`.
`dotcrate vet [<origin>/<name>]` shows the operator what changed, the
operator approves, and DotCrate writes the entry. Install refuses a
selected vendored component whose digest has no entry.

- **The digest is the key.** It is SHA-256 over the component's files,
  sorted by the bytes of their UTF-8, slash-separated path relative to
  the component. Each file adds its path, a NUL byte, its length in
  bytes as decimal ASCII, a NUL byte, and its content. The entry names
  this format `sha256-v1`. A skill's or hook's paths are relative to
  its directory; an agent definition's one path is its file name.
  Executable bits are not in it: install writes every file as 0644,
  and the bit does not survive on every platform or in an upstream
  snapshot. The entry also holds the origin, the name, the pin and the
  date as a record; DotCrate checks none of them. An approval therefore
  survives a pin move that leaves the files alone, a component
  vendored from two sources is approved once, and an override rename
  changes nothing.
- **Vendored goes by path, not by origin label.** A component is
  vendored when it was found under `upstream/`, or when its directory
  or any file in it resolves into `upstream/`. A `skills/` that links
  into `upstream/` makes discovery call vendored content own, and an
  own hook's `HOOK.md` could link into `upstream/`; both count as
  vendored. Other components need no approval.
- **A vendored component must be plain files inside `upstream/`.** The
  gate refuses one whose directory resolves outside `upstream/` (a
  source can ship its `skills/` as a link), or that holds a symlink or
  any other non-regular file, checked without following links. This
  holds approved or not, and computing the digest fails the same way,
  so `dotcrate vet` cannot approve such a component either. Install does
  not run the junk gate, and DotCrate reads some files by following links
  (`HOOK.md`, which becomes the hook's registration), so without this
  a link could change what installs while the digest stays the same.
- **The ledger is a config file, like the lock, and append-only.** DotCrate
  writes it, and it records a decision of the operator. One line per
  approval; DotCrate appends and never removes or reorders. When it reads
  the ledger it accepts lines in any order and duplicate digests, so a
  git conflict between two machines resolves by keeping both sides. A
  missing ledger reads as empty. A line that does not parse fails the
  read, and `check`, `vet`, `install` and `up` all refuse. DotCrate itself
  needs no git for it (ADR 0005).
- **One gate function, called on every install path.** The ledger
  reader, the digest and the gate live in a package below both
  `internal/app` and `internal/check`, so check can warn with it.
  The CLI's install and `up` (`cmd/dotcrate`) and the facade's run (the
  TUI) each call it before `core.ApplyInstall`, and a test proves all
  three refuse. Core stays free of component knowledge. If one has no
  entry, the run fails before any runtime mutation and names each such
  component. For `dotcrate up` the fetch before it may already have changed
  the lock and `upstream/`; the refusal comes after that and before
  install. Plan, status, check and uninstall need no approval.
- **`dotcrate vet` is a config writer, in two steps**, as browse and add
  are in the facade. Showing a component takes the shared repo lock
  and returns its diff, findings and digest. Approving takes the
  exclusive repo lock, computes the digest again, refuses if it differs
  from the one the operator saw, and appends the entry. No lock is
  held while the operator reads. For each component it
  shows the diff and the findings of the existing check gates for
  that component, computed fresh each time. With no argument it walks
  every selected vendored component that has no approval, one at a
  time. No flag approves a component without showing it.
- **The diff needs an approved base.** `dotcrate vet` finds the component
  in each kept upstream snapshot by its resolved path under
  `upstream/<source>/`, and diffs against the newest snapshot whose
  digest for that component is in the ledger. If none is, it shows the
  whole component. A snapshot stores a symlink as a `symlink:<target>`
  file, so a snapshot qualifies when the bytes it stores match approved
  content, whatever the original tree held. That only picks the diff
  base; the gate always hashes the live `upstream/` tree. Snapshots
  exist only on the machine that ran fetch
  or lock, so after a `git pull` or on a second machine the first vet
  usually shows the whole component.
- **`dotcrate check` warns** about each selected vendored component that has
  no approval, so the operator learns of it before install refuses.

| Store | Place | Holds | Travels with the config |
| --- | --- | --- | --- |
| `dotcrate.lock` | config directory | the commit each source is pinned at | yes |
| `dotcrate.vetted` | config directory | the digests the operator approved | yes |

## Consequences

- **The gate is still the operator's review.** The ledger records it
  and install enforces it. An approved component is not a safe
  component.
- **One approval counts on every machine the config reaches**, as long
  as the files arrive byte for byte. A config that is synced carries
  the ledger with it; one that is not gives each machine an empty
  ledger, and copying the file works. A git checkout that converts
  line endings changes the bytes, and so the digest; a config in git
  should mark `upstream/` as `-text` in its `.gitattributes`.
- **One unapproved component blocks every install**, also one that
  only changes an own component, until the operator approves it or
  deselects it in `install.yml`. In return, nothing that is installed
  changes or is pruned while a new pin waits for review.
- **The ledger does not stop a process on the same machine.** A
  process that can write the config directory can add a line. It can
  also write the runtime's directories directly, so DotCrate does not try
  to prevent this. In a synced config such a line reaches every
  machine, so read the ledger's diff before a commit.
- **The ledger only grows.** An approval for content no longer
  vendored stays as a line. That costs bytes, not safety: a digest
  approves exact content and nothing else.
- **`dotcrate lock` still moves pins without an approval.** The lock says
  which commit the config tracks. The ledger says which content the
  operator accepted.
- **`settings:` and `instructions:` are not covered.** `install.yml`
  may point either at a file under `upstream/`. The gate covers
  components only, so such a file installs without an approval.
  Review it as part of the upstream diff.
- **An existing config starts with nothing approved.** The first
  install after this ships refuses every selected vendored component
  until `dotcrate vet` has walked them. With many components the operator
  is tempted to approve without reading. DotCrate cannot prevent that; it
  only refuses to make it a single keystroke. Vetting after every
  sync keeps later diffs small.
- **Docs to change when this is built.** `dotcrate vet` joins the commands
  that write config files and take the repo lock (GLOSSARY,
  architecture README, the CLI usage text). The failure matrix gains
  the install refusal, the non-regular-file refusal, the
  malformed-ledger refusal and the check warning. The deferred content
  hash in `vendoring-and-checks.md` and in the architecture README's
  "Deliberately deferred" list is this digest, and the trust boundary
  section names the ledger. `facade.md` gains vet and the gate in run.

## Considered options

- **Key the entry on source, path and commit** (the first proposal).
  Every upstream commit moves the pin, so every component of a large
  repository needs a new approval on each bump, also when its files
  did not change. Rejected.
- **Keep the ledger under `~/.dotcrate/`.** Each machine then vets
  everything again, and the user cannot choose to sync it. Rejected.
- **A sorted ledger that DotCrate rewrites, or one file per approval.** A
  sorted file still conflicts when two machines add lines at the same
  place, and rewriting it loses lines on a bad merge. One file per
  approval never conflicts, but scatters a decision record over many
  files. An append-only file that tolerates order and duplicates is
  enough.
- **Share approvals between users** through a server or a published
  feed. One user then trusts the judgement of another, and it needs
  infrastructure. Not built.
- **Skip the unapproved component and install the rest.** The plan
  describes the complete desired state, so a skipped component is
  pruned, or core needs a new state for a destination it neither
  writes nor removes. Rejected for now.
- **Make it a `dotcrate check` gate only.** `dotcrate install` does not run the
  check gates, so the refusal belongs in install's own gate. Check
  only warns.
- **`--allow-unvetted <name>`.** It is a second way past the review,
  and the install state holds destinations, not components, so
  recording it needs a new state schema. Deselecting the component in
  `install.yml` already lets install go ahead. Rejected.
- **A bulk flag that approves everything at once.** It turns the
  first run after this ships into one keystroke with no reading.
  Rejected.
- **Store a risk tier and declared capabilities per entry.** Upstream
  components declare no capabilities, so a scan must derive them, and
  nothing enforces them when the runtime runs. A "prose only" tier
  also suggests a light review, while the prose of a skill instructs
  a runtime that can run commands. Not stored. Hook scripts stay the
  first thing to read, as the trust boundary says.
- **Let a scanner or a model review approve.** The content under
  review can address its reviewer. Findings add to what the operator
  reads; they never approve. Rejected.
- **Run a model pass or a cloud scanner.** A model gives different
  findings on the same content. A cloud scanner sends the content of
  the config to a service and needs an account. Not run.

Deferred, not rejected:

- **New content rules** (hidden text such as zero-width characters,
  bidirectional controls and Unicode tag characters; long encoded
  strings; wiring facts such as a hook's event and command or an agent
  definition's tools and permission mode). They belong in the check
  gates, where `dotcrate check` and `dotcrate vet` both show them, and need no
  ADR.
- **A findings cache and rule versions.** The check gates are fast and
  deterministic, so `dotcrate vet` computes findings each time. A cache
  earns its place only with slow external scanners.
- **External scanners** such as Cisco `skill-scanner` and Semgrep, run
  when on the `PATH`, offline, read as SARIF. They make findings
  differ between machines, and rules that ship with DotCrate need upkeep,
  while findings decide nothing. Add one when the check gates miss
  something it catches.
- A waiting period for young commits, an alert when a pinned commit is
  no longer reachable from its ref, reputation signals of the source
  repository, and a scheduled scan of everything already approved.

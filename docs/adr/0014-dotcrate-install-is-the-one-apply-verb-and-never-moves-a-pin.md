---
status: accepted
---

# `dotcrate install` is the one apply verb and never moves a pin

Superseded by [0024](0024-the-dry-run-lists-what-changes-and-verbose-adds-the-plan.md) for what the dry run prints.

[ADR 0001](0001-naming-family.md) kept `dotcrate up` (fetch, lock when the
lock is absent, check, install) beside a plain `dotcrate install` that ran no
check, plus `dotcrate fetch` and `dotcrate plan`. Users could not tell which of
the two apply verbs to run, and the shorter name was the less safe one.
So `up`, `fetch` and `plan` are gone, and `dotcrate install` does the whole
apply, in this order:

1. **Refuse without a lock.** When `sources.yml` declares a source and
   `dotcrate.lock` is absent, install refuses and names `dotcrate update`.
   `up` resolved refs in this case, which let content nobody reviewed
   reach the runtimes in one command (ADR 0012 lists it as a path).
   `dotcrate update` stays the only command that moves a pin.
2. **Fetch only when `upstream/` is out of sync.** It runs vendir when
   a declared source has no directory under `upstream/`, or when this
   machine synced the source before and its `sources.yml` entry or its
   files changed while its pin stayed (a hand edit, an edited
   `includePaths`). A committed tree is otherwise used as it is: on a
   fresh clone, and after a `git pull` that moved the pin together with
   its tree. Both then install without network. That is safe because
   the approval gate hashes the tree on disk, not what vendir would
   fetch. The cost: a pulled lock whose `upstream/` was not committed
   with it installs the old tree under the new pin.
3. **Check the selected components.** The gates that read the manifests
   run, and the gates that read component files run on every component
   `install.yml` selects for some runtime. A component nothing selects
   never installs, so its errors stay in `dotcrate check` and block nothing.
4. **The approval gate, then compose, validate, apply and verify**, as
   before.

`dotcrate install --dry-run [--explain]` replaces `dotcrate plan`. It prints the
plan on stdout, fetches nothing, and fails when install would refuse.
An old verb prints its replacement and exits 2; there are no aliases,
as ADR 0001 asks. The rest of ADR 0001 stands: flavour on nouns, plain
verbs on commands.

## Considered options

- **Keep the name `up` and drop `install`.** `uninstall` pairs with
  `install`, and `up` would have needed `down`. Rejected.
- **Always fetch, as `up` did.** That needs network on every install
  with a declared source, also when the tree is committed. Rejected.
- **Gate every component, as `up` did.** One broken component that no
  runtime uses then blocks every install. Rejected.

---
status: accepted
---

# `dotcrate add` pins the browsed commit and fetches instead of locking

`dotcrate add` must vendor a new source without disturbing the others, and
must vendor what the operator reviewed while browsing. `dotcrate lock`
re-resolves every ref in `sources.yml`, so running it after an add
would also move every other source's pin. A ref like `main` can also
move between the browse and the lock. So `Add` writes the new
`sources.yml` entries, pins each one in `dotcrate.lock` at the commit
`Browse` checked out (a sha-only entry), and runs fetch (`vendir sync
--locked`). It keeps the lock vendir writes, which completes the new
entries and moves no existing sha (vendir may relabel their describe
text). If the fetch fails, the add is undone: both manifests get their
previous bytes back and `upstream/` is fetched back to them. `dotcrate lock` stays the only
command that moves an existing pin; `dotcrate add` only adds new ones.

## Considered options

- **Write the entries, then run `lock`** (the roadmap's design). This is
  simpler, but the change report mixes the new source with unrelated pin
  moves, and what lands may not be the commit that was browsed.
- **Stage the entries as a facade edit and let the operator save and
  lock.** Same pin churn, plus a window in which `sources.yml` declares a
  source the lock does not pin, which the lock-coherence gate rejects.

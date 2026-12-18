---
status: accepted
---

# Ownership edge cases of uninstall, arrays and seeds

The central configuration vision left four ownership questions open
before more runtimes get settings. We settle them as follows. Uninstall
keeps removing a hook's scripts when the user edited its registration.
Uninstall deletes owned values and never restores what DotCrate overwrote,
but it now removes the parent objects DotCrate created once a delete leaves
them empty. Arrays stay owned whole. `seed` stays a core kind that no
manifest key exposes. Each choice keeps core free of cross-record links
and secrets in the install state, and each can be revisited once a real
configuration needs more.

## Decisions

1. **A drifted hook registration on uninstall.** When the user edited an
   event that a hook registration owns, uninstall leaves that value,
   reports `DRIFTED <dest>#<path> left in place`, and still removes the
   hook's scripts. The edited entry then calls a missing script. We keep
   this. Keeping the scripts would need a link from a `merge` key to the
   `render` records it calls, a plan concept core does not have.
   It would also leave files that no state entry owns, so nothing would
   ever remove them. The report names the entry to delete by hand.
2. **Merge uninstall: baseline and empty parents.** Uninstall and prune
   delete an owned value that still hashes to what DotCrate wrote. They never
   restore the value DotCrate overwrote at first install. That value is in
   the backup that install took (`OVERWROTE` names it), and restore
   brings it back on request. Recording it in `state.json` would copy
   settings, which may hold tokens, into a file that is not kept private.
   Restoring it on its own could also bring back a value the user has
   since moved past. Parents are new: the state now records, per
   destination, the parent objects DotCrate created to hold an owned path
   (`created`). A delete that leaves such a parent empty removes it, up
   the tree. A parent the file already held, or one the runtime has
   since put a key into, stays.
3. **Arrays are owned whole.** An owned array is replaced, never appended
   to. Entries a runtime adds read as `DRIFTED` and are overwritten after
   a backup. Owning single entries needs an identity rule per array (a
   key field, a position, a hash), and each runtime's arrays differ.
   That waits for a concrete array that needs it. A hook registration on
   Antigravity already gets per-hook ownership through named groups.
4. **No `seed` key in `install.yml`.** Core keeps the `seed` kind, and
   tests use it, but no adapter emits it and no manifest key selects it.
   A seeded file is user-owned forever after its first copy, so it does
   not manage shared preferences, and presenting it next to `settings:`
   would suggest it does. We will add a key when a migrated configuration
   needs a default copied once.

## Considered options

- **Keep the scripts of a drifted registration.** Rejected, as above:
  it needs cross-record ownership and leaves unowned files.
- **Restore the pre-DotCrate value on uninstall.** Rejected: it puts settings
  values in the state and can bring back stale values. The backup covers
  the need.
- **Leave every emptied parent (`{}`), as before.** Rejected: a hook
  registration left `"hooks": {}` or an empty Antigravity group behind
  after uninstall. That is harmless, but it is still content that DotCrate
  wrote and then left in place.
- **Entry-level array ownership now.** Deferred: there is no identity
  rule that fits every runtime, and no configuration needs it yet.

## Consequences

- `state.json` entries for a `merge` destination may carry `created`.
  An older state has none, so parents created before this change stay
  in place when emptied, as they did before. An older `dotcrate` that saves
  the state again drops the list, with the same harmless result.
- After `dotcrate uninstall`, a settings file that DotCrate created holds `{}`,
  and one it merged into keeps only the runtime's keys and the parents
  that existed before.
- An array that a runtime appends to cannot be shared yet. Leave it out
  of `settings:`.

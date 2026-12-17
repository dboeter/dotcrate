---
status: accepted
---

# `merge` detects concurrent runtime writes

ADR 0003 accepted that a runtime write to a merged settings file between
`merge`'s read and its rename is lost (last writer wins), mitigated only
by advice to install with no session open. We now require `merge` to
re-read the destination just before the rename and fail the record with
a conflict when the bytes changed, so most lost updates become reported
ones; the remaining re-read-to-rename gap stays a documented limit,
because closing it needs a lock the runtime would have to take. This
supersedes only 0003's concurrency consequence; the rest of 0003 stands.
Design: `docs/plans/selected-key-settings.md` §Concurrency.

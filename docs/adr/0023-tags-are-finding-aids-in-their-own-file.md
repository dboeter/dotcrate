---
status: accepted
---

# Tags are finding aids in their own file

Accepted 2026-12-17.

A [trial on the migrated library](../research/library-tags-trial.md) found
that tags answer questions about a subject ("which hooks protect me?")
better than the text search. It also found that tags fail silently when some
components have none. This ADR decides where tags live and what they may do.

## Decision

- **Place.** Tags live in `tags.yml` in the config directory, beside the
  manifests. The file maps a component's ID, `<type>/<origin>/<name>`, to a
  list of tags:

  ```yaml
  tags:
    skills/own/release-notes: [writing]
    hooks/own/secret-scan: [safety]
  ```

- **Power.** A tag helps a person find a component and does nothing else. No
  plan, digest, approval, check, selection or runtime file depends on one. A
  `tags.yml` that cannot be read is reported and blocks nothing.
- **Writing.** Saving the tags of a component writes the file at once. Tags
  are not a staged edit, because they change no manifest.
- **Upkeep.** The tag filter always offers **No tags** with a count, so a
  component that nobody tagged is never lost without a sign. An entry whose
  component is gone or renamed is shown until the person removes it. DotCrate
  never guesses the new name.

## Considered options

- **In the component's frontmatter.** A vendored component lives in
  `upstream/`, which nobody edits by hand, and a tag there would change the
  digest that a person approved.
- **In `install.yml`.** Tags would then go through the code that decides what
  installs, and through the install diff.
- **In the state directory, per machine.** The tagging work would be lost with
  the machine, and lost when the config directory moves.
- **A preset** ([ADR 0022](0022-a-preset-names-one-skill-selection-that-runtimes-share.md)).
  A preset names what a runtime gets. It holds skills only and changes the
  plan. A tag describes what a component is for. A tag must not select,
  because tagging a component would then install it.
- **Fixed or suggested tags.** DotCrate would need to judge what a component is
  for. The words are the person's own.

## Consequences

- A config in Git carries its tags to every machine, and tags change in the
  same history as the components. Anyone who receives the config can read them.
- An older binary, `rig` included, does not read `tags.yml`.
- An override keeps the tags, because the ID holds the shipped name. Renaming
  a component's directory or its source loses them until a person tags it again.

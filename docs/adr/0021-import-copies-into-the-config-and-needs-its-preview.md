---
status: accepted
---

# dotcrate import copies into the config and needs its preview

Superseded by [0026](0026-an-import-may-take-a-copy-that-npx-skills-manages.md) for a copy that `npx skills` manages.

Someone who comes to DotCrate already has skills and agent definitions in
their runtimes' directories. Bringing them over by hand means comparing
trees, finding links of another installer, and knowing what the next
install will overwrite. `dotcrate import` does the comparison and the
copy, for one component at a time.

## Decision

- **A verb of its own.** `dotcrate add` fetches from git, writes to
  `upstream/`, pins a commit, needs an approval and acts at once when a
  component is picked. An import reads a runtime's directory and makes
  the component the user's own. One verb for both would have two
  destinations and two defaults. `import` is a plain verb, as
  [ADR 0001](0001-naming-family.md) asks.
- **The dry run is the default, and the only way in.**
  `dotcrate import <type>/<name>` writes nothing and prints the ID of the
  preview. `--apply <ID>` copies exactly what that preview showed. The ID
  covers the files, their owner, the paths in every runtime and the
  selection in `install.yml`, so a change after the preview stops the
  import.
- **The preview asks the install.** It plans and checks the config as it
  would be after the import, with the planners, gates and rules that
  `dotcrate install` uses. A first version predicted the install with
  rules of its own, and promised to keep files that the install deleted.
- **It writes only the component, and never installs.** `install.yml`
  stays as it is. The preview says which runtimes the next
  `dotcrate install` will write to.
- **Only a copy nobody else claims.** A link, a copy that DotCrate placed
  or placed in part, one that was not read in full, and a form that a
  runtime translated are refused with the reason. The user decides
  between copies that differ, with `--from`. An import never overwrites.

## Considered options

- **`dotcrate add --from <runtime>`.** No new verb, but see above.
- **`--yes` instead of an ID.** Shorter to type. It would import whatever
  stands there when the second command runs, which nobody has seen.
- **Follow another installer's links.** It would save a step, but a
  linked tree can change or disappear under the import, and the path
  still belongs to the other installer afterwards.
- **Convert a runtime's own agent definitions back.** The translation
  loses keys in both directions. The listing names them instead.
- **Select the component in `install.yml` too.** It saves an edit for a
  user with literal lists, but it hides in one command that the next
  install takes over the runtime's files.

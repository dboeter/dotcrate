# Import scenarios

Each `.txtar` file is a home directory that another installer, another tool or
the user filled before DotCrate came. They are cleaned-up cases from a real
migration: the names, paths and contents are invented. The import workflow has to
recognise them.

`TestImportScenarios` unpacks each file and pins what `dotcrate install` does
with it today. `TestImportScenariosAreGrouped` pins how the import listing groups
and explains it. A change there is a change of behaviour, not of the scenario.

| Scenario | What makes it hard |
| --- | --- |
| `linked-skill` | A skill that is equal in both places, behind another installer's link |
| `shared-skills-directory` | A link to a whole directory, which also holds skills that exist nowhere else |
| `linked-agents-directory` | A linked directory with one definition to take and one to leave |
| `linked-files` | A linked instruction file is replaced, a linked settings file is refused |
| `same-name-other-content` | Same names, a difference only in a nested file, and a file the config does not have |
| `translated-definition` | One agent definition in two runtimes' formats |
| `hooks-from-several-tools` | Other tools' hooks on an event that the config also uses, and on one that it does not |
| `manual-steps` | Things that no component type covers |
| `npx-skills` | One shared copy of each skill with links to it, and a list that names their sources |

## Format

The text before the first `-- path --` line explains the case and ends with
directives. Paths are relative to the home directory; `config/` is the DotCrate
config. `-- path -> target --` is a symlink, and `{{HOME}}` is the home directory.

| Directive | Meaning |
| --- | --- |
| `install: ok` or `install: refused <text>` | the result, with a part of the message |
| `handover: <path>` | after a refusal, put a copy in place of this link; install then works |
| `replaced: <path>` | install overwrites it and keeps a backup |
| `adopted: <path>` | equal bytes: recorded as managed, not written |
| `kept: <path>` | DotCrate leaves it as it is |
| `lost: <path> <text>` | the replaced file no longer holds this text |
| `still: <path> <text>` | the replaced file still holds this text |
| `manual: <text>` | a step that install cannot do |
| `found: <line>` | one line of what the import listing (`Session.Imports`) says about this home, in order |

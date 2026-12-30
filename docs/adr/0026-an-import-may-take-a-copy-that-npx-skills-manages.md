---
status: accepted
---

# An import may take a copy that npx skills manages

[ADR 0021](0021-import-copies-into-the-config-and-needs-its-preview.md) says
that `dotcrate import` takes only a copy nobody else claims. DotCrate now reads
the list that [`npx skills`](https://github.com/vercel-labs/skills) keeps, so it
knows which skills that installer manages. For most of them an import is the
wrong way in: it makes the skill the user's own, without its source, a review or
updates. So the listing prints the `dotcrate add` command that gets the skill
from its repository.

Some skills have no such way in. Their repository has dropped them, or they came
from a directory on the user's computer. The copy that `npx skills` made can then
be the only one left. So an import may take a copy that `npx skills` manages,
also from `~/.agents/skills`. The preview names the installer and the source, and
says that the skill becomes the user's own. If DotCrate can get it from its
repository, the preview gives that command too.

The rest of ADR 0021 stands. An import still follows no link, writes only to the
config and needs the ID of its preview.

## Considered options

- **Refuse the copy, as ADR 0021 says.** Before DotCrate read the list, it took
  such a copy and could only say that the user or another tool had placed it. A
  refusal would now stop the users who have no other copy, and they would have to
  copy the files by hand.
- **Take it only when the repository has dropped the skill.** DotCrate would have
  to ask the repository during an import, which needs no network today. The user
  sees the answer when `dotcrate add` does not find the skill.
- **Take the skill out of `npx skills` in the same step.** An import would then
  delete files outside the config, and in runtimes that DotCrate does not know.
  The listing prints the `npx skills remove` command instead, and the user runs
  it.

## Consequences

- After an import both tools manage the skill until the user runs that command.
  The listing keeps saying so.
- This holds only for `npx skills`. DotCrate reads the list of no other
  installer, so it cannot name another owner of a real copy.

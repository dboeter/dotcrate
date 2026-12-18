---
status: accepted
---

# DotCrate manages the setup kept in Dotagents

Accepted 2026-12-13. It sets the product and CLI names;
[ADR 0001](0001-naming-family.md) sets the rule for command names.

## Decision

Use **DotCrate** as the name of the tool in the terminal and browser.
Use **Dotagents** for the maintainer's personal configuration.

| Repository | Purpose |
| --- | --- |
| `dboeter/dotcrate` | Develop and distribute DotCrate. The CLI command is `dotcrate`. |
| `dboeter/dotagents` | Keep the maintainer's manifests, personal components and pinned sources under version control. DotCrate installs them. |

Describe the project to newcomers this way.

> **DotCrate** — A dotfiles manager for AI coding agents.
>
> Keep skills, instructions, hooks and settings in plain files you own.
> Review changes once, then choose which coding tools get each component.

Dotagents is one user's choice of repository name. Other users can keep
their configuration in any suitable directory. Git remains optional under
[ADR 0005](0005-the-config-directory-is-plain-files-dotcrate-needs-no-git.md).

## Why these names

“Dot” connects the tool to dotfiles. “Crate” suggests a collection you
can take to another machine. Someone who hears the product name can use
the same word to find the repository and run the command.

Dotagents describes the files well, but [Sentry's DotAgents](https://github.com/getsentry/dotagents)
already manages configuration for coding tools. Reserving Dotagents for
the personal repository avoids asking users to distinguish two tools
with the same name.

Keep the plain verbs and vocabulary from ADR 0001. For example, users
run `dotcrate review`, `dotcrate install` and
`dotcrate status`. Installing still leaves pinned revisions unchanged.

## Rollout

The commands are `dotcrate` and `dotcrate-ui`. The config directory, the pins,
the approvals and the state directory carry the same name: `~/.config/dotcrate`,
`dotcrate.lock`, `dotcrate.vetted` and `~/.dotcrate`.

During the Dotagents migration, retire its installer only after verifying
the replacement. Keep the repository and its history. The onboarding example stays separate so
new users can try DotCrate without adopting the maintainer's setup.

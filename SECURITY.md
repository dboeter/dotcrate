# Security policy

## Report a problem

Please do not open a public issue for a security problem. Report it in private
through GitHub: open the **Security** tab of this repository and choose
**Report a vulnerability**, or go straight to the
[report form](https://github.com/dboeter/dotcrate/security/advisories/new).

Say which version you use (`dotcrate --version`), which system, what happens and
how to repeat it. Leave out passwords, tokens and private configuration.

One person maintains DotCrate, so there is no promised response time. You get
an answer in the private report, and a fix is published as a new release.

## Supported versions

Only the newest release gets security fixes.

## What counts

DotCrate writes into the configuration of coding tools and fetches files from
repositories that you choose. Examples of a security problem are: a write or
delete outside the places that the plan shows, a borrowed component that is
installed without your approval, text that can hide something from a review, or
access to the `dotcrate-ui` server without its key.

The guide describes the [trust boundary](docs/guide.md#trust-boundary). DotCrate does not judge
whether a borrowed skill or hook is safe: you read it and approve it.

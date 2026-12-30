# Releasing DotCrate

For maintainers. A release is a GitHub release with five files:

| File | Holds |
| --- | --- |
| `dotcrate_<tag>_linux_amd64.tar.gz` | `dotcrate`, `dotcrate-ui`, `LICENSE` and `THIRD_PARTY_NOTICES` |
| `dotcrate_<tag>_macos_arm64.tar.gz` | the same, for a Mac with Apple silicon |
| `dotcrate_<tag>_macos_amd64.tar.gz` | the same, for a Mac with an Intel processor |
| `dotcrate_<tag>_windows_amd64.zip` | `dotcrate.exe`, `dotcrate-ui.exe`, `LICENSE` and `THIRD_PARTY_NOTICES` |
| `SHA256SUMS` | the SHA-256 checksum of each archive |

`.github/workflows/release.yml` makes them in four jobs:

1. **frontend** builds `web/` and fails when the committed
   `internal/ui/dist` differs ([ADR 0013](adr/0013-the-gui-s-built-frontend-is-committed-and-only-dotcrate-ui-needs-node-to-build-it.md)).
2. **build** runs `release/build.sh`, which fails when a binary does not
   carry exactly the tag as its version.
3. **verify** runs once for each archive, on a machine of that kind. It
   downloads the archives, verifies the checksums, unpacks its own, looks for
   the licence and the third-party notices, and starts both programs. It loads
   the page of `dotcrate-ui` over HTTP. It uses neither Go nor Node.
4. **draft** runs for a pushed tag only. It makes a *draft* release from the
   files that the verify job tested. Only people with write access can see a
   draft.

## Third-party notices

`THIRD_PARTY_NOTICES` holds the licence of everything that the programs contain:
the Go modules, the Go standard library, the npm packages in the page, and the
fonts. `release/notices` generates it, and its test fails when the file is out
of date. After a change of a Go module, of an npm package in the page or of a
font, build the page if needed (`npm run build` in `web/`), then run:

```sh
go run ./release/notices
```

`vendir` is not in the archives; users download it themselves.

## Rehearse

A rehearsal runs the first three jobs and never makes a release. It gives its
own checkout a tag such as `v0.0.0-rehearsal.12` and does not push that tag.
It starts in two ways:

- A pull request that changes `cmd/`, `internal/`, `web/`, the Go modules,
  the licence or notices, or the release files starts one.
- `gh workflow run release.yml --ref <branch>` starts one by hand, once the
  workflow is on `main`.

The archives are on the page of the run, as the artifact `release`.

## Release

1. Choose a commit on `main` for which the `ci` workflow passed. The release
   workflow does not run the tests again. Rehearse that commit.
2. Choose the version: `v0.<minor>.<patch>`, or with a suffix such as
   `v0.1.0-rc.1` for a release candidate, which GitHub then marks as a
   prerelease. From `v2` on, Go needs a new module path, so the build refuses
   such a tag until the path changes.
3. Push the tag. **In a public repository this step already publishes the
   version for `go install`**: the Go module proxy keeps a version for good,
   so never move or reuse a tag that was pushed.

   ```sh
   git tag v0.1.0 <commit>
   git push origin v0.1.0
   ```

4. When the workflow has passed, read the draft on the releases page, correct
   the generated notes, and publish it.
5. Download the files from the public page into an empty directory and verify
   them there: `sha256sum --check SHA256SUMS`, on macOS
   `shasum -a 256 --check SHA256SUMS`, or on Windows compare
   `Get-FileHash <file>` with the line in `SHA256SUMS`.

If a job fails for a reason outside the commit, run the failed jobs again.
Delete a draft that is half made first. If the commit is at fault, fix it on
`main` and use the next version.

If an older version cannot read what this version writes to the config or to
`~/.dotcrate`, say so in the release notes: the guide tells users to unpack the
old archive when an upgrade does not work for them.

## Try the walkthrough before a release

The [walkthrough](walkthrough.md) downloads a public release and borrows from
the public repository `dboeter/dotcrate-example`. To try it with a release
candidate or a rehearsal:

1. Copy the archive and `SHA256SUMS` into `dotcrate-trial`, set `tag` to their
   version, and leave out their two downloads.
2. To test a change of the example repository too, copy that repository to the
   computer. After step 2 of the walkthrough, make git read the copy at the
   public address:

   ```sh
   git config --global url.file:///path/to/dotcrate-example.insteadOf https://github.com/dboeter/dotcrate-example
   ```

   In the isolated home this setting goes away with the trial directory. On
   Windows, set `$env:HOME = $env:USERPROFILE` first, and write the path as
   `file:///C:/path/to/dotcrate-example`.

## Versions

`dotcrate --version` and `dotcrate-ui --version` print what the `go` command
recorded in the binary, so no build flag sets a version:

| Build | Version |
| --- | --- |
| release archive | the tag |
| `go install …@latest` or `@v0.1.0` | the module version, the same as the tag |
| `go build` in a clone | the tag on that commit, or one that Go derives from the last tag and the commit; `+dirty` when files changed |
| no version control, such as `go run` | `development build` |

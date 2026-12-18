---
status: accepted
---

# The GUI's built frontend is committed, and only dotcrate-ui needs Node to build it

The GUI (`dotcrate-ui`, [gui.md](../architecture/gui.md)) is a Svelte
and TypeScript page that Vite builds into static files, which `dotcrate-ui`
embeds with `go:embed` and serves. `go:embed` needs those files when Go
compiles, and `go install github.com/dboeter/dotcrate/cmd/dotcrate-ui@latest`
compiles the module source without running Vite. The README installs
DotCrate only with `go install`. So the Vite output is committed in
`internal/ui/dist/`, and the frontend source lives in `web/`.

- **Node builds the frontend and nothing else.** Building and testing
  `dotcrate`, building `dotcrate-ui` from the committed files, and running either
  need no Node. The Go CI job does not change. `go.mod` has
  `ignore ./web/node_modules`, so `go test ./...` and `golangci-lint
  run` never read Go files that npm packages ship.
- **CI fails when the committed build is stale.** A separate frontend
  job runs `npm ci && npm run build` and fails when
  `git status --porcelain internal/ui/dist` prints anything. This needs
  a build that gives the same bytes every time: a pinned Node version,
  the lockfile, and no build time or random hash in the output. Vite
  empties `internal/ui/dist/` first, so a file the build no longer
  writes also fails the check.
- **A frontend change commits its build.** Each change to `web/` also
  commits the new `internal/ui/dist/`. Those files are marked
  `linguist-generated` so reviews collapse them.

## Considered options

- **Publish prebuilt `dotcrate-ui` binaries** and drop `go install` for it.
  This needs release infrastructure (builds per platform, signing,
  hosting) that the repository does not have, and gives `dotcrate-ui` an
  install path that differs from `dotcrate`.
- **Build in `go generate` or in the Go build.** `go install` runs
  neither, so it would still fail, and every Go build would need Node.
- **A page without a build step** (plain JavaScript and HTML). This
  needs no Node at all, but the GUI's views share a lot of state, and
  we would write that coordination ourselves (gui-design G1).
